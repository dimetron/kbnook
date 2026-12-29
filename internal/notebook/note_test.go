package notebook

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParseStatus(t *testing.T) {
	for _, tc := range []struct {
		in      string
		want    Status
		wantErr bool
	}{
		{"", "", false},
		{"draft", StatusDraft, false},
		{"stable", StatusStable, false},
		{"deprecated", StatusDeprecated, false},
		{"Stable", "", true},
		{"done", "", true},
	} {
		got, err := ParseStatus(tc.in)
		if got != tc.want || (err != nil) != tc.wantErr {
			t.Errorf("ParseStatus(%q) = %q, %v; want %q, error %v", tc.in, got, err, tc.want, tc.wantErr)
		}
	}
}

func TestParseStaleAfter(t *testing.T) {
	now := time.Date(2026, 12, 26, 10, 30, 15, 500, time.UTC)
	for _, tc := range []struct {
		in      string
		want    time.Time
		wantErr bool
	}{
		{"never", time.Time{}, false},
		{"12h", time.Date(2026, 12, 26, 22, 30, 15, 0, time.UTC), false},
		{"30d", time.Date(2027, 1, 25, 10, 30, 15, 0, time.UTC), false},
		{"2w", time.Date(2027, 1, 9, 10, 30, 15, 0, time.UTC), false},
		{"2027-01-31", time.Date(2027, 1, 31, 0, 0, 0, 0, time.UTC), false},
		{"2027-01-31T08:00:00Z", time.Date(2027, 1, 31, 8, 0, 0, 0, time.UTC), false},
		{"soon", time.Time{}, true},
		{"30", time.Time{}, true},
		{"123456d", time.Time{}, true},
		{"", time.Time{}, true},
	} {
		got, err := ParseStaleAfter(tc.in, now)
		if !got.Equal(tc.want) || (err != nil) != tc.wantErr {
			t.Errorf("ParseStaleAfter(%q) = %v, %v; want %v, error %v", tc.in, got, err, tc.want, tc.wantErr)
		}
	}
}

// A note built without parsing has no word cache; its fields are still
// split, afresh each time, and match what a parsed note yields.
func TestFieldsWithoutCache(t *testing.T) {
	n := Note{ID: "a/b", Title: "Deploy plan", Tags: []string{"ops"}, Description: "how", Body: "roll back"}
	if n.words != nil {
		t.Fatal("test note should have no cache")
	}
	got := n.fields()
	cached := n
	cached.words = new(noteWords)
	want := cached.fields()
	for f := range got {
		if len(got[f]) != len(want[f]) {
			t.Errorf("field %d: %d words uncached, %d cached", f, len(got[f]), len(want[f]))
		}
	}
	if len(got[fieldBody]) != 2 {
		t.Errorf("body words = %d, want 2", len(got[fieldBody]))
	}
}

func TestUndoubleAndFold(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"running", "run"},   // doubled n undone
		{"stopped", "stop"},  // doubled p undone
		{"falling", "fall"},  // l is not undoubled: "fall" keeps both
		{"tested", "test"},   // no doubled consonant
		{"add", "add"},       // too short to undouble
		{"retries", "retry"}, // ies
		{"deploying", "deploy"},
	} {
		if got := fold(tc.in); got != tc.want {
			t.Errorf("fold(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	for _, tc := range []struct{ in, want string }{{"runn", "run"}, {"fall", "fall"}, {"ab", "ab"}, {"aab", "aab"}} {
		if got := undouble(tc.in); got != tc.want {
			t.Errorf("undouble(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// memStore is an in-memory Store that honours conditional writes and can be
// made to fail, so that the error paths of the service can be reached. The
// notebook package cannot import internal/store (a cycle), and the failures
// wanted here cannot be provoked on a real directory portably.
type memStore struct {
	mu      sync.Mutex
	data    map[string][]byte
	ver     map[string]int
	faults  []*fault
	calls   []string // "op key", in order
	phantom []Object // listed by List although they hold nothing
	// gate, if set, is called before every Get and may block or fail it.
	gate func(ctx context.Context, key string) error
}

// fault makes the next n calls of op on keys containing key fail with err;
// n < 0 means every call.
type fault struct {
	op, key string
	err     error
	n       int
}

var errBoom = errors.New("boom")

// failNext makes the next n matching calls fail with err (n < 0: all).
func (m *memStore) failNext(op, key string, err error, n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.faults = append(m.faults, &fault{op, key, err, n})
}

// count returns how many times op was called on keys containing key.
func (m *memStore) count(op, key string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, c := range m.calls {
		if o, k, _ := strings.Cut(c, " "); o == op && strings.Contains(k, key) {
			n++
		}
	}
	return n
}

// enter records a call and returns the injected failure for it, if any.
func (m *memStore) enter(op, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, op+" "+key)
	for _, f := range m.faults {
		if f.op == op && strings.Contains(key, f.key) && f.n != 0 {
			if f.n > 0 {
				f.n--
			}
			return f.err
		}
	}
	return nil
}

func (m *memStore) Get(ctx context.Context, key string) ([]byte, string, error) {
	if m.gate != nil {
		if err := m.gate(ctx, key); err != nil {
			return nil, "", err
		}
	}
	if err := m.enter("get", key); err != nil {
		return nil, "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	d, ok := m.data[key]
	if !ok {
		return nil, "", ErrNotFound
	}
	return d, "v" + strconv.Itoa(m.ver[key]), nil
}

func (m *memStore) Put(_ context.Context, key string, d []byte, c Cond) (string, error) {
	if err := m.enter("put", key); err != nil {
		return "", err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	_, exists := m.data[key]
	if (c.Absent && exists) || (c.Version != "" && (!exists || c.Version != "v"+strconv.Itoa(m.ver[key]))) {
		return "", ErrConflict
	}
	if m.ver == nil {
		m.ver = map[string]int{}
	}
	m.ver[key]++
	m.data[key] = d
	return "v" + strconv.Itoa(m.ver[key]), nil
}

func (m *memStore) Delete(_ context.Context, key string) error {
	if err := m.enter("delete", key); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	return nil
}

func (m *memStore) List(_ context.Context, prefix string) ([]Object, error) {
	if err := m.enter("list", prefix); err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []Object
	for k := range m.data {
		if strings.HasPrefix(k, prefix) {
			out = append(out, Object{Key: k, Version: "v" + strconv.Itoa(m.ver[k])})
		}
	}
	for _, o := range m.phantom {
		if strings.HasPrefix(o.Key, prefix) {
			out = append(out, o)
		}
	}
	slices.SortFunc(out, func(a, b Object) int { return strings.Compare(a.Key, b.Key) })
	return out, nil
}

// put hands back a note with a fresh word cache: a copy of a cached note
// whose text changed must not keep the words of the old text.
func TestPutResetsWordCache(t *testing.T) {
	svc := NewService(&memStore{data: map[string][]byte{}})
	old := parseNote("a", []byte("---\ntitle: T\n---\nThe walrus sleeps.\n"), "v")
	words := func(n Note) string {
		var w []string
		for _, tok := range n.fields()[fieldBody] {
			w = append(w, tok.text)
		}
		return strings.Join(w, " ")
	}
	if got := words(old); got != "the walrus sleep" {
		t.Fatalf("words of the parsed note = %q", got) // also fills the cache
	}
	changed := old // shares the filled cache, as a copy from the service's cache does
	changed.Body = "Narwhals swim.\n"
	got, err := svc.put(t.Context(), "nb", changed, nil, Cond{}, "test/1")
	if err != nil {
		t.Fatal(err)
	}
	if w := words(got); w != "narwhal swim" {
		t.Errorf("words after put = %q, want the new body's", w)
	}
}
