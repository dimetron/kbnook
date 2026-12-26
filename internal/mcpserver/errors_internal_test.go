package mcpserver

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dimetron/kbnook/internal/notebook"
	"github.com/dimetron/kbnook/internal/store"
)

// A call whose context ended reports cancellation, not a server fault, and
// does not log an error for it.
func TestToolErrorOnCancelledContext(t *testing.T) {
	h := &handlers{log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := h.toolError(ctx, "note_search", errors.New("context canceled while reading"))
	if err == nil || !strings.Contains(err.Error(), "note_search was cancelled") {
		t.Errorf("err = %v, want a cancellation message naming the tool", err)
	}
}

// The SDK only routes URIs that match the template, so a malformed one
// reaches readNote only if that routing changes; the handler must still
// say "not found" rather than guess.
func TestReadNoteRejectsMalformedURIs(t *testing.T) {
	st, err := store.OpenFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := &handlers{svc: notebook.NewService(st), def: "agent-a", log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for _, uri := range []string{
		"http://agent-a/a",           // wrong scheme
		"kbnook://agent-a",           // no note ID
		"kbnook://agent-a/Not Valid", // ID that cannot exist
		"kbnook://agent-a/",          // empty ID
	} {
		_, err := h.readNote(t.Context(), &mcp.ReadResourceRequest{Params: &mcp.ReadResourceParams{URI: uri}})
		if err == nil || !strings.Contains(err.Error(), "Resource not found: ") {
			t.Errorf("readNote(%q) error = %v, want resource not found with a reason", uri, err)
		}
	}
}

func TestWithLinksReportsUnencodableResult(t *testing.T) {
	if _, err := withLinks(make(chan int)); err == nil || !strings.Contains(err.Error(), "encoding the result") {
		t.Errorf("err = %v, want an encoding error", err)
	}
}

// A part never splits a character, at either end.
func TestCutBodyKeepsRunesWhole(t *testing.T) {
	for _, tc := range []struct {
		body          string
		offset, limit int
		start, end    int
	}{
		{"abcdef", 0, 3, 0, 3},
		{"abcdef", 2, 100, 2, 6},
		{"éééé", 0, 3, 0, 2}, // the limit lands inside the second é: step back
		{"éééé", 1, 4, 2, 6}, // the offset lands inside the first é: step forward
		{"", 0, 5, 0, 0},
	} {
		start, end := cutBody(tc.body, tc.offset, tc.limit)
		if start != tc.start || end != tc.end {
			t.Errorf("cutBody(%q, %d, %d) = %d, %d; want %d, %d", tc.body, tc.offset, tc.limit, start, end, tc.start, tc.end)
		}
	}
}
