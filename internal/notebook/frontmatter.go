package notebook

import (
	"regexp"
	"strconv"
	"strings"
)

// A field is one top-level frontmatter entry: its key and its complete
// source text (the "key: value" line plus any continuation lines). Keeping
// the text lets a note round-trip keys this package does not understand,
// as OKF asks of consumers. Comments and continuation lines belong to the
// key above them.
type field struct {
	key string
	raw string
}

var keyLine = regexp.MustCompile(`^([A-Za-z0-9_][A-Za-z0-9_.-]*):(?:[ \t]|$)`)

// splitFrontmatter separates a document into its frontmatter fields and its
// body. ok is false when the document has no terminated frontmatter block,
// in which case body is the whole document.
func splitFrontmatter(doc string) (fields []field, body string, ok bool) {
	rest, found := strings.CutPrefix(doc, "---\n")
	if !found {
		return nil, doc, false
	}
	for {
		line, after, more := strings.Cut(rest, "\n")
		if strings.TrimRight(line, " \t") == "---" {
			return trimFields(fields), strings.TrimPrefix(after, "\n"), true
		}
		if !more {
			return nil, doc, false
		}
		rest = after
		if m := keyLine.FindStringSubmatch(line); m != nil {
			fields = append(fields, field{key: m[1], raw: line})
			continue
		}
		if len(fields) == 0 {
			continue // nothing before the first key can belong to a key
		}
		fields[len(fields)-1].raw += "\n" + line
	}
}

// trimFields drops the blank lines that trail each field. Blank lines
// inside a block scalar are kept.
func trimFields(fields []field) []field {
	for i := range fields {
		fields[i].raw = strings.TrimRight(fields[i].raw, " \t\n")
	}
	return fields
}

// value returns the text after "key:" on the field's first line and the
// field's continuation lines.
func (f field) value() (first string, more []string) {
	lines := strings.Split(f.raw, "\n")
	_, first, _ = strings.Cut(lines[0], ":")
	return strings.TrimSpace(first), lines[1:]
}

// scalar reads the field as a single string, accepting plain, quoted and
// block ("|", ">") scalars.
func (f field) scalar() string {
	first, more := f.value()
	if strings.HasPrefix(first, "|") || strings.HasPrefix(first, ">") {
		sep := " "
		if first[0] == '|' {
			sep = "\n"
		}
		var parts []string
		for _, l := range more {
			if l = strings.TrimSpace(l); l != "" {
				parts = append(parts, l)
			}
		}
		return strings.Join(parts, sep)
	}
	return unquote(first)
}

// list reads the field as a list of strings, accepting the flow form
// ("[a, b]"), the block form ("- a" lines) and a lone scalar.
func (f field) list() []string {
	first, more := f.value()
	var items []string
	switch {
	case strings.HasPrefix(first, "["):
		inner := strings.TrimSuffix(strings.TrimPrefix(stripComment(first), "["), "]")
		for _, item := range splitFlow(inner) {
			if v := unquote(item); v != "" {
				items = append(items, v)
			}
		}
	case first != "" && !strings.HasPrefix(first, "#"):
		items = append(items, unquote(first))
	default:
		for _, l := range more {
			if item, ok := strings.CutPrefix(strings.TrimSpace(l), "-"); ok {
				if v := unquote(item); v != "" {
					items = append(items, v)
				}
			}
		}
	}
	return items
}

// mapping reads the field as a one-level map of strings, accepting the flow
// form ("{ by: x, at: y }") and the block form (indented "key: value" lines).
func (f field) mapping() map[string]string {
	first, more := f.value()
	m := make(map[string]string)
	var entries []string
	if strings.HasPrefix(first, "{") {
		inner := strings.TrimSuffix(strings.TrimPrefix(stripComment(first), "{"), "}")
		entries = splitFlow(inner)
	} else {
		entries = more
	}
	for _, e := range entries {
		if k, v, ok := strings.Cut(e, ":"); ok {
			m[strings.TrimSpace(k)] = unquote(v)
		}
	}
	return m
}

// splitFlow splits the inside of a YAML flow collection at top-level commas.
func splitFlow(s string) []string {
	var (
		parts []string
		start int
		quote byte
	)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == '\\' && quote == '"' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == ',':
			parts = append(parts, s[start:i])
			start = i + 1
		}
	}
	return append(parts, s[start:])
}

// stripComment removes a trailing YAML comment (" #...") from a value,
// leaving '#' inside quotes alone.
func stripComment(s string) string {
	var quote byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == '\\' && quote == '"' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			// A quote opens a quoted scalar only at the start of a token;
			// elsewhere it is an ordinary character, as in "it's".
			if i == 0 || strings.ContainsRune(" [{,:", rune(s[i-1])) {
				quote = c
			}
		case c == '#' && i > 0 && s[i-1] == ' ':
			return strings.TrimSpace(s[:i])
		}
	}
	return s
}

// unquote decodes one YAML scalar: double-quoted, single-quoted or plain.
func unquote(s string) string {
	s = strings.TrimSpace(s)
	switch {
	case strings.HasPrefix(s, `"`):
		if q, err := strconv.QuotedPrefix(s); err == nil {
			if v, err := strconv.Unquote(q); err == nil {
				return v
			}
		}
		return strings.Trim(s, `"`)
	case strings.HasPrefix(s, "'"):
		body := s[1:]
		var b strings.Builder
		for i := 0; i < len(body); i++ {
			if body[i] == '\'' {
				if i+1 < len(body) && body[i+1] == '\'' {
					b.WriteByte('\'')
					i++
					continue
				}
				break
			}
			b.WriteByte(body[i])
		}
		return b.String()
	case strings.HasPrefix(s, "#"):
		return ""
	default:
		return stripComment(s)
	}
}

var (
	plainScalar = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9 _./()+-]*$`)
	yamlWord    = regexp.MustCompile(`(?i)^(true|false|yes|no|on|off|null|y|n)$`)
)

// quote encodes s as a YAML scalar, plain when that is unambiguous and
// double-quoted otherwise.
func quote(s string) string {
	if plainScalar.MatchString(s) && !yamlWord.MatchString(s) && !strings.HasSuffix(s, " ") {
		return s
	}
	return strconv.Quote(s)
}

func quoteList(items []string) string {
	quoted := make([]string, len(items))
	for i, item := range items {
		quoted[i] = quote(item)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}
