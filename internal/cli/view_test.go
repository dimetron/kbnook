package cli

import (
	"bytes"
	"strings"
	"testing"
)

// printNote ends the output with a newline whether or not the body does.
func TestPrintNoteEndsWithANewline(t *testing.T) {
	for _, body := range []string{"text\n", "text", ""} {
		var w bytes.Buffer
		printNote(&w, readView{noteView: noteView{ID: "a", Type: "Note"}, Body: body})
		if got := w.String(); !strings.HasSuffix(got, "\n") || strings.HasSuffix(got, "\n\n") && body != "" {
			t.Errorf("body %q printed as %q, want one trailing newline", body, got)
		}
	}
}
