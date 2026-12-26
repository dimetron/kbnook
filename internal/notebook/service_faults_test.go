package notebook

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"
)

// These tests drive the service over a memStore that can be made to fail,
// to reach the branches a healthy store never takes: store errors, writers
// that collide, and listings that disagree with the objects.

const tnb NotebookID = "nb"

var faultNow = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)

// newMemService returns a service on a fresh memStore with notebook "nb".
func newMemService(t *testing.T, opts ...Option) (*Service, *memStore) {
	t.Helper()
	mem := &memStore{data: map[string][]byte{}}
	svc := NewService(mem, append([]Option{WithClock(func() time.Time { return faultNow })}, opts...)...)
	if _, err := svc.CreateNotebook(t.Context(), tnb, "Nb", ""); err != nil {
		t.Fatal(err)
	}
	return svc, mem
}

func memWrite(t *testing.T, svc *Service, id, body string) Note {
	t.Helper()
	n, _, err := svc.WriteNote(t.Context(), tnb, WriteParams{ID: NoteID(id), Body: &body})
	if err != nil {
		t.Fatalf("write %q: %v", id, err)
	}
	return n
}

// freshService is a second service over the same store: it has nothing
// cached, so it must read everything from the store.
func freshService(mem *memStore) *Service {
	return NewService(mem, WithClock(func() time.Time { return faultNow }))
}

func TestWithLoggerReceivesAbsorbedFailures(t *testing.T) {
	for _, tc := range []struct {
		name string
		op   string
		key  string
		want []string
	}{
		{"log.md cannot be read", "get", "log.md", []string{"update log.md", "notebook=nb", "note=a", "boom"}},
		{"index.md cannot be written", "put", "index.md", []string{"update index.md", "notebook=nb", "boom"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			svc, mem := newMemService(t, WithLogger(slog.New(slog.NewTextHandler(&buf, nil))))
			mem.failNext(tc.op, tc.key, errBoom, -1)

			// The failure is bookkeeping: the write itself succeeds.
			n := memWrite(t, svc, "a", "body\n")
			if got, err := svc.Note(t.Context(), tnb, "a"); err != nil || got.Version != n.Version {
				t.Fatalf("note after a bookkeeping failure = %v, %v; want the written note", got.Version, err)
			}
			for _, w := range tc.want {
				if !strings.Contains(buf.String(), w) {
					t.Errorf("logger output lacks %q:\n%s", w, buf.String())
				}
			}
			if !strings.Contains(buf.String(), "level=WARN") {
				t.Errorf("a failure the service absorbs should be a warning:\n%s", buf.String())
			}
		})
	}
}

func TestBackOff(t *testing.T) {
	svc := NewService(&memStore{data: map[string][]byte{}})

	start := time.Now()
	if !svc.backOff(t.Context(), 1) {
		t.Error("backOff on a live context = false, want true after the wait")
	}
	if d := time.Since(start); d < 5*time.Millisecond || d > time.Second {
		t.Errorf("first backOff waited %v, want 5-25ms", d)
	}

	// An attempt that would wait for minutes returns at once when the
	// caller has given up.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	start = time.Now()
	if svc.backOff(ctx, 1_000_000) {
		t.Error("backOff on a cancelled context = true, want false")
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("backOff on a cancelled context took %v, want it to return at once", d)
	}
}

func TestBookkeepingRetriesCollisions(t *testing.T) {
	t.Run("log.md", func(t *testing.T) {
		svc, mem := newMemService(t)
		mem.failNext("put", "log.md", ErrConflict, 1)
		body := "x\n"
		if _, _, err := svc.WriteNote(t.Context(), tnb, WriteParams{ID: "a", Body: &body, Change: Change{Summary: "retry me"}}); err != nil {
			t.Fatal(err)
		}
		if got := mem.count("put", "log.md"); got != 2 {
			t.Errorf("log.md writes = %d, want 2 (one refused, one retried)", got)
		}
		if log := string(mem.data["bundles/nb/log.md"]); !strings.Contains(log, "retry me") {
			t.Errorf("log.md lost the entry of the collided write:\n%s", log)
		}
	})
	t.Run("index.md", func(t *testing.T) {
		svc, mem := newMemService(t)
		mem.failNext("put", "index.md", ErrConflict, 1)
		memWrite(t, svc, "a", "# Alpha\n")
		if got := mem.count("put", "index.md"); got != 2 {
			t.Errorf("index.md writes = %d, want 2", got)
		}
		if idx := string(mem.data["bundles/nb/index.md"]); !strings.Contains(idx, "[Alpha](a.md)") {
			t.Errorf("index.md lacks the note after the retry:\n%s", idx)
		}
	})
	t.Run("a caller that gave up is not retried", func(t *testing.T) {
		svc, mem := newMemService(t)
		memWrite(t, svc, "a", "# Alpha\n")
		mem.failNext("put", "log.md", ErrConflict, -1)
		mem.failNext("put", "index.md", ErrConflict, -1)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		before := mem.count("put", "log.md") + mem.count("put", "index.md")
		if err := svc.appendLog(ctx, tnb, "* entry"); !errors.Is(err, ErrConflict) {
			t.Errorf("appendLog = %v, want ErrConflict", err)
		}
		if err := svc.writeIndex(ctx, tnb); !errors.Is(err, ErrConflict) {
			t.Errorf("writeIndex = %v, want ErrConflict", err)
		}
		if got := mem.count("put", "log.md") + mem.count("put", "index.md") - before; got != 2 {
			t.Errorf("writes after cancel = %d, want 1 per file with no retry", got)
		}
	})
}

func TestWriteIndexFailures(t *testing.T) {
	t.Run("unknown notebook", func(t *testing.T) {
		svc, _ := newMemService(t)
		if err := svc.writeIndex(t.Context(), "ghost"); !errors.Is(err, ErrNotFound) {
			t.Errorf("error = %v, want ErrNotFound", err)
		}
	})
	t.Run("index cannot be read", func(t *testing.T) {
		svc, mem := newMemService(t)
		mem.failNext("get", "index.md", errBoom, -1)
		if err := svc.writeIndex(t.Context(), tnb); !errors.Is(err, errBoom) {
			t.Errorf("error = %v, want the store's", err)
		}
	})
	t.Run("notes cannot be listed", func(t *testing.T) {
		svc, mem := newMemService(t)
		mem.failNext("list", "bundles/nb/", errBoom, -1)
		if err := svc.writeIndex(t.Context(), tnb); !errors.Is(err, errBoom) {
			t.Errorf("error = %v, want the store's", err)
		}
	})
}

func TestCreateNotebookStoreFailure(t *testing.T) {
	svc := NewService(&memStore{data: map[string][]byte{}})
	mem := svc.store.(*memStore)
	mem.failNext("put", "notebooks/", errBoom, 1)
	_, err := svc.CreateNotebook(t.Context(), "x", "", "")
	if !errors.Is(err, errBoom) || errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), `create notebook "x"`) {
		t.Fatalf("error = %v, want the store's failure naming the notebook, not a conflict", err)
	}
	if _, err := svc.Notebook(t.Context(), "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a notebook whose creation failed is readable: %v", err)
	}
}

func TestNotebookReadsTheStoreOnce(t *testing.T) {
	svc, mem := newMemService(t)
	fresh := freshService(mem)
	for range 2 {
		nb, err := fresh.Notebook(t.Context(), tnb)
		if err != nil || nb.ID != tnb || nb.Title != "Nb" {
			t.Fatalf("Notebook = %+v, %v", nb, err)
		}
	}
	if got := mem.count("get", "notebooks/nb.json"); got != 1 {
		t.Errorf("store reads of the metadata = %d, want 1 then served from memory", got)
	}
	_ = svc

	for _, tc := range []struct {
		name  string
		setup func()
		check func(error) bool
		text  string
	}{
		{"missing", func() {}, func(err error) bool { return errors.Is(err, ErrNotFound) }, `notebook "ghost"`},
		{"unreadable", func() { mem.failNext("get", "notebooks/ghost.json", errBoom, 1) }, func(err error) bool { return errors.Is(err, errBoom) && !errors.Is(err, ErrNotFound) }, `notebook "ghost"`},
		{"corrupt", func() { mem.data["notebooks/ghost.json"] = []byte("{not json") }, func(err error) bool { return err != nil && !errors.Is(err, ErrNotFound) }, "decode metadata"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.setup()
			_, err := freshService(mem).Notebook(t.Context(), "ghost")
			if !tc.check(err) || !strings.Contains(err.Error(), tc.text) {
				t.Errorf("error = %v, want one mentioning %q", err, tc.text)
			}
		})
	}
}

func TestEnsureNotebook(t *testing.T) {
	t.Run("created by someone else in between", func(t *testing.T) {
		_, mem := newMemService(t) // "nb" exists, titled "Nb"
		svc := freshService(mem)
		// The first look says "not found" (the other writer is not done),
		// then the create loses the race.
		mem.failNext("get", "notebooks/nb.json", ErrNotFound, 1)
		nb, err := svc.EnsureNotebook(t.Context(), tnb)
		if err != nil || nb.Title != "Nb" {
			t.Errorf("EnsureNotebook = %+v, %v; want the notebook the other writer created", nb, err)
		}
	})
	t.Run("store failure", func(t *testing.T) {
		_, mem := newMemService(t)
		mem.failNext("get", "notebooks/nb.json", errBoom, 1)
		if _, err := freshService(mem).EnsureNotebook(t.Context(), tnb); !errors.Is(err, errBoom) {
			t.Errorf("error = %v, want the store's", err)
		}
	})
	t.Run("create fails", func(t *testing.T) {
		_, mem := newMemService(t)
		mem.failNext("put", "notebooks/other.json", errBoom, 1)
		if _, err := freshService(mem).EnsureNotebook(t.Context(), "other"); !errors.Is(err, errBoom) {
			t.Errorf("error = %v, want the store's", err)
		}
	})
}

func TestNotebooksListing(t *testing.T) {
	svc, mem := newMemService(t)
	if _, err := svc.CreateNotebook(t.Context(), "other", "Other", ""); err != nil {
		t.Fatal(err)
	}
	mem.data["notebooks/README.txt"] = []byte("not a notebook") // no .json
	mem.data["notebooks/Bad Name.json"] = []byte("{}")          // not a valid ID
	mem.phantom = []Object{{Key: "notebooks/gone.json", Version: "v1"}}

	fresh := freshService(mem)
	nbs, next, err := fresh.Notebooks(t.Context(), Page{})
	if err != nil || next != "" {
		t.Fatalf("Notebooks = %v, %q, %v", nbs, next, err)
	}
	var ids []NotebookID
	for _, nb := range nbs {
		ids = append(ids, nb.ID)
	}
	if want := []NotebookID{"nb", "other"}; !slices.Equal(ids, want) {
		t.Errorf("notebooks = %v, want %v: strays and notebooks deleted since the listing are skipped", ids, want)
	}

	t.Run("listing fails", func(t *testing.T) {
		mem.failNext("list", "notebooks/", errBoom, 1)
		_, _, err := freshService(mem).Notebooks(t.Context(), Page{})
		if !errors.Is(err, errBoom) || !strings.Contains(err.Error(), "list notebooks") {
			t.Errorf("error = %v", err)
		}
	})
	t.Run("one notebook unreadable", func(t *testing.T) {
		mem.failNext("get", "notebooks/other.json", errBoom, -1)
		if _, _, err := freshService(mem).Notebooks(t.Context(), Page{}); !errors.Is(err, errBoom) {
			t.Errorf("error = %v, want the store's rather than a silently short list", err)
		}
	})
}

func TestNoteStoreFailures(t *testing.T) {
	body := "x\n"
	for _, tc := range []struct {
		name string
		do   func(svc *Service) error
		// writes is how many times the note's own object may be written.
		writes int
	}{
		{"Note", func(s *Service) error { _, err := s.Note(t.Context(), tnb, "a"); return err }, 0},
		{"WriteNote", func(s *Service) error {
			_, _, err := s.WriteNote(t.Context(), tnb, WriteParams{ID: "a", Body: &body})
			return err
		}, 0},
		{"EditNote", func(s *Service) error {
			_, err := s.EditNote(t.Context(), tnb, EditParams{ID: "a", New: "more"})
			return err
		}, 0},
		{"DeleteNote", func(s *Service) error { return s.DeleteNote(t.Context(), tnb, "a", Change{}) }, 0},
	} {
		t.Run(tc.name+" cannot read the note", func(t *testing.T) {
			svc, mem := newMemService(t)
			memWrite(t, svc, "a", "original\n")
			puts := mem.count("put", "bundles/nb/a.md")
			mem.failNext("get", "bundles/nb/a.md", errBoom, -1)
			err := tc.do(svc)
			if !errors.Is(err, errBoom) || errors.Is(err, ErrNotFound) {
				t.Fatalf("error = %v, want the store's failure and not ErrNotFound", err)
			}
			if !strings.Contains(err.Error(), `note "a" in notebook "nb"`) {
				t.Errorf("error %q does not say which note", err)
			}
			if got := mem.count("put", "bundles/nb/a.md") - puts; got != 0 {
				t.Errorf("%d writes after a failed read, want none", got)
			}
			if !strings.Contains(string(mem.data["bundles/nb/a.md"]), "original") {
				t.Error("the note was changed")
			}
		})
	}
}

func TestWriteNoteStoreFailures(t *testing.T) {
	body := "new\n"
	write := func(svc *Service, p WriteParams) (Note, bool, error) {
		p.ID, p.Body = "a", &body
		return svc.WriteNote(t.Context(), tnb, p)
	}
	t.Run("store error is not retried", func(t *testing.T) {
		svc, mem := newMemService(t)
		mem.failNext("put", "bundles/nb/a.md", errBoom, -1)
		_, _, err := write(svc, WriteParams{})
		if !errors.Is(err, errBoom) || !strings.Contains(err.Error(), `write note "a" in notebook "nb"`) {
			t.Errorf("error = %v", err)
		}
		if got := mem.count("put", "bundles/nb/a.md"); got != 1 {
			t.Errorf("attempts = %d, want 1", got)
		}
		if _, ok := mem.data["bundles/nb/log.md"]; ok {
			t.Error("a write that failed was logged")
		}
	})
	t.Run("a collision is merged again", func(t *testing.T) {
		svc, mem := newMemService(t)
		memWrite(t, svc, "a", "old\n")
		before := mem.count("put", "bundles/nb/a.md")
		mem.failNext("put", "bundles/nb/a.md", ErrConflict, 1)
		n, created, err := write(svc, WriteParams{})
		if err != nil || created || n.Body != body {
			t.Fatalf("WriteNote = %+v, %v, %v", n, created, err)
		}
		if got := mem.count("put", "bundles/nb/a.md") - before; got != 2 {
			t.Errorf("attempts = %d, want 2", got)
		}
	})
	t.Run("persistent collisions give up", func(t *testing.T) {
		svc, mem := newMemService(t)
		memWrite(t, svc, "a", "old\n")
		before := mem.count("put", "bundles/nb/a.md")
		mem.failNext("put", "bundles/nb/a.md", ErrConflict, -1)
		_, _, err := write(svc, WriteParams{})
		if !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), "changed by another writer") {
			t.Errorf("error = %v", err)
		}
		if got := mem.count("put", "bundles/nb/a.md") - before; got != writeAttempts {
			t.Errorf("attempts = %d, want %d", got, writeAttempts)
		}
	})
	t.Run("a pinned version is not retried", func(t *testing.T) {
		svc, mem := newMemService(t)
		n := memWrite(t, svc, "a", "old\n")
		before := mem.count("put", "bundles/nb/a.md")
		mem.failNext("put", "bundles/nb/a.md", ErrConflict, -1)
		_, _, err := write(svc, WriteParams{IfVersion: n.Version})
		if !errors.Is(err, ErrConflict) {
			t.Errorf("error = %v, want ErrConflict", err)
		}
		if got := mem.count("put", "bundles/nb/a.md") - before; got != 1 {
			t.Errorf("attempts = %d, want 1: the caller's version cannot be merged", got)
		}
	})
}

func TestEditNoteStoreFailures(t *testing.T) {
	edit := func(svc *Service) (Note, error) {
		return svc.EditNote(t.Context(), tnb, EditParams{ID: "a", New: "tail"})
	}
	t.Run("store error is not retried", func(t *testing.T) {
		svc, mem := newMemService(t)
		memWrite(t, svc, "a", "head\n")
		before := mem.count("put", "bundles/nb/a.md")
		mem.failNext("put", "bundles/nb/a.md", errBoom, -1)
		if _, err := edit(svc); !errors.Is(err, errBoom) {
			t.Errorf("error = %v", err)
		}
		if got := mem.count("put", "bundles/nb/a.md") - before; got != 1 {
			t.Errorf("attempts = %d, want 1", got)
		}
	})
	t.Run("a collision reapplies the edit once", func(t *testing.T) {
		svc, mem := newMemService(t)
		memWrite(t, svc, "a", "head\n")
		mem.failNext("put", "bundles/nb/a.md", ErrConflict, 1)
		n, err := edit(svc)
		if err != nil || n.Body != "head\ntail" {
			t.Fatalf("EditNote = %q, %v; want the tail appended exactly once", n.Body, err)
		}
	})
	t.Run("persistent collisions give up", func(t *testing.T) {
		svc, mem := newMemService(t)
		memWrite(t, svc, "a", "head\n")
		before := mem.count("put", "bundles/nb/a.md")
		mem.failNext("put", "bundles/nb/a.md", ErrConflict, -1)
		if _, err := edit(svc); !errors.Is(err, ErrConflict) {
			t.Errorf("error = %v, want ErrConflict", err)
		}
		if got := mem.count("put", "bundles/nb/a.md") - before; got != writeAttempts {
			t.Errorf("attempts = %d, want %d", got, writeAttempts)
		}
	})
}

func TestDeleteNoteStoreFailure(t *testing.T) {
	svc, mem := newMemService(t)
	memWrite(t, svc, "a", "keep\n")
	mem.failNext("delete", "bundles/nb/a.md", errBoom, -1)
	err := svc.DeleteNote(t.Context(), tnb, "a", Change{})
	if !errors.Is(err, errBoom) || !strings.Contains(err.Error(), `delete note "a" in notebook "nb"`) {
		t.Errorf("error = %v", err)
	}
	if _, err := svc.Note(t.Context(), tnb, "a"); err != nil {
		t.Errorf("a note whose deletion failed is gone: %v", err)
	}
	if strings.Contains(string(mem.data["bundles/nb/log.md"]), "Deletion") {
		t.Error("a deletion that failed was logged")
	}
}

func TestApplyEditAppendsOnANewLine(t *testing.T) {
	for _, tc := range []struct{ body, add, want string }{
		{"abc", "d", "abc\nd"},     // body without a final newline gets one
		{"abc\n", "d", "abc\nd"},   // already has it
		{"", "d", "d"},             // empty body: nothing to separate
		{"abc", "\nd", "abc\n\nd"}, // the appended text is kept as given
	} {
		got, err := applyEdit(tc.body, EditParams{New: tc.add})
		if err != nil || got != tc.want {
			t.Errorf("applyEdit(%q, append %q) = %q, %v; want %q", tc.body, tc.add, got, err, tc.want)
		}
	}
}

func TestLoadSkipsAndFailures(t *testing.T) {
	svc, mem := newMemService(t)
	memWrite(t, svc, "a", "alpha\n")
	memWrite(t, svc, "dir/b", "beta\n")
	mem.data["bundles/nb/readme.txt"] = []byte("not a note")
	mem.data["bundles/nb/Bad Name.md"] = []byte("not a valid id")
	mem.phantom = []Object{{Key: "bundles/nb/gone.md", Version: "v1"}}

	ids := func(svc *Service) ([]NoteID, error) {
		notes, _, err := svc.ListNotes(t.Context(), tnb, ListParams{})
		var out []NoteID
		for _, n := range notes {
			out = append(out, n.ID)
		}
		return out, err
	}
	got, err := ids(freshService(mem))
	if want := []NoteID{"a", "dir/b"}; err != nil || !slices.Equal(got, want) {
		t.Errorf("listed %v, %v; want %v: the index, the log, strays and deleted notes are not notes", got, err, want)
	}

	t.Run("listing fails", func(t *testing.T) {
		mem.failNext("list", "bundles/nb/", errBoom, 1)
		_, err := ids(freshService(mem))
		if !errors.Is(err, errBoom) || !strings.Contains(err.Error(), `list notes in notebook "nb"`) {
			t.Errorf("error = %v", err)
		}
	})
	t.Run("one note unreadable", func(t *testing.T) {
		mem.failNext("get", "bundles/nb/dir/b.md", errBoom, -1)
		if _, err := ids(freshService(mem)); !errors.Is(err, errBoom) {
			t.Errorf("error = %v, want the store's rather than a silently short list", err)
		}
	})
}

// A caller that gives up while notes are being fetched gets its context's
// error, and no more than loadConcurrency fetches are ever in flight.
func TestLoadStopsWhenTheCallerGivesUp(t *testing.T) {
	svc, mem := newMemService(t)
	const notes = loadConcurrency + 2
	for i := range notes {
		memWrite(t, svc, fmt.Sprintf("n%d", i), "body\n")
	}
	fresh := freshService(mem)
	entered, release := make(chan struct{}, notes), make(chan struct{})
	mem.gate = func(ctx context.Context, key string) error {
		if !strings.HasPrefix(key, "bundles/nb/n") {
			return nil
		}
		entered <- struct{}{}
		<-release
		return ctx.Err()
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, _, err := fresh.ListNotes(ctx, tnb, ListParams{})
		done <- err
	}()
	for range loadConcurrency { // the fetches fill every slot
		select {
		case <-entered:
		case <-time.After(10 * time.Second):
			t.Fatal("fetches did not start")
		}
	}
	cancel()
	time.Sleep(50 * time.Millisecond) // let the waiting fetches see it
	close(release)

	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
	if extra := len(entered); extra != 0 {
		t.Errorf("%d more fetches started than the %d slots", extra, loadConcurrency)
	}
}

func TestCreateADRNumberClaims(t *testing.T) {
	adr := ADRParams{Title: "Use OKF", Decision: "We use OKF."}

	t.Run("a taken number is stepped over", func(t *testing.T) {
		svc, mem := newMemService(t)
		mem.data["claims/nb/adr/0001"] = []byte("someone-else\n") // another process got there first
		n, err := svc.CreateADR(t.Context(), tnb, adr)
		if err != nil || n.ID != "adr/0002-use-okf" {
			t.Fatalf("CreateADR = %q, %v; want adr/0002-use-okf", n.ID, err)
		}
		if _, ok := mem.data["claims/nb/adr/0002"]; !ok {
			t.Error("the number was not claimed")
		}
	})
	t.Run("too many taken numbers", func(t *testing.T) {
		svc, mem := newMemService(t)
		for i := 1; i <= maxNumberClaims; i++ {
			mem.data[fmt.Sprintf("claims/nb/adr/%04d", i)] = []byte("x\n")
		}
		_, err := svc.CreateADR(t.Context(), tnb, adr)
		if !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), fmt.Sprintf("claim ADR number %d", maxNumberClaims)) {
			t.Errorf("error = %v, want ErrConflict naming the last number tried", err)
		}
		if notes, _, _ := svc.ListNotes(t.Context(), tnb, ListParams{Prefix: "adr/"}); len(notes) != 0 {
			t.Errorf("%d ADRs written without a claimed number", len(notes))
		}
	})
	t.Run("claim store failure", func(t *testing.T) {
		svc, mem := newMemService(t)
		mem.failNext("put", "claims/", errBoom, -1)
		_, err := svc.CreateADR(t.Context(), tnb, adr)
		if !errors.Is(err, errBoom) || errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), "claim ADR number 1") {
			t.Errorf("error = %v", err)
		}
		if got := mem.count("put", "claims/"); got != 1 {
			t.Errorf("claim attempts = %d, want 1: only conflicts step to the next number", got)
		}
	})
	t.Run("the note cannot be written", func(t *testing.T) {
		svc, mem := newMemService(t)
		mem.failNext("put", "bundles/nb/adr/", errBoom, -1)
		if _, err := svc.CreateADR(t.Context(), tnb, adr); !errors.Is(err, errBoom) {
			t.Errorf("error = %v, want the store's", err)
		}
	})
	t.Run("an older decision cannot be marked superseded", func(t *testing.T) {
		svc, mem := newMemService(t)
		old, err := svc.CreateADR(t.Context(), tnb, ADRParams{Title: "First", Decision: "One."})
		if err != nil {
			t.Fatal(err)
		}
		mem.failNext("put", "bundles/nb/"+string(old.ID), errBoom, -1)
		_, err = svc.CreateADR(t.Context(), tnb, ADRParams{Title: "Second", Decision: "Two.", Supersedes: []string{"1"}})
		if !errors.Is(err, errBoom) {
			t.Fatalf("error = %v, want the store's", err)
		}
		for _, w := range []string{"adr/0002-second was recorded", "marking adr/0001-first superseded failed"} {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("error %q lacks %q, which tells the caller what state the notebook is in", err, w)
			}
		}
	})
}

func TestSetADRStatusStoreFailures(t *testing.T) {
	setup := func(t *testing.T) (*Service, *memStore, string) {
		svc, mem := newMemService(t)
		n, err := svc.CreateADR(t.Context(), tnb, ADRParams{Title: "Use OKF", Decision: "We use OKF."})
		if err != nil {
			t.Fatal(err)
		}
		return svc, mem, "bundles/nb/" + string(n.ID)
	}
	t.Run("a collision is retried", func(t *testing.T) {
		svc, mem, key := setup(t)
		before := mem.count("put", key)
		mem.failNext("put", key, ErrConflict, 1)
		n, err := svc.SetADRStatus(t.Context(), tnb, "1", ADRAccepted, Change{})
		if err != nil || n.ADRStatus() != ADRAccepted || n.Status != StatusStable {
			t.Fatalf("SetADRStatus = %q %q, %v", n.ADRStatus(), n.Status, err)
		}
		if got := mem.count("put", key) - before; got != 2 {
			t.Errorf("attempts = %d, want 2", got)
		}
	})
	t.Run("persistent collisions give up", func(t *testing.T) {
		svc, mem, key := setup(t)
		before := mem.count("put", key)
		mem.failNext("put", key, ErrConflict, -1)
		if _, err := svc.SetADRStatus(t.Context(), tnb, "1", ADRAccepted, Change{}); !errors.Is(err, ErrConflict) {
			t.Errorf("error = %v, want ErrConflict", err)
		}
		if got := mem.count("put", key) - before; got != writeAttempts {
			t.Errorf("attempts = %d, want %d", got, writeAttempts)
		}
	})
	t.Run("store error", func(t *testing.T) {
		svc, mem, key := setup(t)
		mem.failNext("put", key, errBoom, -1)
		if _, err := svc.SetADRStatus(t.Context(), tnb, "1", ADRAccepted, Change{}); !errors.Is(err, errBoom) {
			t.Errorf("error = %v, want the store's", err)
		}
	})
	t.Run("the reason reaches the log", func(t *testing.T) {
		svc, mem, _ := setup(t)
		if _, err := svc.SetADRStatus(t.Context(), tnb, "1", ADRRejected, Change{Summary: "too costly"}); err != nil {
			t.Fatal(err)
		}
		if log := string(mem.data["bundles/nb/log.md"]); !strings.Contains(log, "status rejected: too costly") {
			t.Errorf("log.md lacks the reason:\n%s", log)
		}
	})
}
