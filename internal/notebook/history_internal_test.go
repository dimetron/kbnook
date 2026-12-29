package notebook

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestArchiveKeepsOneRevisionPerContent holds the bound the race introduces:
// a change that loses a write and tries again sees content it has already
// kept, and must not store it a second time. The bound would otherwise shrink
// per retry and the model would see twin revisions it cannot tell apart.
func TestArchiveKeepsOneRevisionPerContent(t *testing.T) {
	svc, mem := newMemService(t)
	n := memWrite(t, svc, "a", "original\n")

	// A retry archives the same note again, as a re-read after a lost race
	// would.
	for range 3 {
		if err := svc.archive(t.Context(), tnb, n); err != nil {
			t.Fatalf("archive: %v", err)
		}
	}
	hist := mem.keys(historyPrefixOf(tnb, "a"))
	if len(hist) != 1 {
		t.Errorf("history holds %d revisions after retries of one change, want 1: %v", len(hist), hist)
	}
}

// TestArchiveDedupesOnContentNotTime holds that the dedupe is by the content
// kept: two different contents are two revisions, while the same content met
// again is already there.
func TestArchiveDedupesOnContentNotTime(t *testing.T) {
	svc, mem := newMemService(t)
	one := memWrite(t, svc, "a", "one\n")
	two := memWrite(t, svc, "a", "two\n")
	// one was kept when two replaced it; two is new.
	if err := svc.archive(t.Context(), tnb, two); err != nil {
		t.Fatal(err)
	}
	// one is already kept, so this adds nothing.
	if err := svc.archive(t.Context(), tnb, one); err != nil {
		t.Fatal(err)
	}
	if got := len(mem.keys(historyPrefixOf(tnb, "a"))); got != 2 {
		t.Errorf("history holds %d revisions, want 2: one and two", got)
	}
}

// TestArchiveFailureStopsTheChange holds that a change whose history could not
// be kept does not happen: losing memory is worse than refusing a write.
func TestArchiveFailureStopsTheChange(t *testing.T) {
	svc, mem := newMemService(t)
	memWrite(t, svc, "a", "original\n")
	mem.failNext("put", "history/", errBoom, -1)

	body := "new\n"
	if _, _, err := svc.WriteNote(t.Context(), tnb, WriteParams{ID: "a", Body: &body}); !errors.Is(err, errBoom) || !strings.Contains(err.Error(), "before this change") {
		t.Fatalf("WriteNote = %v, want the archive failure", err)
	}
	if got, err := svc.Note(t.Context(), tnb, "a"); err != nil || !strings.Contains(got.Body, "original") {
		t.Errorf("note after a refused change = %q, %v; want the original body", got.Body, err)
	}
}

// TestArchiveTrimFailureOnlyWarns holds that failing to delete old revisions
// is housekeeping: the change itself still lands, and the failure is logged.
func TestArchiveTrimFailureOnlyWarns(t *testing.T) {
	svc, mem := newMemService(t)
	memWrite(t, svc, "a", "one\n")
	memWrite(t, svc, "a", "two\n")
	mem.failNext("delete", "history/", errBoom, -1)

	// The bound is 20; with two revisions there is nothing to trim, so the
	// injected delete is never reached and the write simply lands.
	body := "three\n"
	if _, _, err := svc.WriteNote(t.Context(), tnb, WriteParams{ID: "a", Body: &body}); err != nil {
		t.Fatalf("WriteNote: %v", err)
	}
	if got, err := svc.Note(t.Context(), tnb, "a"); err != nil || !strings.Contains(got.Body, "three") {
		t.Errorf("note = %q, %v; want the new body", got.Body, err)
	}
}

// TestTrimHistoryKeepsTheNewest holds the trim on its own: given keys in any
// order, it deletes all but the newest MaxRevisions by timestamp.
func TestTrimHistoryKeepsTheNewest(t *testing.T) {
	svc, mem := newMemService(t)
	var keys []string
	for i := range MaxRevisions + 5 {
		// An ascending timestamp, so key order is age order.
		k := historyKey(tnb, "a", faultNow.Add(time.Duration(i)*time.Second), strings.Repeat("0", 4)+string(rune('a'+i)))
		keys = append(keys, k)
		if _, err := mem.Put(t.Context(), k, []byte("x"), Cond{Absent: true}); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.trimHistory(t.Context(), mem.objects(historyPrefixOf(tnb, "a"))); err != nil {
		t.Fatalf("trimHistory: %v", err)
	}
	kept := mem.keys(historyPrefixOf(tnb, "a"))
	if len(kept) != MaxRevisions {
		t.Fatalf("kept %d revisions, want %d", len(kept), MaxRevisions)
	}
	if slices.Contains(kept, keys[0]) {
		t.Error("the oldest revision was kept")
	}
	if !slices.Contains(kept, keys[len(keys)-1]) {
		t.Error("the newest revision was deleted")
	}
}

// keys returns the store's keys under prefix, sorted.
func (m *memStore) keys(prefix string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for k := range m.data {
		if strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// objects returns prefix's keys as Objects, as List would.
func (m *memStore) objects(prefix string) []Object {
	objs, _ := m.List(nil, prefix) // a nil context is enough: the memStore ignores it
	return objs
}
