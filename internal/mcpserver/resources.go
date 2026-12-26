package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dimetron/kbnook/internal/notebook"
)

// noteScheme is the URI scheme of notes served as resources:
// kbnook://<notebook>/<note-id>, the note ID keeping its slashes.
const noteScheme = "kbnook://"

func noteURI(nb notebook.NotebookID, id notebook.NoteID) string {
	return noteScheme + string(nb) + "/" + string(id)
}

// registerResources serves every note as a read-only resource, so a client
// can attach a note to the context without a tool call (ADR 10). Tool
// results point at these URIs with resource links.
func (h *handlers) registerResources(s *mcp.Server) {
	s.AddResourceTemplate(&mcp.ResourceTemplate{
		Name:        "note",
		Title:       "Note",
		URITemplate: noteScheme + "{notebook}/{+id}",
		MIMEType:    "text/markdown",
		Description: "A note's markdown body without the metadata, the first 32000 bytes of it as note_read returns them; a longer body ends with a marker saying how to read the rest with note_read. " +
			"The ID keeps its slashes, as in kbnook://agent-a/projects/kbnook; the IDs index and log are the notebook's table of contents and change history.",
	}, h.readNote)
}

func (h *handlers) readNote(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
	uri := req.Params.URI
	name, rawID, ok := strings.Cut(strings.TrimPrefix(uri, noteScheme), "/")
	if !ok || !strings.HasPrefix(uri, noteScheme) || rawID == "" {
		return nil, notFound(uri, "it is not a note URI; use kbnook://<notebook>/<note-id>, for example kbnook://agent-a/projects/kbnook")
	}
	// A read must not write: unlike a tool, it does not create the session's
	// own notebook, so a notebook that does not exist yet is not found.
	nb, err := notebook.ParseNotebookID(name)
	if err != nil {
		return nil, h.resourceError(ctx, uri, err)
	}
	id, err := notebook.ParseNoteID(rawID)
	if err != nil {
		return nil, h.resourceError(ctx, uri, err)
	}
	n, err := h.svc.Note(ctx, nb, id)
	if err != nil {
		return nil, h.resourceError(ctx, uri, err)
	}
	// Bounded like note_read: a long body is cut, and the marker says how to
	// get the rest, which a resource has no offset to ask for.
	_, end := cutBody(n.Body, 0, defaultReadBytes)
	body := n.Body[:end]
	if end < len(n.Body) {
		body += fmt.Sprintf("\n[truncated: %d of %d bytes shown; call note_read with this id and offset=%d for the rest]", end, len(n.Body), end)
	}
	return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: "text/markdown", Text: body}}}, nil
}

// resourceError reports a misnamed or missing notebook or note as a resource
// that does not exist, saying which part is wrong and what to try, as the
// tool errors do; anything else is a server failure.
func (h *handlers) resourceError(ctx context.Context, uri string, err error) error {
	if ve, invalid := errors.AsType[*notebook.ValidationError](err); invalid {
		return notFound(uri, fmt.Sprintf("invalid %s: %s", ve.Field, ve.Reason))
	}
	if errors.Is(err, notebook.ErrNotFound) {
		hint := "call note_list or note_search to find the right ID"
		if strings.HasPrefix(err.Error(), "notebook ") {
			hint = "call notebook_list to see the notebooks"
		}
		return notFound(uri, err.Error()+"; "+hint)
	}
	h.log.ErrorContext(ctx, "reading resource failed", "uri", uri, "err", err)
	return fmt.Errorf("reading %s failed inside the server; retry once", uri)
}

// notFound is mcp.ResourceNotFoundError with a message for the model: the
// same code and data, and a reason after "Resource not found".
func notFound(uri, why string) error {
	e := mcp.ResourceNotFoundError(uri).(*jsonrpc.Error)
	e.Message = "Resource not found: " + why
	return e
}

// noteLink is a resource link to a note, for a tool result.
func noteLink(nb notebook.NotebookID, n notebook.Note) *mcp.ResourceLink {
	return &mcp.ResourceLink{
		URI: noteURI(nb, n.ID), Name: string(n.ID), Title: n.Title, Description: n.Description, MIMEType: "text/markdown",
	}
}

// withLinks returns a tool result whose content is the output as JSON, as
// the SDK would write it, followed by resource links to the notes it
// names. The SDK still sets the structured content from the output.
func withLinks(out any, links ...*mcp.ResourceLink) (*mcp.CallToolResult, error) {
	data, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("encoding the result: %w", err)
	}
	content := make([]mcp.Content, 0, 1+len(links))
	content = append(content, &mcp.TextContent{Text: string(data)})
	for _, l := range links {
		content = append(content, l)
	}
	return &mcp.CallToolResult{Content: content}, nil
}
