package main

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dimetron/kbnook/internal/mcpserver"
	"github.com/dimetron/kbnook/internal/notebook"
	"github.com/dimetron/kbnook/internal/store"
)

func TestParseConfig(t *testing.T) {
	env := func(m map[string]string) func(string) string {
		return func(k string) string { return m[k] }
	}
	tests := []struct {
		name    string
		args    []string
		env     map[string]string
		want    config
		wantErr string
	}{
		{
			name: "flags",
			args: []string{"--data", "/d", "--http", ":9", "--notebook", "agent-a"},
			want: config{data: "/d", http: ":9", notebook: "agent-a", actor: "kbnook-cli/(devel)"},
		},
		{
			name: "environment",
			env: map[string]string{
				"KBNOOK_DATA": "s3://b/p", "KBNOOK_HTTP": ":8080", "KBNOOK_NOTEBOOK": "agent-b", "KBNOOK_TOKEN": "t", "KBNOOK_ACTOR": "human:ada",
				"AWS_ENDPOINT_URL_S3": "http://minio:9000", "AWS_REGION": "eu-west-1", "AWS_ACCESS_KEY_ID": "k", "AWS_SECRET_ACCESS_KEY": "s",
			},
			want: config{
				data: "s3://b/p", http: ":8080", notebook: "agent-b", token: "t", actor: "human:ada",
				s3: store.S3Config{Endpoint: "http://minio:9000", Region: "eu-west-1", AccessKey: "k", SecretKey: "s"},
			},
		},
		{
			name: "a flag beats the environment",
			args: []string{"--data", "/flag"},
			env:  map[string]string{"KBNOOK_DATA": "/env"},
			want: config{data: "/flag", notebook: "default", actor: "kbnook-cli/(devel)"},
		},
		{name: "invalid notebook", args: []string{"--data", "/d", "--notebook", "Not Valid"}, wantErr: "--notebook"},
		{
			name: "serve names the default and takes flags after it",
			args: []string{"--data", "/d", "serve", "--http", ":9"},
			want: config{data: "/d", http: ":9", notebook: "default", actor: "kbnook-cli/(devel)"},
		},
		{name: "stray argument after serve", args: []string{"--data", "/d", "serve", "now"}, wantErr: "unexpected argument"},
		{
			name: "anything else is a command, kept with its own flags",
			args: []string{"--data", "/d", "--actor", "human:ada", "note", "read", "x", "--json"},
			want: config{data: "/d", notebook: "default", actor: "human:ada", command: []string{"note", "read", "x", "--json"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseConfig(tt.args, env(tt.env), io.Discard)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want one containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseConfig: %v", err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("config = %+v, want %+v", got, tt.want)
			}
		})
	}
}

// newTestHTTP serves the real HTTP handler on a temp directory store.
func newTestHTTP(t *testing.T, token string) string {
	t.Helper()
	st, err := store.OpenFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc := notebook.NewService(st)
	logger := slog.New(slog.DiscardHandler)
	handler := newHTTPHandler(config{notebook: "default", token: token}, logger,
		func(nb notebook.NotebookID, cache *mcp.SchemaCache) *mcp.Server {
			return mcpserver.New(svc, mcpserver.Config{Version: "test", DefaultNotebook: nb, SchemaCache: cache})
		})
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv.URL
}

type bearerTransport string

func (b bearerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

func connectHTTP(t *testing.T, endpoint, token string) *mcp.ClientSession {
	t.Helper()
	transport := &mcp.StreamableClientTransport{Endpoint: endpoint, DisableStandaloneSSE: true, MaxRetries: -1}
	if token != "" {
		transport.HTTPClient = &http.Client{Transport: bearerTransport(token)}
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(t.Context(), transport, nil)
	if err != nil {
		t.Fatalf("connect to %s: %v", endpoint, err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func callText(t *testing.T, cs *mcp.ClientSession, tool string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	return res.Content[0].(*mcp.TextContent).Text, res.IsError
}

func TestHTTPPathNamesTheAgentsNotebook(t *testing.T) {
	url := newTestHTTP(t, "")
	a := connectHTTP(t, url+"/mcp/agent-a", "")
	b := connectHTTP(t, url+"/mcp/agent-b", "")
	plain := connectHTTP(t, url+"/mcp", "")

	if out, isErr := callText(t, a, "note_write", map[string]any{"id": "memo", "body": "from agent a"}); isErr || !strings.Contains(out, `"notebook":"agent-a"`) {
		t.Fatalf("note_write through /mcp/agent-a = %s; want it stored in agent-a", out)
	}
	if out, isErr := callText(t, b, "note_read", map[string]any{"id": "memo"}); !isErr || !strings.Contains(out, `notebook "agent-b"`) {
		t.Errorf("agent-b read agent-a's memo by default: %s", out)
	}
	if out, _ := callText(t, plain, "notebook_list", nil); !strings.Contains(out, `"default_notebook":"default"`) {
		t.Errorf("/mcp without a notebook: %s; want the server default", out)
	}

	t.Run("an invalid notebook in the URL is refused", func(t *testing.T) {
		resp, err := http.Post(url+"/mcp/Not_Valid", "application/json", strings.NewReader(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("status = %d, want 400", resp.StatusCode)
		}
	})
}

func TestHTTPBearerToken(t *testing.T) {
	url := newTestHTTP(t, "s3cret")

	status := func(method, path, auth string) int {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, url+path, strings.NewReader(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	if got := status("POST", "/mcp", ""); got != http.StatusUnauthorized {
		t.Errorf("no token: status %d, want 401", got)
	}
	if got := status("POST", "/mcp/agent-a", "Bearer wrong"); got != http.StatusUnauthorized {
		t.Errorf("wrong token: status %d, want 401", got)
	}
	if got := status("GET", "/healthz", ""); got != http.StatusOK {
		t.Errorf("/healthz without a token: status %d, want 200", got)
	}

	cs := connectHTTP(t, url+"/mcp/agent-a", "s3cret")
	if out, isErr := callText(t, cs, "notebook_list", nil); isErr {
		t.Errorf("call with the right token failed: %s", out)
	}
}
