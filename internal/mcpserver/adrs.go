package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dimetron/kbnook/internal/notebook"
)

func (h *handlers) registerADRs(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "adr_create",
		Description: "Record an architecture decision as the notebook's next numbered ADR: a note at adr/NNNN-title with Context, Decision and Consequences sections. " +
			"Use it when a choice was made that future work must respect, and to reverse an earlier decision: list the old ADRs in supersedes and they are marked superseded and linked both ways. " +
			"ADRs are ordinary notes afterwards: find them with note_list prefix \"adr/\" or note_search type \"ADR\", read them with note_read.",
		Annotations: additive("Create ADR", false),
	}, h.adrCreate)

	mcp.AddTool(s, &mcp.Tool{
		Name: "adr_update",
		Description: "Change the status of an ADR: proposed to accepted or rejected, or accepted to deprecated. " +
			"The decision text stays as written; to replace a decision with a new one use adr_create with supersedes.",
		Annotations: additive("Update ADR status", true),
	}, h.adrUpdate)
}

type adrCreateInput struct {
	Notebook     string   `json:"notebook,omitempty" jsonschema:"notebook ID; defaults to your own notebook"`
	Title        string   `json:"title" jsonschema:"short noun phrase naming the decision, e.g. Store notes as OKF markdown"`
	Context      string   `json:"context,omitempty" jsonschema:"markdown: the situation and forces that make a decision necessary, and the options considered"`
	Decision     string   `json:"decision" jsonschema:"markdown: what was decided, in active voice; its first sentence becomes the ADR's description"`
	Consequences string   `json:"consequences,omitempty" jsonschema:"markdown: what becomes easier, harder or required as a result"`
	Status       string   `json:"status,omitempty" jsonschema:"proposed (the default), accepted or rejected"`
	Supersedes   []string `json:"supersedes,omitempty" jsonschema:"earlier ADRs this one replaces, each as a number (3) or note ID (adr/0003-use-sqlite)"`
}

func (h *handlers) adrCreate(ctx context.Context, req *mcp.CallToolRequest, in adrCreateInput) (*mcp.CallToolResult, noteInfo, error) {
	fail := func(err error) (*mcp.CallToolResult, noteInfo, error) {
		return nil, noteInfo{}, h.toolError(ctx, "adr_create", err)
	}
	nb, err := h.notebookOf(ctx, in.Notebook)
	if err != nil {
		return fail(err)
	}
	status := notebook.ADRProposed
	if in.Status != "" {
		if status, err = notebook.ParseADRStatus(in.Status); err != nil {
			return fail(err)
		}
	}
	n, err := h.svc.CreateADR(ctx, nb, notebook.ADRParams{
		Title:        in.Title,
		Context:      in.Context,
		Decision:     in.Decision,
		Consequences: in.Consequences,
		Status:       status,
		Supersedes:   in.Supersedes,
		Change:       change(req, ""),
	})
	if err != nil {
		return fail(err)
	}
	out := infoOf(nb, n)
	res, err := withLinks(out, noteLink(nb, n))
	return res, out, err
}

type adrUpdateInput struct {
	Notebook string `json:"notebook,omitempty" jsonschema:"notebook ID; defaults to your own notebook"`
	ADR      string `json:"adr" jsonschema:"the ADR, as its number (3) or note ID (adr/0003-use-sqlite)"`
	Status   string `json:"status" jsonschema:"new status: proposed, accepted, rejected or deprecated"`
	Summary  string `json:"summary,omitempty" jsonschema:"one line for the notebook log saying why the status changed"`
}

func (h *handlers) adrUpdate(ctx context.Context, req *mcp.CallToolRequest, in adrUpdateInput) (*mcp.CallToolResult, noteInfo, error) {
	fail := func(err error) (*mcp.CallToolResult, noteInfo, error) {
		return nil, noteInfo{}, h.toolError(ctx, "adr_update", err)
	}
	nb, err := h.notebookOf(ctx, in.Notebook)
	if err != nil {
		return fail(err)
	}
	status, err := notebook.ParseADRStatus(in.Status)
	if err != nil {
		return fail(err)
	}
	n, err := h.svc.SetADRStatus(ctx, nb, in.ADR, status, change(req, in.Summary))
	if err != nil {
		return fail(err)
	}
	out := infoOf(nb, n)
	res, err := withLinks(out, noteLink(nb, n))
	return res, out, err
}
