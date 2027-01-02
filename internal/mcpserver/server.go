// Package mcpserver exposes the notebook domain as MCP tools. Handlers are
// thin: they validate arguments, call notebook.Service and shape the result.
package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dimetron/kbnook/internal/notebook"
)

// Config is what a server needs besides the service.
type Config struct {
	// Version is reported to clients as the server version.
	Version string
	// DefaultNotebook is the notebook tools use when the caller names none:
	// the connecting agent's own memory. It is created on first use.
	DefaultNotebook notebook.NotebookID
	// Logger receives unexpected handler failures. It must not write to
	// stdout, which carries the protocol on stdio.
	Logger *slog.Logger
	// SchemaCache, if set, is shared by servers built for different
	// sessions so tool schemas are derived once.
	SchemaCache *mcp.SchemaCache
}

// New returns an MCP server serving svc. The same constructor backs the
// stdio transport and every Streamable HTTP session.
func New(svc *notebook.Service, cfg Config) *mcp.Server {
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	s := mcp.NewServer(
		&mcp.Implementation{Name: "kbnook", Title: "KBnoOK knowledge notebooks", Version: cfg.Version},
		&mcp.ServerOptions{
			Instructions: fmt.Sprintf(instructions, cfg.DefaultNotebook),
			Logger:       cfg.Logger,
			SchemaCache:  cfg.SchemaCache,
			Capabilities: &mcp.ServerCapabilities{}, // inferred from the tools and resources added
		},
	)
	h := &handlers{svc: svc, def: cfg.DefaultNotebook, log: cfg.Logger}
	h.registerNotebooks(s)
	h.registerNotes(s)
	h.registerADRs(s)
	h.registerResources(s)
	registerSkills(s)
	return s
}

// The capture policy says what a notebook is for (ADR 9, item 1). Each
// sentence is quoted word for word by the server instructions and by the
// tools it concerns, so a model reads the same rule wherever it looks;
// TestCapturePolicyIsQuoted holds them to it.
const (
	policySearch = "Search before answering from assumption whenever earlier work may have recorded something; an empty result means nothing was recorded, not that the thing is false, so treat it as a gap to investigate."
	policyStore  = "Store decisions and their reasons, corrections, preferences, and what cost effort to find out; do not store what the code or its docs already say, summaries of the conversation, guesses, or secrets."
	policyFix    = "When a note is wrong or outdated, fix it in place with note_edit or note_write instead of writing a second note."
)

// instructions is formatted with the session's own notebook.
const instructions = `kbnook keeps knowledge in notebooks: isolated wikis of markdown notes in the Open Knowledge Format (OKF).

Your own notebook is %q. Every tool uses it unless you pass "notebook", so treat it as your long-term memory: it persists across sessions and no other agent writes to it by default.

What a notebook is for:
- ` + policySearch + `
- ` + policyStore + `
- ` + policyFix + `

How to use it:
- Start of a task: note_read id "index" for the table of contents, or note_search for what you need. Read before you assume.
- Learned something durable: note_write a focused note, one topic per note, with a one-line description. Use path-like IDs such as "projects/kbnook" to group notes.
- Changing part of a note: note_edit replaces exact text or appends, without resending the note.
- Architecture decisions: adr_create records one as a numbered ADR; adr_update moves it from proposed to accepted or rejected. To reverse a decision, create a new ADR that supersedes it.
- Link related notes with markdown links to "/<id>.md": note_read returns each note's links and backlinks, so links are how you later get from one fact to the ones around it.
- Notes are also resources at kbnook://<notebook>/<id>; search hits and writes link to them.
- Other notebooks are for shared knowledge: notebook_list shows them.
- More guidance, as resources: skill://kbnook/SKILL.md on using notebooks, skill://ontology-pipeline/SKILL.md before building one for a whole domain, skill://book-to-course/SKILL.md to make a course from a book or teach one.`

type handlers struct {
	svc *notebook.Service
	def notebook.NotebookID
	log *slog.Logger
}

// notebookOf resolves a tool's optional notebook argument. The session's
// own notebook is created on first use; any other must already exist.
func (h *handlers) notebookOf(ctx context.Context, arg string) (notebook.NotebookID, error) {
	if arg == "" || arg == string(h.def) {
		_, err := h.svc.EnsureNotebook(ctx, h.def)
		return h.def, err
	}
	return notebook.ParseNotebookID(arg)
}

// actor names the calling client in OKF's "<producer>/<version>" form.
func actor(req *mcp.CallToolRequest) string {
	info := req.ClientInfo()
	if info == nil || info.Name == "" {
		return "kbnook"
	}
	name := strings.Join(strings.Fields(info.Name), "-")
	if info.Version == "" {
		return name
	}
	return name + "/" + info.Version
}

func change(req *mcp.CallToolRequest, summary string) notebook.Change {
	return notebook.Change{Actor: actor(req), Summary: summary}
}

// toolError turns a domain error into the message the calling model reads:
// what was wrong and what to try next. Anything unexpected is logged here,
// once, and reported generically.
func (h *handlers) toolError(ctx context.Context, tool string, err error) error {
	if ve, ok := errors.AsType[*notebook.ValidationError](err); ok {
		return fmt.Errorf("invalid %s: %s", ve.Field, ve.Reason)
	}
	switch {
	case errors.Is(err, notebook.ErrNotFound) && strings.HasPrefix(err.Error(), "notebook "):
		return fmt.Errorf("%v; call notebook_list to see the notebooks, or notebook_create to make this one", err)
	case errors.Is(err, notebook.ErrNotFound):
		return fmt.Errorf("%v; call note_list or note_search to find the right ID", err)
	case errors.Is(err, notebook.ErrConflict) && strings.HasPrefix(err.Error(), "notebook "):
		return fmt.Errorf("%v; use the existing notebook or pick another ID", err)
	case errors.Is(err, notebook.ErrConflict):
		return fmt.Errorf("%v; call note_read for the current content and version, then retry", err)
	case ctx.Err() != nil:
		return fmt.Errorf("%s was cancelled before it finished", tool)
	}
	h.log.ErrorContext(ctx, "tool failed", "tool", tool, "err", err)
	return fmt.Errorf("%s failed inside the server; retry once, and if it fails again report it to the operator", tool)
}

// noteInfo is a note without its body, as list, search and write tools
// return it.
type noteInfo struct {
	Notebook    string   `json:"notebook" jsonschema:"notebook the note is in"`
	ID          string   `json:"id" jsonschema:"note ID; pass it to note_read, note_edit or note_write"`
	Type        string   `json:"type" jsonschema:"OKF concept type, e.g. Note or ADR"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty" jsonschema:"one-line summary"`
	Tags        []string `json:"tags"`
	Status      string   `json:"status" jsonschema:"OKF lifecycle: draft, stable or deprecated"`
	ADRStatus   string   `json:"adr_status,omitempty" jsonschema:"for ADRs: proposed, accepted, rejected, deprecated or superseded"`
	UpdatedAt   string   `json:"updated_at,omitempty" jsonschema:"RFC 3339 time of the last content change"`
	StaleAfter  string   `json:"stale_after,omitempty" jsonschema:"RFC 3339 time from which the note should be re-checked before relying on it"`
	Stale       bool     `json:"stale" jsonschema:"true if stale_after has passed: verify the content before relying on it, then rewrite or delete the note"`
	UpdatedBy   string   `json:"updated_by,omitempty" jsonschema:"OKF actor that made the last change"`
	Version     string   `json:"version" jsonschema:"opaque content version; pass as if_version to note_write to avoid overwriting someone else's change"`
}

func infoOf(nb notebook.NotebookID, n notebook.Note) noteInfo {
	info := noteInfo{
		Notebook:    string(nb),
		ID:          string(n.ID),
		Type:        n.Type,
		Title:       n.Title,
		Description: n.Description,
		Tags:        append([]string{}, n.Tags...),
		Status:      string(n.Status),
		ADRStatus:   string(n.ADRStatus()),
		UpdatedBy:   n.GeneratedBy,
		Version:     n.Version,
	}
	if info.Status == "" {
		info.Status = string(notebook.StatusStable)
	}
	if !n.Updated.IsZero() {
		info.UpdatedAt = n.Updated.Format(time.RFC3339)
	}
	if !n.StaleAfter.IsZero() {
		info.StaleAfter = n.StaleAfter.Format(time.RFC3339)
		info.Stale = n.Stale(time.Now())
	}
	return info
}

func readOnly(title string) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{Title: title, ReadOnlyHint: true, IdempotentHint: true, OpenWorldHint: new(false)}
}

// additive describes a write that never destroys existing content.
func additive(title string, idempotent bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{Title: title, IdempotentHint: idempotent, DestructiveHint: new(false), OpenWorldHint: new(false)}
}

// destructive describes a write that can replace or remove content.
func destructive(title string, idempotent bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{Title: title, IdempotentHint: idempotent, DestructiveHint: new(true), OpenWorldHint: new(false)}
}
