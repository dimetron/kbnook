package mcpserver

import (
	"context"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dimetron/kbnook/internal/notebook"
)

func (h *handlers) registerNotebooks(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "notebook_list",
		Description: "List the notebooks on this server, sorted by ID. " +
			"Use it to find shared notebooks beside your own; you never need it to use your own notebook, which every tool defaults to. " +
			"Returns each notebook's ID, title and description, and default_notebook, the ID of your own.",
		Annotations: readOnly("List notebooks"),
	}, h.notebookList)

	mcp.AddTool(s, &mcp.Tool{
		Name: "notebook_create",
		Description: "Create a new, empty notebook: a separate wiki with its own notes, index and log. " +
			"Use it for knowledge that several agents share or for a subject that deserves its own namespace. " +
			"Your own notebook already exists; do not create it. Fails if the ID is taken.",
		Annotations: additive("Create notebook", false),
	}, h.notebookCreate)
}

type notebookInfo struct {
	ID          string `json:"id" jsonschema:"notebook ID; pass it as the notebook argument of other tools"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	CreatedAt   string `json:"created_at" jsonschema:"RFC 3339 creation time"`
}

func notebookInfoOf(nb notebook.Notebook) notebookInfo {
	return notebookInfo{ID: string(nb.ID), Title: nb.Title, Description: nb.Description, CreatedAt: nb.Created.Format(time.RFC3339)}
}

type notebookListInput struct {
	Limit  int    `json:"limit,omitempty" jsonschema:"max notebooks to return, default 20, max 100"`
	Cursor string `json:"cursor,omitempty" jsonschema:"next_cursor from a previous call"`
}

type notebookListOutput struct {
	Notebooks       []notebookInfo `json:"notebooks"`
	DefaultNotebook string         `json:"default_notebook" jsonschema:"your own notebook, used when a tool is called without a notebook argument"`
	NextCursor      string         `json:"next_cursor,omitempty" jsonschema:"pass as cursor to get the next page; absent on the last page"`
}

func (h *handlers) notebookList(ctx context.Context, _ *mcp.CallToolRequest, in notebookListInput) (*mcp.CallToolResult, notebookListOutput, error) {
	if _, err := h.notebookOf(ctx, ""); err != nil { // so the caller's own notebook is listed
		return nil, notebookListOutput{}, h.toolError(ctx, "notebook_list", err)
	}
	nbs, next, err := h.svc.Notebooks(ctx, notebook.Page{Limit: in.Limit, Cursor: in.Cursor})
	if err != nil {
		return nil, notebookListOutput{}, h.toolError(ctx, "notebook_list", err)
	}
	out := notebookListOutput{Notebooks: make([]notebookInfo, len(nbs)), DefaultNotebook: string(h.def), NextCursor: next}
	for i, nb := range nbs {
		out.Notebooks[i] = notebookInfoOf(nb)
	}
	return nil, out, nil
}

type notebookCreateInput struct {
	ID          string `json:"id" jsonschema:"ID for the new notebook: lowercase letters, digits, '-', '_' or '.', e.g. team-platform"`
	Title       string `json:"title,omitempty" jsonschema:"display name; defaults to the ID"`
	Description string `json:"description,omitempty" jsonschema:"one line saying what the notebook is about"`
}

func (h *handlers) notebookCreate(ctx context.Context, _ *mcp.CallToolRequest, in notebookCreateInput) (*mcp.CallToolResult, notebookInfo, error) {
	id, err := notebook.ParseNotebookID(in.ID)
	if err != nil {
		return nil, notebookInfo{}, h.toolError(ctx, "notebook_create", err)
	}
	nb, err := h.svc.CreateNotebook(ctx, id, in.Title, in.Description)
	if err != nil {
		return nil, notebookInfo{}, h.toolError(ctx, "notebook_create", err)
	}
	return nil, notebookInfoOf(nb), nil
}
