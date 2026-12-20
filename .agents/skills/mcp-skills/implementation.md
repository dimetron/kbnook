# Serving skills with the Go SDK

The Go SDK (v1.9.1) has no built-in Skills extension. It provides the three pieces needed: `ServerCapabilities.AddExtension`, `Server.AddResource`, and `mcp.AddReceivingCustomMethod`. The shapes below were compiled and run against v1.9.1; recheck signatures with `go doc` if the pinned version has moved, and prefer an official SDK helper once one ships.

Place this in `internal/mcpserver` (or its own `internal/skills` package), with served skills embedded from a sibling `skills/` directory. Frontmatter needs a YAML parser: `go.yaml.in/yaml/v3`.

## Wire types

```go
const extensionID = "io.modelcontextprotocol/skills"

type skillResource struct {
	URI    string `json:"uri"`
	Digest string `json:"digest"`
	Size   int    `json:"size"`
}

type skill struct {
	URI         string          `json:"uri"`
	Frontmatter map[string]any  `json:"frontmatter"`
	Resources   []skillResource `json:"resources"`
}

// cacheable carries the fields protocol 2026-07-28 requires on these results.
// The SDK fills them for built-in methods only, so custom results set them.
type cacheable struct {
	ResultType string `json:"resultType"`
	TTLMs      int    `json:"ttlMs"`
	CacheScope string `json:"cacheScope"`
}

type listSkillsParams struct {
	mcp.ParamsBase
	Cursor string `json:"cursor,omitempty"`
}

type listSkillsResult struct {
	mcp.ResultBase
	cacheable
	Skills     []skill `json:"skills"`
	NextCursor string  `json:"nextCursor,omitempty"`
}

type getSkillParams struct {
	mcp.ParamsBase
	URI string `json:"uri"`
}

type getSkillResult struct {
	mcp.ResultBase
	cacheable
	Skill skill `json:"skill"`
}
```

## Capability and instructions

Setting `Capabilities` replaces the SDK default; `resources` is still inferred when the first resource is added.

```go
caps := &mcp.ServerCapabilities{}
caps.AddExtension(extensionID, map[string]any{}) // {"directoryRead": true} once implemented
s := mcp.NewServer(impl, &mcp.ServerOptions{
	Capabilities: caps,
	Instructions: "To research a notebook, load skill://kb-research/SKILL.md.",
})
```

## Registration

Build every entry once at startup from the embedded files, so the manifest and the bytes served come from the same read.

```go
//go:embed all:skills
var embedded embed.FS

// Register serves every skill directory under root as skill:// resources and
// implements skills/list and skills/get.
func Register(s *mcp.Server, fsys fs.FS, root string) error {
	sub, err := fs.Sub(fsys, root)
	if err != nil {
		return err
	}
	var skills []skill
	err = fs.WalkDir(sub, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != "SKILL.md" {
			return err
		}
		sk, err := load(s, sub, path.Dir(p))
		if err != nil {
			return fmt.Errorf("skill %s: %w", path.Dir(p), err)
		}
		skills = append(skills, sk)
		return nil
	})
	if err != nil {
		return err
	}

	fresh := cacheable{ResultType: "complete", TTLMs: 300_000, CacheScope: "public"}
	if err := mcp.AddReceivingCustomMethod(s, "skills/list",
		func(context.Context, *mcp.ServerSession, *listSkillsParams) (*listSkillsResult, error) {
			return &listSkillsResult{cacheable: fresh, Skills: skills}, nil
		}); err != nil {
		return err
	}
	return mcp.AddReceivingCustomMethod(s, "skills/get",
		func(_ context.Context, _ *mcp.ServerSession, p *getSkillParams) (*getSkillResult, error) {
			for _, sk := range skills {
				if sk.URI == p.URI {
					return &getSkillResult{cacheable: fresh, Skill: sk}, nil
				}
			}
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "No skill is served at " + p.URI}
		})
}

func load(s *mcp.Server, sub fs.FS, dir string) (skill, error) {
	sk := skill{URI: "skill://" + dir + "/SKILL.md"}
	err := fs.WalkDir(sub, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(sub, p)
		if err != nil {
			return err
		}
		uri := "skill://" + p
		sum := sha256.Sum256(data)
		sk.Resources = append(sk.Resources, skillResource{
			URI: uri, Digest: "sha256:" + hex.EncodeToString(sum[:]), Size: len(data),
		})

		res := &mcp.Resource{URI: uri, Name: path.Base(p), MIMEType: mimeType(p)}
		if uri == sk.URI {
			fm, err := frontmatter(data)
			if err != nil {
				return err
			}
			name, _ := fm["name"].(string)
			desc, _ := fm["description"].(string)
			if name != path.Base(dir) || desc == "" {
				return fmt.Errorf("frontmatter name %q must equal directory %q and description must be set", name, path.Base(dir))
			}
			sk.Frontmatter = fm
			res.Name, res.Description = name, desc
		}
		s.AddResource(res, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{
				{URI: uri, MIMEType: res.MIMEType, Text: string(data)},
			}}, nil
		})
		return nil
	})
	return sk, err
}

func frontmatter(data []byte) (map[string]any, error) {
	rest, ok := bytes.CutPrefix(data, []byte("---\n"))
	if !ok {
		return nil, errors.New("SKILL.md must begin with YAML frontmatter")
	}
	block, _, ok := bytes.Cut(rest, []byte("\n---"))
	if !ok {
		return nil, errors.New("unterminated frontmatter")
	}
	var fm map[string]any
	if err := yaml.Unmarshal(block, &fm); err != nil {
		return nil, fmt.Errorf("frontmatter: %w", err)
	}
	return fm, nil
}
```

`mimeType` returns `text/markdown` for `.md`, otherwise `mime.TypeByExtension` with an `application/octet-stream` fallback. Binary supporting files go in `ResourceContents.Blob` instead of `Text`; the digest still covers the raw bytes.

A failure in `Register` is a startup error: a server with a malformed skill refuses to start.

## Protocol test

Custom methods are registered on the test client too.

```go
c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil)
mcp.AddSendingCustomMethod[*listSkillsParams, *listSkillsResult](c, "skills/list")
mcp.AddSendingCustomMethod[*getSkillParams, *getSkillResult](c, "skills/get")
cs, err := c.Connect(ctx, clientTransport, nil)

list, err := mcp.CallCustomMethod[*listSkillsParams, *listSkillsResult](ctx, cs, "skills/list", &listSkillsParams{})
for _, r := range list.Skills[0].Resources {
	got, err := cs.ReadResource(ctx, &mcp.ReadResourceParams{URI: r.URI})
	// sha256 of got.Contents[0].Text equals r.Digest; len equals r.Size
}

_, err = mcp.CallCustomMethod[*getSkillParams, *getSkillResult](ctx, cs, "skills/get", &getSkillParams{URI: "skill://nope/SKILL.md"})
var je *jsonrpc.Error
// errors.As(err, &je) && je.Code == jsonrpc.CodeInvalidParams
```

Also assert `cs.InitializeResult().Capabilities.Extensions` contains `extensionID`.

## Not yet covered

- **Pagination**: the listing above returns everything in one page, which is valid while the catalog is small. Add `cursor` handling when it is not.
- **`resources/directory/read`**: undeclared, so clients will not call it. With complete manifests a host can answer directory questions from the entry.
