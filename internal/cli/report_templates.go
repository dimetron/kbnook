package cli

import "html/template"

// The report's pages share one stylesheet, inlined so that a report is a
// directory of HTML files that works on its own, from file:// or a static
// host, with no assets to copy.

const reportCSS = `
:root {
  --bg: #ffffff; --fg: #1c1c1c; --muted: #666; --line: #e2e2e2;
  --accent: #1a5fb4; --chip-bg: #eef2f7; --code-bg: #f6f6f6;
}
@media (prefers-color-scheme: dark) {
  :root {
    --bg: #16181d; --fg: #e6e6e6; --muted: #9aa0a6; --line: #2c3038;
    --accent: #7ab0ff; --chip-bg: #21252d; --code-bg: #1d2027;
  }
}
* { box-sizing: border-box; }
body {
  margin: 0; background: var(--bg); color: var(--fg);
  font: 16px/1.6 -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif;
}
a { color: var(--accent); text-decoration: none; }
a:hover { text-decoration: underline; }
header.site {
  border-bottom: 1px solid var(--line); padding: 0.9rem 1.5rem;
  display: flex; align-items: baseline; gap: 0.75rem; flex-wrap: wrap;
}
header.site .site-title { font-weight: 600; color: var(--fg); }
header.site .sep { color: var(--muted); }
header.site .nb { color: var(--muted); }
main { max-width: 54rem; margin: 0 auto; padding: 2rem 1.5rem 4rem; }
h1, h2, h3, h4, h5, h6 { line-height: 1.25; margin: 2rem 0 0.75rem; }
h1 { font-size: 1.9rem; margin-top: 0; }
h2 { font-size: 1.4rem; border-bottom: 1px solid var(--line); padding-bottom: 0.25rem; }
h3 { font-size: 1.15rem; }
p, li { overflow-wrap: anywhere; }
code {
  background: var(--code-bg); padding: 0.1em 0.3em; border-radius: 3px;
  font: 0.9em/1.4 ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
}
pre { background: var(--code-bg); padding: 0.9rem 1rem; border-radius: 6px; overflow-x: auto; }
pre code { background: none; padding: 0; }
blockquote {
  margin: 1rem 0; padding: 0.1rem 1rem; border-left: 3px solid var(--line); color: var(--muted);
}
table { border-collapse: collapse; width: 100%; margin: 1rem 0; font-size: 0.95rem; }
th, td { border: 1px solid var(--line); padding: 0.4rem 0.6rem; text-align: left; vertical-align: top; }
th { background: var(--chip-bg); }
img { max-width: 100%; }
hr { border: none; border-top: 1px solid var(--line); margin: 2rem 0; }
.frontmatter {
  border: 1px solid var(--line); border-radius: 6px; padding: 0.75rem 1rem;
  margin-bottom: 1.75rem; font-size: 0.9rem; color: var(--muted);
}
.fm-row { display: flex; gap: 0.75rem; padding: 0.12rem 0; }
.fm-name { flex: 0 0 7rem; text-transform: uppercase; font-size: 0.75rem; letter-spacing: 0.03em; padding-top: 0.15rem; }
.fm-value { color: var(--fg); overflow-wrap: anywhere; }
nav.trail { font-size: 0.875rem; margin-bottom: 1.5rem; }
section.index h2 { font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; font-size: 1.05rem; }
ul.index { list-style: none; padding: 0; margin: 0; }
ul.index li { padding: 0.6rem 0; border-bottom: 1px solid var(--line); }
ul.index .row { display: flex; gap: 0.6rem; align-items: baseline; flex-wrap: wrap; }
ul.index .desc { color: var(--muted); font-size: 0.9rem; margin-top: 0.15rem; }
.chip {
  background: var(--chip-bg); color: var(--muted); border-radius: 999px;
  padding: 0.05rem 0.55rem; font-size: 0.75rem; white-space: nowrap;
}
.chip.stale { color: #c0392b; }
aside.links { margin-top: 3rem; padding-top: 1.25rem; border-top: 1px solid var(--line); font-size: 0.9rem; }
aside.links h2 { font-size: 0.85rem; text-transform: uppercase; letter-spacing: 0.04em; border: none; margin: 1.25rem 0 0.5rem; color: var(--muted); }
aside.links ul { margin: 0; padding-left: 1.1rem; }
.missing { color: var(--muted); font-style: italic; }
footer.site { border-top: 1px solid var(--line); color: var(--muted); font-size: 0.8rem; padding: 1rem 1.5rem; text-align: center; }
`

// reportTemplates holds the pieces a report renders: the shared page
// skeleton, a note's page, and the index's page.
var reportTemplates = template.Must(template.New("report").Parse(
	`{{define "head"}}<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}} · {{.SiteTitle}}</title>
<style>` + reportCSS + `</style>
</head>
<body>
<header class="site">
  {{if .Home}}<a class="site-title" href="{{.Home}}">{{.SiteTitle}}</a>{{else}}<span class="site-title">{{.SiteTitle}}</span>{{end}}
  {{if .Crumb}}<span class="sep">/</span><span class="nb">{{.Crumb}}</span>{{end}}
</header>
<main>
{{end}}
{{define "foot"}}</main>
<footer class="site">generated {{.Generated}} by kbnook</footer>
</body>
</html>
{{end}}
{{define "note"}}{{template "head" .}}
<nav class="trail"><a href="{{.Home}}">← all notes</a></nav>
<h1>{{.Title}}</h1>
{{.Frontmatter}}
<article>{{.Body}}</article>
<aside class="links">
  {{if .Links}}<h2>Links</h2><ul>{{range .Links}}
    <li>{{if .Missing}}<span class="missing">{{.Title}}</span>{{else}}<a href="{{.Href}}">{{.Title}}</a>{{end}}</li>
  {{end}}</ul>{{end}}
  {{if .Backlinks}}<h2>Backlinks</h2><ul>{{range .Backlinks}}
    <li><a href="{{.Href}}">{{.Title}}</a></li>
  {{end}}</ul>{{end}}
</aside>
{{template "foot" .}}{{end}}
{{define "index"}}{{template "head" .}}
<h1>{{.Notebook.Title}}</h1>
{{if .Notebook.Description}}<p>{{.Notebook.Description}}</p>{{end}}
<p class="nb">{{.Notes}} notes · generated {{.Generated}}</p>
{{range .Sections}}
<section class="index">
  <h2 id="{{.ID}}">{{.Heading}}</h2>
  <ul class="index">{{range .Items}}
    <li>
      <div class="row">
        <a href="{{.Href}}">{{.Title}}</a>
        {{range .Badges}}<span class="chip{{if eq . "stale"}} stale{{end}}">{{.}}</span>{{end}}
      </div>
      {{if .Description}}<div class="desc">{{.Description}}</div>{{end}}
    </li>
  {{end}}</ul>
</section>
{{end}}
{{template "foot" .}}{{end}}`))
