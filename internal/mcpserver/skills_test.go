package mcpserver_test

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestSkillsAreServed reads each skill the server lists and compares it with
// the file agents on this repository use (ADR 15).
func TestSkillsAreServed(t *testing.T) {
	cs := connect(t, newService(t), "agent-a")
	res, err := cs.ListResources(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Resources) != 3 {
		t.Fatalf("%d resources listed, want the 3 skills", len(res.Resources))
	}
	for _, r := range res.Resources {
		want, err := os.ReadFile("../../.agents/skills/" + r.Name + "/SKILL.md")
		if err != nil {
			t.Fatal(err)
		}
		got, err := cs.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: r.URI})
		if err != nil {
			t.Fatal(err)
		}
		if got.Contents[0].Text != string(want) || r.Size != int64(len(want)) {
			t.Errorf("%s differs from the file in .agents/skills", r.URI)
		}
		if !strings.Contains(cs.InitializeResult().Instructions, r.URI) {
			t.Errorf("the instructions do not name %s", r.URI)
		}
	}
}

// TestSkillNamesTheArgumentsOfNoteEdit: each name that the skill puts in
// backquotes in a sentence about note_edit alone is an argument it has.
func TestSkillNamesTheArgumentsOfNoteEdit(t *testing.T) {
	cs := connect(t, newService(t), "agent-a")
	tools, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var properties map[string]any
	for _, tool := range tools.Tools {
		if tool.Name == "note_edit" {
			properties = tool.InputSchema.(map[string]any)["properties"].(map[string]any)
		}
	}
	skill, err := os.ReadFile("skills/kbnook/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	_, step, _ := strings.Cut(string(skill), "**Changing a note:**")
	step, _, _ = strings.Cut(step, "\n")
	checked := 0
	for sentence := range strings.SplitSeq(step, ". ") {
		if strings.Contains(sentence, "`note_write`") {
			continue
		}
		for _, m := range regexp.MustCompile("`([a-z_]+)`").FindAllStringSubmatch(sentence, -1) {
			if m[1] == "note_edit" {
				continue
			}
			checked++
			if _, ok := properties[m[1]]; !ok {
				t.Errorf("the skill gives note_edit the argument %q, which it does not have", m[1])
			}
		}
	}
	if checked == 0 {
		t.Error("the skill names no argument of note_edit")
	}
}

// TestSkillsNameToolsThatExist: a skill that sends an agent to a tool which
// was renamed or never built costs it a failed call.
func TestSkillsNameToolsThatExist(t *testing.T) {
	cs := connect(t, newService(t), "agent-a")
	tools, err := cs.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	exists := map[string]bool{}
	for _, tool := range tools.Tools {
		exists[tool.Name] = true
	}
	res, err := cs.ListResources(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res.Resources {
		got, err := cs.ReadResource(t.Context(), &mcp.ReadResourceParams{URI: r.URI})
		if err != nil {
			t.Fatal(err)
		}
		names := regexp.MustCompile("`((?:notebook|note|adr)_[a-z]+)`").FindAllStringSubmatch(got.Contents[0].Text, -1)
		if len(names) == 0 {
			t.Errorf("%s names no tool", r.URI)
		}
		for _, m := range names {
			if !exists[m[1]] {
				t.Errorf("%s names the tool %q, which the server does not have", r.URI, m[1])
			}
		}
	}
}
