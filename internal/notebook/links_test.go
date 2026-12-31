package notebook_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/dimetron/kbnook/internal/notebook"
)

func TestNoteLinks(t *testing.T) {
	svc, _ := newService(t)
	tests := []struct {
		name string
		id   string
		body string
		want string // space-separated IDs
	}{
		{"bundle-root link", "a/note", "See [orders](/tables/orders.md).", "tables/orders"},
		{"relative to the note's directory", "a/note", "[x](sibling.md) [y](./deep/er.md) [z](../top.md)", "a/deep/er a/sibling top"},
		{"anchor, query and title are not part of the ID", "n", `[x](/a.md#schema) [y](/b.md?v=1) [z](/c.md "Title") [w](</d.md>)`, "a b c d"},
		{"duplicates collapse", "n", "[x](/a.md) and again [x](/a.md)", "a"},
		{"external and non-note targets are ignored", "n", "[u](https://example.com/x.md) [p](//example.com/x.md) [m](mailto:a@b.md) [d](/dir/) [i](/img.png) [h](#top)", ""},
		{"links out of the bundle are ignored", "n", "[x](../../etc/passwd.md) [y](/../x.md)", ""},
		{"the index, the log and the note itself are ignored", "n", "[i](/index.md) [l](/sub/log.md) [self](/n.md)", ""},
		{"links in code are examples, not relationships", "n", "Use `[x](/inline.md)`.\n\n```md\n[y](/fenced.md)\n```\n\n[z](/real.md)", "real"},
		{"no links", "n", "plain text with (parentheses) and [brackets]", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := write(t, svc, tt.id, tt.body)
			var got []string
			for _, id := range n.Links() {
				got = append(got, string(id))
			}
			if strings.Join(got, " ") != tt.want {
				t.Errorf("links of %q = %q, want %q", tt.body, got, tt.want)
			}
		})
	}
}

func linkIDs(links []notebook.Link) string {
	var ids []string
	for _, l := range links {
		id := string(l.ID)
		if l.Missing {
			id += "(missing)"
		}
		ids = append(ids, id)
	}
	return strings.Join(ids, " ")
}

func TestGraph(t *testing.T) {
	svc, _ := newService(t)
	ctx := t.Context()
	write(t, svc, "services/billing", "Billing. Owned by [Ada](/people/ada.md). Depends on [ledger](ledger.md).")
	write(t, svc, "people/ada", "Ada.", func(p *notebook.WriteParams) { p.Title = ptr("Ada Lovelace") })
	write(t, svc, "runbooks/refund", "Refunds touch [billing](/services/billing.md); ask [Ada](/people/ada.md).")

	graph := func(id notebook.NoteID) (string, string) {
		t.Helper()
		n, err := svc.Note(ctx, nb, id)
		if err != nil {
			t.Fatal(err)
		}
		out, in, err := svc.Graph(ctx, nb, n)
		if err != nil {
			t.Fatalf("Graph(%s): %v", id, err)
		}
		return linkIDs(out), linkIDs(in)
	}

	t.Run("links out, with missing targets flagged", func(t *testing.T) {
		out, in := graph("services/billing")
		if out != "people/ada services/ledger(missing)" || in != "runbooks/refund" {
			t.Errorf("billing: links %q, backlinks %q", out, in)
		}
	})
	t.Run("backlinks carry titles", func(t *testing.T) {
		n, _ := svc.Note(ctx, nb, "runbooks/refund")
		out, _, err := svc.Graph(ctx, nb, n)
		if err != nil || len(out) != 2 || out[0].Title != "Ada Lovelace" {
			t.Errorf("refund links = %+v, %v; want Ada's title on the first", out, err)
		}
		if _, in := graph("people/ada"); in != "runbooks/refund services/billing" {
			t.Errorf("ada backlinks = %q", in)
		}
	})
	t.Run("the graph follows edits and deletions", func(t *testing.T) {
		if _, err := svc.EditNote(ctx, nb, notebook.EditParams{ID: "runbooks/refund", Old: "; ask [Ada](/people/ada.md)"}); err != nil {
			t.Fatal(err)
		}
		if _, in := graph("people/ada"); in != "services/billing" {
			t.Errorf("after removing the link from refund, ada backlinks = %q", in)
		}
		write(t, svc, "services/ledger", "Ledger.")
		if out, _ := graph("services/billing"); out != "people/ada services/ledger" {
			t.Errorf("after writing the missing note, billing links = %q", out)
		}
		if err := svc.DeleteNote(ctx, nb, "people/ada", notebook.Change{}); err != nil {
			t.Fatal(err)
		}
		if out, _ := graph("services/billing"); out != "people/ada(missing) services/ledger" {
			t.Errorf("after deleting ada, billing links = %q", out)
		}
	})
	t.Run("note_list can filter to backlinks", func(t *testing.T) {
		notes, _, err := svc.ListNotes(ctx, nb, notebook.ListParams{LinkedTo: "services/billing"})
		if err != nil || len(notes) != 1 || notes[0].ID != "runbooks/refund" {
			t.Errorf("ListNotes(LinkedTo billing) = %v, %v; want only runbooks/refund", notes, err)
		}
	})
}

func TestGraphIncludesADRSupersession(t *testing.T) {
	svc, _ := newService(t)
	ctx := t.Context()
	old := createADR(t, svc, notebook.ADRParams{Title: "Use SQLite", Decision: "SQLite."})
	repl := createADR(t, svc, notebook.ADRParams{Title: "Use files", Decision: "Files.", Supersedes: []string{"1"}})

	if !slices.Contains(repl.Links(), old.ID) {
		t.Errorf("new ADR links = %v, want the decision it supersedes", repl.Links())
	}
	old, err := svc.Note(ctx, nb, old.ID)
	if err != nil {
		t.Fatal(err)
	}
	out, in, err := svc.Graph(ctx, nb, old)
	if err != nil || linkIDs(out) != string(repl.ID) || linkIDs(in) != string(repl.ID) {
		t.Errorf("superseded ADR: links %q, backlinks %q, err %v; want its replacement both ways", linkIDs(out), linkIDs(in), err)
	}
}
