package cli

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"html/template"
	"net/url"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	xhtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"

	"github.com/dimetron/kbnook/internal/notebook"
)

// A report is a static site of one notebook: an index page listing every
// note by directory, and one page per note with its markdown rendered and
// its links pointing at the other pages. It is written to a directory and
// opens with no server: file:// works.

// pageData is what the page templates are given.
type pageData struct {
	Title     string
	SiteTitle string
	Home      string // the index page, relative to this page; empty on it
	Crumb     string // the notebook ID, shown beside the title off the index
	Notebook  notebook.Notebook
	Generated string

	Body        template.HTML
	Frontmatter template.HTML
	Links       []linkItem
	Backlinks   []linkItem

	Sections []section // the index only
	Notes    int       // the index only
}

// section is one group of notes on the index page, by top-level directory.
type section struct {
	ID      string // the target of a link to the heading
	Heading string
	Items   []indexItem
}

// indexItem is one note on the index page.
type indexItem struct {
	Href        string
	Title       string
	Description template.HTML
	Badges      []string
}

// linkItem is one link or backlink shown under a note.
type linkItem struct {
	Href    string
	Title   string
	Missing bool
}

// reportNote is a note with its links resolved against the notebook.
type reportNote struct {
	notebook.Note
	Out []notebook.Link
	In  []notebook.Link
}

// reportSite is a rendered notebook, ready to write.
type reportSite struct {
	Notebook notebook.Notebook
	Notes    []reportNote
	has      map[notebook.NoteID]bool // the IDs of Notes
	Files    map[string][]byte        // path relative to the output directory
}

// indexPage is the index as the page a link is shown on. It is at the root of
// the report, where the notes with no directory are.
const indexPage notebook.NoteID = "index"

// writeReport renders the notebook as a static site and writes it to dir.
// Pages from an earlier report are replaced, and removed when their note is
// gone; other files in dir are left alone.
func writeReport(ctx context.Context, svc *notebook.Service, nb notebook.NotebookID, dir string) (reportSite, error) {
	meta, err := svc.Notebook(ctx, nb)
	if err != nil {
		return reportSite{}, err
	}
	root, unlock, err := openReport(ctx, dir)
	if err != nil {
		return reportSite{}, err
	}
	defer unlock()
	// Read under the lock: notes read before it could be older than those of
	// the report it waited for, and publish again what was deleted since.
	notes, err := svc.AllNotes(ctx, nb)
	if err != nil {
		return reportSite{}, err
	}
	site := newReportSite(meta, resolveGraph(notes))
	if err := site.render(ctx, time.Now()); err != nil {
		return reportSite{}, err
	}
	if err := site.write(ctx, root); err != nil {
		return reportSite{}, err
	}
	return site, nil
}

func newReportSite(meta notebook.Notebook, notes []reportNote) reportSite {
	s := reportSite{Notebook: meta, Notes: notes, has: make(map[notebook.NoteID]bool, len(notes)), Files: map[string][]byte{}}
	for _, n := range notes {
		s.has[n.ID] = true
	}
	return s
}

// resolveGraph attaches each note's outgoing and incoming links: the same
// edges Service.Graph reports, taken from one listing instead of one call
// per note.
func resolveGraph(notes []notebook.Note) []reportNote {
	at := make(map[notebook.NoteID]int, len(notes))
	out := make([]reportNote, len(notes))
	for i, n := range notes {
		at[n.ID] = i
		out[i] = reportNote{Note: n}
	}
	for i, n := range notes {
		for _, id := range n.Links() {
			target, exists := at[id]
			link := notebook.Link{ID: id, Missing: !exists}
			if exists {
				link.Title = notes[target].Title
				// A link to a missing note has no page to hang a backlink on.
				out[target].In = append(out[target].In, notebook.Link{ID: n.ID, Title: n.Title})
			}
			out[i].Out = append(out[i].Out, link)
		}
	}
	for i := range out {
		sortLinks(out[i].Out)
		sortLinks(out[i].In)
	}
	return out
}

func sortLinks(links []notebook.Link) {
	sort.Slice(links, func(i, j int) bool { return links[i].ID < links[j].ID })
}

// href is where a note's page lives, relative to the output directory.
func href(id notebook.NoteID) string { return string(id) + ".html" }

// rewriteLink turns a markdown link target written in note from into the page
// of the note it names, relative to the page the link is shown on; the
// notebook's index is the report's. It reports false for any other markdown
// file of the notebook, since the report has no page for it: a note that does
// not exist, or the log. Any other relative target is made relative to page
// too, and an external URL stays as it was.
func (s *reportSite) rewriteLink(from, page notebook.NoteID, target string) (string, bool) {
	id, ok := notebook.ResolveLink(from, target)
	if !ok {
		file, isMarkdown := markdownFile(from, target)
		if !isMarkdown {
			return rebase(from, page, target), true
		}
		if file != "index.md" {
			return "", false
		}
		id = indexPage
	} else if !s.has[id] {
		return "", false
	}
	return relativeTo(page, href(id)) + anchor(target), true
}

// markdownFile returns the path in the bundle of the markdown file that a link
// target written in note from names, and false for any other target.
func markdownFile(from notebook.NoteID, target string) (string, bool) {
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "" || webAddress(target) != target {
		return "", false
	}
	file, _, _ := strings.Cut(target, "#")
	file, _, _ = strings.Cut(file, "?")
	if !strings.HasSuffix(file, ".md") {
		return "", false
	}
	if rooted, ok := strings.CutPrefix(file, "/"); ok {
		return path.Clean(rooted), true
	}
	return path.Join(path.Dir(string(from)), file), true
}

// rebase turns a target that is relative to the page of note from into the
// same one relative to page. One that starts at the root of the notebook starts
// at that of the report.
func rebase(from, page notebook.NoteID, target string) string {
	u, err := url.Parse(target)
	rooted := strings.HasPrefix(target, "/")
	if from == page && !rooted || target == "" || err != nil || u.Scheme != "" || webAddress(target) != target {
		return target
	}
	file, rest := target, ""
	if i := strings.IndexAny(target, "?#"); i >= 0 {
		file, rest = target[:i], target[i:]
	}
	if file == "" { // a place on the page of from itself
		return relativeTo(page, href(from)) + rest
	}
	if rooted {
		return relativeTo(page, strings.TrimPrefix(path.Clean(file), "/")) + rest
	}
	return relativeTo(page, path.Join(path.Dir(string(from)), file)) + rest
}

// anchor returns the "#fragment" of a link target, so a link to a heading
// in another note still lands on that heading.
func anchor(target string) string {
	if i := strings.IndexByte(target, '#'); i >= 0 {
		return target[i:]
	}
	return ""
}

// render turns the site into files in memory.
func (s *reportSite) render(ctx context.Context, now time.Time) error {
	md := markdown()
	stamp := now.UTC().Format("2006-01-02 15:04 UTC")
	for _, n := range s.Notes {
		if err := ctx.Err(); err != nil {
			return err
		}
		body, err := s.renderMarkdown(md, n.ID, n.ID, n.Body, headingIDs{})
		if err != nil {
			return fmt.Errorf("rendering note %q: %w", n.ID, err)
		}
		out, err := execTemplate("note", pageData{
			Title:       n.Title,
			SiteTitle:   s.Notebook.Title,
			Home:        relativeTo(n.ID, href(indexPage)),
			Crumb:       string(s.Notebook.ID),
			Notebook:    s.Notebook,
			Generated:   stamp,
			Body:        body,
			Frontmatter: s.frontmatterBlock(md, n.Note),
			Links:       linkItems(n.ID, n.Out),
			Backlinks:   linkItems(n.ID, n.In),
		})
		if err != nil {
			return fmt.Errorf("rendering note %q: %w", n.ID, err)
		}
		s.Files[href(n.ID)] = out
	}
	out, err := execTemplate("index", pageData{
		Title:     s.Notebook.Title,
		SiteTitle: s.Notebook.Title,
		Notebook:  s.Notebook,
		Generated: stamp,
		Sections:  s.sections(md, now),
		Notes:     len(s.Notes),
	})
	if err != nil {
		return fmt.Errorf("rendering the index: %w", err)
	}
	s.Files[href(indexPage)] = out
	return nil
}

// sections groups the notes for the index page: the ones at the bundle root
// first, then one section per top-level directory, each sorted by title.
func (s *reportSite) sections(md goldmark.Markdown, now time.Time) []section {
	byDir := map[string][]indexItem{}
	var order []string
	for _, n := range s.Notes {
		dir, _, nested := strings.Cut(string(n.ID), "/")
		if !nested {
			dir = ""
		}
		if _, seen := byDir[dir]; !seen {
			order = append(order, dir)
		}
		byDir[dir] = append(byDir[dir], indexItem{
			Href:        href(n.ID),
			Title:       n.Title,
			Description: s.inlineHTML(md, n.Note, indexPage),
			Badges:      badges(n.Note, now),
		})
	}
	// The IDs are those of the headings in index.md, where the notes at the root
	// come first, under the title of the notebook.
	headings, ids := headingIDs{}, map[string]string{}
	if _, ok := byDir[""]; ok {
		ids[""] = headings.next(strings.Join(strings.Fields(s.Notebook.Title), " "))
	}
	for _, dir := range order {
		if dir != "" {
			ids[dir] = headings.next(dir)
		}
	}
	sort.SliceStable(order, func(i, j int) bool {
		if (order[i] == "") != (order[j] == "") {
			return order[i] == ""
		}
		return order[i] < order[j]
	})
	out := make([]section, 0, len(order))
	for _, dir := range order {
		items := byDir[dir]
		sort.SliceStable(items, func(i, j int) bool { return items[i].Title < items[j].Title })
		heading := dir
		if heading == "" {
			heading = "Notes"
		}
		out = append(out, section{ID: ids[dir], Heading: heading, Items: items})
	}
	return out
}

// badges is the short metadata shown beside a note's title: its type, its
// decision or lifecycle status, and whether it has gone stale.
func badges(n notebook.Note, now time.Time) []string {
	var b []string
	if n.Type != "" && n.Type != notebook.DefaultType {
		b = append(b, n.Type)
	}
	switch st := n.ADRStatus(); {
	case st != "":
		b = append(b, string(st))
	case n.Status != "":
		b = append(b, string(n.Status))
	}
	if n.Stale(now) {
		b = append(b, "stale")
	}
	return b
}

// frontmatterBlock shows the metadata a person reads first: description,
// tags, author and update time, and the expiry. It is escaped, not rendered.
func (s *reportSite) frontmatterBlock(md goldmark.Markdown, n notebook.Note) template.HTML {
	var b strings.Builder
	row := func(name, value string) {
		if value == "" {
			return
		}
		b.WriteString(`<div class="fm-row"><span class="fm-name">` + template.HTMLEscapeString(name) +
			`</span><span class="fm-value">` + template.HTMLEscapeString(value) + `</span></div>`)
	}
	row("Type", n.Type)
	row("Tags", strings.Join(n.Tags, ", "))
	updated := ""
	if !n.Updated.IsZero() {
		updated = n.Updated.UTC().Format("2006-01-02 15:04 UTC")
	}
	row("Updated", strings.TrimSpace(updated+" "+n.GeneratedBy))
	if !n.StaleAfter.IsZero() {
		row("Stale after", n.StaleAfter.UTC().Format("2006-01-02 15:04 UTC"))
	}
	row("ID", string(n.ID))
	description := s.inlineHTML(md, n, n.ID)
	if description == "" && b.Len() == 0 {
		return ""
	}
	if description != "" {
		b.WriteString(`<div class="fm-row"><span class="fm-name">Description</span><span class="fm-value">` +
			string(description) + `</span></div>`)
	}
	return template.HTML(`<div class="frontmatter">` + b.String() + `</div>`)
}

// linkItems turns links into the ones shown under a note, with each Href
// relative to the page of from: a note in a subdirectory reaches another
// through ../, not from the report's root.
func linkItems(from notebook.NoteID, links []notebook.Link) []linkItem {
	out := make([]linkItem, 0, len(links))
	for _, l := range links {
		if l.Missing {
			// No page to point at: show the ID as text, not a dead link.
			out = append(out, linkItem{Title: string(l.ID), Missing: true})
			continue
		}
		out = append(out, linkItem{Href: relativeTo(from, href(l.ID)), Title: l.Title})
	}
	return out
}

// relativeTo is the path from the page of note from to a report file named
// target. The page of "tools/hunk" is "tools/hunk.html", so the directory it
// links from is the note's own directory.
func relativeTo(from notebook.NoteID, target string) string {
	rel, err := filepath.Rel(path.Dir(href(from)), target)
	if err != nil {
		return target
	}
	return filepath.ToSlash(rel)
}

// renderMarkdown renders markdown written in note from and shown on page: a
// link that names another note points at its page or, when the notebook does
// not have that note, is only its text. Headings get an ID from ids, unless it
// is nil. The result is sanitized.
func (s *reportSite) renderMarkdown(md goldmark.Markdown, from, page notebook.NoteID, body string, ids headingIDs) (template.HTML, error) {
	src := []byte(body)
	doc := md.Parser().Parse(text.NewReader(src))
	var dead []*ast.Link // unwrapped after the walk, which follows the tree
	err := ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		if h, ok := node.(*ast.Heading); ok && ids != nil {
			h.SetAttributeString("id", []byte(ids.next(visibleText(h, src))))
			return ast.WalkContinue, nil
		}
		if img, ok := node.(*ast.Image); ok {
			img.Destination = []byte(rebase(from, page, string(img.Destination)))
			return ast.WalkContinue, nil
		}
		l, ok := node.(*ast.Link)
		if !ok {
			return ast.WalkContinue, nil
		}
		target, ok := s.rewriteLink(from, page, string(l.Destination))
		if !ok {
			dead = append(dead, l)
		}
		l.Destination = []byte(target)
		return ast.WalkContinue, nil
	})
	if err != nil {
		return "", err
	}
	for _, l := range dead {
		for l.FirstChild() != nil {
			l.Parent().InsertBefore(l.Parent(), l, l.FirstChild())
		}
		l.Parent().RemoveChild(l.Parent(), l)
	}
	var buf bytes.Buffer
	if err := md.Renderer().Render(&buf, src, doc); err != nil {
		return "", err
	}
	safe, err := sanitize(buf.String(), string(page))
	if err != nil {
		return "", err
	}
	return template.HTML(safe), nil
}

// visibleText returns the text of node as a reader sees it, without the
// markup and the destinations of links.
func visibleText(node ast.Node, src []byte) string {
	var b strings.Builder
	for c := node.FirstChild(); c != nil; c = c.NextSibling() {
		switch c := c.(type) {
		case *ast.Text:
			text := string(c.Segment.Value(src))
			if node.Kind() != ast.KindCodeSpan {
				text = html.UnescapeString(text)
			}
			b.WriteString(text)
			if c.SoftLineBreak() || c.HardLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.Write(c.Value)
		case *ast.AutoLink:
			b.Write(c.Label(src))
		case *ast.Image, *ast.RawHTML:
		default:
			b.WriteString(visibleText(c, src))
		}
	}
	return b.String()
}

// headingIDs gives the headings of one page the IDs GitHub would, which are
// what people write links for: lowercase, with a hyphen for each space and
// without punctuation, and numbered when they repeat. It holds the IDs in use,
// each with the last number tried after it.
type headingIDs map[string]int

func (h headingIDs) next(heading string) string {
	base := strings.Map(func(r rune) rune {
		switch {
		case r == ' ':
			return '-'
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsNumber(r):
			return unicode.ToLower(r)
		}
		return -1
	}, strings.TrimSpace(heading))
	if base == "" {
		base = "heading"
	}
	id := base
	for {
		if _, used := h[id]; !used {
			h[id] = 0
			return id
		}
		h[base]++
		id = fmt.Sprintf("%s-%d", base, h[base])
	}
}

// inlineHTML renders a note's one-line description to sit inside a line of
// page: the note's own page or the index. A description that will not render
// is shown as its escaped text.
func (s *reportSite) inlineHTML(md goldmark.Markdown, n notebook.Note, page notebook.NoteID) template.HTML {
	if n.Description == "" {
		return ""
	}
	out, err := s.renderMarkdown(md, n.ID, page, n.Description, nil)
	if err != nil {
		return template.HTML(template.HTMLEscapeString(n.Description))
	}
	// The description renders as a paragraph; the page shows it inline.
	trimmed, _ := strings.CutPrefix(strings.TrimSpace(string(out)), "<p>")
	trimmed, _ = strings.CutSuffix(trimmed, "</p>")
	return template.HTML(trimmed)
}

// execTemplate runs one of the report's named templates into a buffer, so a
// template failure writes no half-page to disk.
func execTemplate(name string, p pageData) ([]byte, error) {
	var buf bytes.Buffer
	if err := reportTemplates.ExecuteTemplate(&buf, name, p); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// markdown returns the renderer a report uses: GitHub-flavoured, with
// anchors on headings so a link into a note can land on one. Raw HTML is
// passed through and then cleaned, because notes carry some (<br> in tables).
func markdown() goldmark.Markdown {
	return goldmark.New(
		goldmark.WithExtensions(extension.GFM, extension.Footnote),
		goldmark.WithRendererOptions(xhtml.WithUnsafe()),
	)
}
