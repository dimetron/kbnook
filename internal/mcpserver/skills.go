package mcpserver

import (
	"context"
	"embed"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// skillFiles are the skills served to clients. They are the files that
// .agents/skills links to, so there is one text of each.
//
//go:embed skills/*/SKILL.md
var skillFiles embed.FS

// skills are the served skills, each at skill://<name>/SKILL.md.
var skills = [...]struct{ name, title, description string }{
	{"kbnook", "Using kbnook", "How to use notebooks as memory and as a knowledge base: when to search, list, read and write."},
	{"ontology-pipeline", "Building a notebook", "How to build or repair a notebook for a whole domain, starting from the questions it must answer."},
	{"book-to-course", "Making a course from a book", "How to turn a book into lessons, key terms and quizzes cited to the page, and how to teach from them."},
}

func skillURI(name string) string { return "skill://" + name + "/SKILL.md" }

// registerSkills serves the skills as plain resources, which every client
// with resources can read (ADR 15).
func registerSkills(s *mcp.Server) {
	for _, sk := range skills {
		text, err := skillFiles.ReadFile("skills/" + sk.name + "/SKILL.md")
		if err != nil {
			panic(fmt.Sprintf("skill %s is not in the binary: %v", sk.name, err)) // a build mistake
		}
		uri := skillURI(sk.name)
		s.AddResource(&mcp.Resource{
			URI: uri, Name: sk.name, Title: sk.title, Description: sk.description, MIMEType: "text/markdown", Size: int64(len(text)),
		}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: "text/markdown", Text: string(text)}}}, nil
		})
	}
}
