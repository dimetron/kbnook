package notebook_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/dimetron/kbnook/internal/notebook"
)

func createADR(t *testing.T, svc *notebook.Service, p notebook.ADRParams) notebook.Note {
	t.Helper()
	p.Actor = "test/1"
	n, err := svc.CreateADR(t.Context(), nb, p)
	if err != nil {
		t.Fatalf("create ADR %q: %v", p.Title, err)
	}
	return n
}

func TestCreateADR(t *testing.T) {
	svc, dir := newService(t)

	first := createADR(t, svc, notebook.ADRParams{
		Title:        "Store notes as OKF markdown!",
		Context:      "Agents and humans both read the notes.",
		Decision:     "We store every note as an OKF concept. Nothing else.",
		Consequences: "No database.",
	})
	if first.ID != "adr/0001-store-notes-as-okf-markdown" {
		t.Errorf("ID = %q, want adr/0001-store-notes-as-okf-markdown", first.ID)
	}
	if first.Type != notebook.ADRType || first.ADRStatus() != notebook.ADRProposed || first.Status != notebook.StatusDraft {
		t.Errorf("type %q, adr status %q, status %q; want ADR, proposed, draft", first.Type, first.ADRStatus(), first.Status)
	}
	if first.Description != "We store every note as an OKF concept." {
		t.Errorf("description = %q, want the decision's first sentence", first.Description)
	}

	want := `---
type: ADR
title: "Store notes as OKF markdown!"
description: We store every note as an OKF concept.
tags: [adr]
status: draft
generated: { by: test/1, at: 2026-12-20T10:00:00Z }
adr_status: proposed
---

# Context

Agents and humans both read the notes.

# Decision

We store every note as an OKF concept. Nothing else.

# Consequences

No database.
`
	if got := readFile(t, dir, "bundles", "agent-a", "adr", "0001-store-notes-as-okf-markdown.md"); got != want {
		t.Errorf("stored ADR:\ngot:\n%s\nwant:\n%s", got, want)
	}

	second := createADR(t, svc, notebook.ADRParams{Title: "Second", Decision: "D.", Status: notebook.ADRAccepted})
	if !strings.HasPrefix(string(second.ID), "adr/0002-") || second.Status != notebook.StatusStable {
		t.Errorf("second ADR = %q status %q; want number 0002 and stable", second.ID, second.Status)
	}

	t.Run("rejected arguments", func(t *testing.T) {
		for name, p := range map[string]notebook.ADRParams{
			"empty title":    {Decision: "D."},
			"empty decision": {Title: "T"},
		} {
			_, err := svc.CreateADR(t.Context(), nb, p)
			if _, ok := errors.AsType[*notebook.ValidationError](err); !ok {
				t.Errorf("%s: error = %v, want a *ValidationError", name, err)
			}
		}
	})
}

func TestADRSupersede(t *testing.T) {
	svc, _ := newService(t)
	ctx := t.Context()
	old := createADR(t, svc, notebook.ADRParams{Title: "Use SQLite", Decision: "SQLite.", Status: notebook.ADRAccepted})
	other := createADR(t, svc, notebook.ADRParams{Title: "Use FTS5", Decision: "FTS5.", Status: notebook.ADRAccepted})

	// One reference by number, one by note ID.
	repl := createADR(t, svc, notebook.ADRParams{Title: "Use plain files", Decision: "Files.", Supersedes: []string{"1", string(other.ID)}})

	if got := repl.Extra()["supersedes"]; got != "[/adr/0001-use-sqlite.md, /adr/0002-use-fts5.md]" {
		t.Errorf("new ADR supersedes = %q", got)
	}
	for _, id := range []notebook.NoteID{old.ID, other.ID} {
		n, err := svc.Note(ctx, nb, id)
		if err != nil {
			t.Fatal(err)
		}
		if n.ADRStatus() != notebook.ADRSuperseded || n.Status != notebook.StatusDeprecated || n.Extra()["superseded_by"] != "/adr/0003-use-plain-files.md" {
			t.Errorf("%s: adr status %q, status %q, superseded_by %q; want superseded, deprecated, a link to ADR 3",
				id, n.ADRStatus(), n.Status, n.Extra()["superseded_by"])
		}
		if !strings.Contains(n.Body, "# Decision") {
			t.Errorf("%s lost its body when it was superseded", id)
		}
	}

	t.Run("a superseded decision is closed", func(t *testing.T) {
		_, err := svc.SetADRStatus(ctx, nb, "1", notebook.ADRAccepted, notebook.Change{})
		if _, ok := errors.AsType[*notebook.ValidationError](err); !ok {
			t.Errorf("error = %v, want a *ValidationError", err)
		}
	})
	t.Run("superseding an unknown ADR fails and records nothing", func(t *testing.T) {
		_, err := svc.CreateADR(ctx, nb, notebook.ADRParams{Title: "Ghost", Decision: "D.", Supersedes: []string{"42"}})
		if !errors.Is(err, notebook.ErrNotFound) {
			t.Errorf("error = %v, want ErrNotFound", err)
		}
		if notes, _, _ := svc.ListNotes(ctx, nb, notebook.ListParams{Prefix: "adr/"}); len(notes) != 3 {
			t.Errorf("%d ADRs after the failed create, want 3", len(notes))
		}
	})
	t.Run("a plain note cannot be superseded as an ADR", func(t *testing.T) {
		write(t, svc, "plain", "x")
		_, err := svc.CreateADR(ctx, nb, notebook.ADRParams{Title: "X", Decision: "D.", Supersedes: []string{"plain"}})
		if !errors.Is(err, notebook.ErrNotFound) {
			t.Errorf("error = %v, want ErrNotFound", err)
		}
	})
}

func TestSetADRStatus(t *testing.T) {
	svc, _ := newService(t)
	ctx := t.Context()
	adr := createADR(t, svc, notebook.ADRParams{Title: "Use OKF", Decision: "OKF."})

	for _, ref := range []string{"1", "ADR-0001", string(adr.ID), "/" + string(adr.ID) + ".md"} {
		n, err := svc.SetADRStatus(ctx, nb, ref, notebook.ADRAccepted, notebook.Change{Actor: "test/1"})
		if err != nil || n.ADRStatus() != notebook.ADRAccepted || n.Status != notebook.StatusStable {
			t.Errorf("SetADRStatus(%q) = adr status %q, status %q, err %v; want accepted, stable", ref, n.ADRStatus(), n.Status, err)
		}
	}
	if n, err := svc.SetADRStatus(ctx, nb, "1", notebook.ADRRejected, notebook.Change{}); err != nil || n.Status != notebook.StatusDeprecated {
		t.Errorf("rejecting: status %q, err %v; want deprecated", n.Status, err)
	}
	if _, err := svc.SetADRStatus(ctx, nb, "7", notebook.ADRAccepted, notebook.Change{}); !errors.Is(err, notebook.ErrNotFound) {
		t.Errorf("unknown ADR: error = %v, want ErrNotFound", err)
	}
	if _, err := notebook.ParseADRStatus("superseded"); err == nil {
		t.Errorf("ParseADRStatus accepted superseded, which only adr_create may set")
	}
}

func TestADRIDsFromTitles(t *testing.T) {
	tests := []struct {
		title string
		want  notebook.NoteID
	}{
		{"Use S3", "adr/0001-use-s3"},
		{"  Größe & <Scope>?  ", "adr/0002-gr-e-scope"},
		{"!!!", "adr/0003-decision"},
		{"Store notebooks as versioned blobs on a filesystem or S3 without a database", "adr/0004-store-notebooks-as-versioned-blobs-on-a-filesystem-or-s3"},
		{strings.Repeat("x", 90), notebook.NoteID("adr/0005-" + strings.Repeat("x", 60))},
	}
	svc, _ := newService(t)
	for _, tt := range tests {
		if got := createADR(t, svc, notebook.ADRParams{Title: tt.title, Decision: "D."}).ID; got != tt.want {
			t.Errorf("ADR titled %q got ID %q, want %q", tt.title, got, tt.want)
		}
	}
}

func TestADRDescriptionIsTheFirstSentenceOfTheDecision(t *testing.T) {
	svc, _ := newService(t)
	tests := []struct{ decision, want string }{
		{"We use OKF. It is plain markdown.", "We use OKF."},
		{"The server exposes ten tools:\n\n- one\n- two", "The server exposes ten tools:"},
		{"Wrapped\nline, one sentence", "Wrapped line, one sentence"},
	}
	for _, tt := range tests {
		if got := createADR(t, svc, notebook.ADRParams{Title: "T", Decision: tt.decision}).Description; got != tt.want {
			t.Errorf("decision %q gave description %q, want %q", tt.decision, got, tt.want)
		}
	}
}

func TestADRReferences(t *testing.T) {
	svc, _ := newService(t)
	first := createADR(t, svc, notebook.ADRParams{Title: "Use OKF", Decision: "We use OKF."})
	write(t, svc, "notes/plain", "not a decision")

	for _, ref := range []string{"1", "0001", "ADR-1", "adr-0001", string(first.ID), "/" + string(first.ID) + ".md"} {
		n, err := svc.SetADRStatus(t.Context(), nb, ref, notebook.ADRAccepted, notebook.Change{})
		if err != nil || n.ID != first.ID {
			t.Errorf("SetADRStatus(%q) = %q, %v; want %q", ref, n.ID, err, first.ID)
		}
	}
	for _, ref := range []string{"9", "adr/0009-missing", "notes/plain"} {
		if _, err := svc.SetADRStatus(t.Context(), nb, ref, notebook.ADRAccepted, notebook.Change{}); !errors.Is(err, notebook.ErrNotFound) {
			t.Errorf("SetADRStatus(%q) error = %v, want ErrNotFound", ref, err)
		}
	}
	_, err := svc.SetADRStatus(t.Context(), nb, "Not An ID!", notebook.ADRAccepted, notebook.Change{})
	var ve *notebook.ValidationError
	if !errors.As(err, &ve) || ve.Field != "id" {
		t.Errorf("a malformed reference: error = %v, want an id ValidationError", err)
	}
	_, err = svc.CreateADR(t.Context(), nb, notebook.ADRParams{Title: "Second", Decision: "Two.", Supersedes: []string{"7"}})
	if !errors.Is(err, notebook.ErrNotFound) {
		t.Errorf("superseding a decision that does not exist: error = %v, want ErrNotFound", err)
	}
	if notes, _, _ := svc.ListNotes(t.Context(), nb, notebook.ListParams{Prefix: "adr/"}); len(notes) != 1 {
		t.Errorf("%d ADRs after a refused supersede, want only the first", len(notes))
	}
}
