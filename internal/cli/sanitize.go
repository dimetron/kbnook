package cli

import (
	stdhtml "html"
	"strings"

	nethtml "golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// A note is markdown written by an agent, and a report is opened in a
// browser on a person's machine, so what reaches the page is cleaned: the
// tags a document needs, the attributes that carry no script, and links to
// http, https, mailto and to other pages of the report. Everything else is
// dropped or unwrapped rather than shown as text, so a note that a browser
// would have mangled still reads as prose.

// allowedTags are the elements a report keeps. Anything else is unwrapped:
// its text stays, its tag does not.
var allowedTags = map[atom.Atom]bool{
	atom.A: true, atom.Abbr: true, atom.B: true, atom.Blockquote: true, atom.Br: true,
	atom.Caption: true, atom.Cite: true, atom.Code: true, atom.Col: true, atom.Colgroup: true,
	atom.Dd: true, atom.Del: true, atom.Details: true, atom.Dfn: true, atom.Div: true,
	atom.Dl: true, atom.Dt: true, atom.Em: true, atom.Figcaption: true, atom.Figure: true,
	atom.H1: true, atom.H2: true, atom.H3: true, atom.H4: true, atom.H5: true, atom.H6: true,
	atom.Hr: true, atom.I: true, atom.Img: true, atom.Ins: true, atom.Kbd: true,
	atom.Li: true, atom.Mark: true, atom.Ol: true, atom.P: true, atom.Pre: true,
	atom.Q: true, atom.S: true, atom.Samp: true, atom.Small: true, atom.Span: true,
	atom.Strong: true, atom.Sub: true, atom.Summary: true, atom.Sup: true, atom.Table: true,
	atom.Tbody: true, atom.Td: true, atom.Tfoot: true, atom.Th: true, atom.Thead: true,
	atom.Time: true, atom.Tr: true, atom.U: true, atom.Ul: true, atom.Var: true,
	atom.Wbr: true,
}

// voidTags carry no content, so they are written without a closing tag.
var voidTags = map[atom.Atom]bool{
	atom.Area: true, atom.Base: true, atom.Br: true, atom.Col: true, atom.Embed: true,
	atom.Hr: true, atom.Img: true, atom.Input: true, atom.Link: true, atom.Meta: true,
	atom.Param: true, atom.Source: true, atom.Track: true, atom.Wbr: true,
}

// allowedAttrs are the attributes a report keeps, by element. The id a
// heading carries is kept through globalAttrs, so a link to that heading
// still lands on it.
var allowedAttrs = map[atom.Atom]map[string]bool{
	atom.A:          {"href": true, "title": true},
	atom.Img:        {"src": true, "alt": true, "title": true, "width": true, "height": true},
	atom.Td:         {"colspan": true, "rowspan": true, "align": true},
	atom.Th:         {"colspan": true, "rowspan": true, "align": true},
	atom.Col:        {"span": true},
	atom.Colgroup:   {"span": true},
	atom.Ol:         {"start": true},
	atom.Li:         {"value": true},
	atom.Details:    {"open": true},
	atom.Time:       {"datetime": true},
	atom.Q:          {"cite": true},
	atom.Blockquote: {"cite": true},
}

// globalAttrs are kept on every element that allows them. class is not
// among them: a note's own classes mean nothing in a report.
var globalAttrs = map[string]bool{"id": true, "title": true}

// safeSchemes are the link schemes a report allows. A link with no scheme
// is a path inside the report.
var safeSchemes = map[string]bool{"http": true, "https": true, "mailto": true}

// sanitize cleans a fragment of rendered HTML that is shown on page, a path in
// the report by which relative links are judged. It returns an error only when
// the fragment will not parse, which a browser would not show either.
func sanitize(fragment, page string) (string, error) {
	nodes, err := nethtml.ParseFragment(strings.NewReader(fragment), &nethtml.Node{Type: nethtml.ElementNode, Data: "div", DataAtom: atom.Div})
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, n := range nodes {
		writeSafe(&b, n, page)
	}
	return b.String(), nil
}

// writeSafe writes one node and its children, dropping what a report must
// not carry.
func writeSafe(b *strings.Builder, n *nethtml.Node, page string) {
	switch n.Type {
	case nethtml.TextNode:
		b.WriteString(stdhtml.EscapeString(n.Data))
		return
	case nethtml.ElementNode:
	default:
		return // comments, doctypes and errors are not shown
	}
	tag := n.DataAtom
	if tag == atom.Input {
		b.WriteString(taskMark(n)) // a report has no form controls
		return
	}
	if !allowedTags[tag] {
		// Unwrap: keep the prose, drop the tag.
		writeChildren(b, n, page)
		return
	}
	attrs := safeAttrs(tag, n.Attr, page)
	if !attrs.ok {
		writeChildren(b, n, page)
		return
	}
	b.WriteString("<" + n.Data)
	for _, a := range attrs.list {
		b.WriteString(" " + a.key + `="` + stdhtml.EscapeString(a.value) + `"`)
	}
	b.WriteByte('>')
	if voidTags[tag] {
		return
	}
	writeChildren(b, n, page)
	b.WriteString("</" + n.Data + ">")
}

// taskMark is the text for the checkbox of a task list, and nothing for any
// other input.
func taskMark(n *nethtml.Node) string {
	var box, checked bool
	for _, a := range n.Attr {
		box = box || a.Key == "type" && strings.EqualFold(a.Val, "checkbox")
		checked = checked || a.Key == "checked"
	}
	switch {
	case !box:
		return ""
	case checked:
		return "☑"
	default:
		return "☐"
	}
}

func writeChildren(b *strings.Builder, n *nethtml.Node, page string) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		writeSafe(b, c, page)
	}
}

type attr struct{ key, value string }

type attrList struct {
	list []attr
	// ok is false when the element must be dropped for lack of a safe URL,
	// as an <img> with a javascript: source would be.
	ok bool
}

// safeAttrs keeps the attributes allowed on tag, and drops the element's
// content when an image points anywhere unsafe.
func safeAttrs(tag atom.Atom, in []nethtml.Attribute, page string) attrList {
	out := attrList{ok: true}
	allowed := allowedAttrs[tag]
	for _, a := range in {
		key := strings.ToLower(a.Key)
		ns := strings.ToLower(a.Namespace)
		if ns != "" && ns != "xlink" {
			continue
		}
		if !allowed[key] && !globalAttrs[key] {
			continue
		}
		if key == "href" || key == "src" || key == "cite" {
			a.Val = webAddress(a.Val)
			if !safeURL(a.Val, page) {
				if tag == atom.Img {
					return attrList{ok: false}
				}
				continue // drop the link target; the text stays
			}
		}
		out.list = append(out.list, attr{key, a.Val})
	}
	return out
}

// webAddress returns the https form of a network path such as //host/a.png,
// and any other destination as it is. On a page opened from file:// a network
// path is not a web address but a file on another machine, which a browser may
// contact just to show an image. It is read as browsers do: a backslash is a
// slash, and tabs and line ends are skipped.
func webAddress(v string) string {
	s := asBrowserReads(v)
	if !strings.HasPrefix(s, "//") {
		return v
	}
	return "https://" + strings.TrimLeft(s, "/")
}

// asBrowserReads returns a destination as a browser takes it.
func asBrowserReads(v string) string {
	v = strings.NewReplacer("\\", "/", "\t", "", "\n", "", "\r", "").Replace(v)
	return strings.TrimFunc(v, func(r rune) bool { return r <= ' ' })
}

// safeURL reports whether a link destination on page is one a report may point
// at: http, https, mailto, or a path inside the report.
func safeURL(v, page string) bool {
	v = strings.TrimSpace(v)
	scheme, _, hasScheme := strings.Cut(v, ":")
	// A colon after the first segment of a relative path is not of a scheme.
	if hasScheme && !strings.ContainsAny(scheme, "/?#") {
		return safeSchemes[strings.ToLower(scheme)]
	}
	return insideReport(v, page)
}

// insideReport reports whether a destination without a scheme stays in the
// report. On a page opened from file://, one that does not is some file of the
// reader's.
func insideReport(v, page string) bool {
	file := asBrowserReads(v)
	if i := strings.IndexAny(file, "?#"); i >= 0 {
		file = file[:i]
	}
	if strings.HasPrefix(file, "/") || strings.Contains(file, "|") { // C|/ is a drive
		return false
	}
	// Segment by segment, as a browser goes: %2e is a dot to it. An encoded
	// slash is not a separator to it but may be one to what opens the file.
	depth := strings.Count(page, "/")
	for segment := range strings.SplitSeq(strings.ToLower(file), "/") {
		if strings.Contains(segment, "%2f") || strings.Contains(segment, "%5c") {
			return false
		}
		switch strings.ReplaceAll(segment, "%2e", ".") {
		case ".":
		case "..":
			if depth--; depth < 0 {
				return false
			}
		default:
			depth++
		}
	}
	return true
}
