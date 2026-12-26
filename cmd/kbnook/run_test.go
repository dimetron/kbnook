package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dimetron/kbnook/internal/notebook"
	"github.com/dimetron/kbnook/internal/store"
)

// syncBuffer is a bytes.Buffer safe to read while the server logs to it.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func noEnv(string) string { return "" }

func TestParseConfigFlagErrors(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr error
		usage   bool
	}{
		{name: "help prints usage", args: []string{"-h"}, wantErr: flag.ErrHelp, usage: true},
		{name: "unknown flag", args: []string{"--nope"}},
		{name: "unknown flag after serve", args: []string{"serve", "--nope"}},
		{name: "version", args: []string{"--version"}, wantErr: flag.ErrHelp},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stderr bytes.Buffer
			_, err := parseConfig(tt.args, noEnv, &stderr)
			if err == nil {
				t.Fatal("parseConfig succeeded, want an error")
			}
			if tt.wantErr != nil && !errors.Is(err, tt.wantErr) {
				t.Errorf("error = %v, want %v", err, tt.wantErr)
			}
			if tt.usage && !strings.Contains(stderr.String(), "Usage: kbnook") {
				t.Errorf("stderr = %q, want the usage text", stderr.String())
			}
			if tt.name == "version" && !strings.Contains(stderr.String(), "kbnook "+buildVersion()) {
				t.Errorf("stderr = %q, want the version", stderr.String())
			}
		})
	}
}

func TestParseConfigDefaultData(t *testing.T) {
	t.Run("home directory", func(t *testing.T) {
		home := t.TempDir()
		t.Setenv("HOME", home)
		cfg, err := parseConfig(nil, noEnv, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		if want := filepath.Join(home, ".kbnook"); cfg.data != want {
			t.Errorf("data = %q, want %q", cfg.data, want)
		}
	})
	t.Run("no home directory", func(t *testing.T) {
		t.Setenv("HOME", "")
		t.Setenv("USERPROFILE", "")
		t.Setenv("home", "")
		_, err := parseConfig(nil, noEnv, io.Discard)
		if err == nil || !strings.Contains(err.Error(), "no home directory") {
			t.Errorf("error = %v, want one about the home directory", err)
		}
	})
}

func TestBuildVersion(t *testing.T) {
	old := version
	t.Cleanup(func() { version = old })

	version = "1.2.3"
	if got := buildVersion(); got != "1.2.3" {
		t.Errorf("linked version = %q, want 1.2.3", got)
	}
	version = ""
	if got := buildVersion(); got == "" {
		t.Error("buildVersion returned an empty string without a linked version")
	}
}

func TestOpenStore(t *testing.T) {
	// A stand-in S3 endpoint that says every bucket exists.
	s3srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	t.Cleanup(s3srv.Close)

	tests := []struct {
		name    string
		cfg     config
		wantErr string
	}{
		{name: "directory", cfg: config{data: filepath.Join(t.TempDir(), "nb")}},
		{name: "s3 without a bucket", cfg: config{data: "s3://"}, wantErr: "want s3://bucket"},
		{name: "s3 unparsable", cfg: config{data: "s3://a b:c/"}, wantErr: "want s3://bucket"},
		{name: "s3 bucket and prefix", cfg: config{data: "s3://bucket/some/prefix/", s3: storeS3(s3srv.URL)}},
		{name: "s3 bucket only", cfg: config{data: "s3://bucket", s3: storeS3(s3srv.URL)}},
		{name: "s3 bad endpoint", cfg: config{data: "s3://bucket", s3: storeS3("not a url")}, wantErr: "endpoint"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st, err := openStore(t.Context(), tt.cfg)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want one containing %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("openStore: %v", err)
			}
			if st == nil {
				t.Fatal("openStore returned a nil store")
			}
		})
	}
}

func TestRunCommand(t *testing.T) {
	dir := t.TempDir()
	base := []string{"--data", dir, "--actor", "human:test"}
	runCmd := func(t *testing.T, stdin string, args ...string) (string, string, error) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		err := run(t.Context(), append(append([]string{}, base...), args...), noEnv, strings.NewReader(stdin), &stdout, &stderr)
		return stdout.String(), stderr.String(), err
	}

	if _, _, err := runCmd(t, "", "note", "write", "memo", "--body", "hello from run"); err != nil {
		t.Fatalf("note write: %v", err)
	}
	out, _, err := runCmd(t, "", "note", "read", "memo", "--json")
	if err != nil || !strings.Contains(out, "hello from run") {
		t.Fatalf("note read = %q, %v; want the body written before", out, err)
	}
	if _, _, err := runCmd(t, "", "note", "read", "missing"); err == nil {
		t.Error("reading a missing note succeeded, want an error")
	}
	t.Run("store that cannot open", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		err := run(t.Context(), []string{"--data", "s3://", "note", "list"}, noEnv, strings.NewReader(""), &stdout, &stderr)
		if err == nil || !strings.Contains(err.Error(), "s3://bucket") {
			t.Errorf("error = %v, want the s3 URL complaint", err)
		}
	})
}

func TestRunConfigError(t *testing.T) {
	err := run(t.Context(), []string{"--nope"}, noEnv, strings.NewReader(""), io.Discard, io.Discard)
	if err == nil {
		t.Fatal("run with an unknown flag succeeded")
	}
}

func TestRunServeStoreError(t *testing.T) {
	err := run(t.Context(), []string{"--data", "s3://"}, noEnv, strings.NewReader(""), io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "s3://bucket") {
		t.Errorf("error = %v, want the s3 URL complaint", err)
	}
}

func TestRunStdio(t *testing.T) {
	devnull, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { devnull.Close() })
	oldStdin := os.Stdin
	os.Stdin = devnull // the MCP stdio transport reads os.Stdin; it is at EOF
	t.Cleanup(func() { os.Stdin = oldStdin })

	t.Run("client goes away", func(t *testing.T) {
		var stderr bytes.Buffer
		// EOF on stdin ends the session; whether that is reported as an
		// error is the SDK's business, so only the log line is checked.
		_ = run(t.Context(), []string{"--data", t.TempDir()}, noEnv, strings.NewReader(""), io.Discard, &stderr)
		if !strings.Contains(stderr.String(), "serving on stdio") {
			t.Errorf("stderr = %q, want the serving log line", stderr.String())
		}
	})
	t.Run("stopped by a signal", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := run(ctx, []string{"--data", t.TempDir(), "serve"}, noEnv, strings.NewReader(""), io.Discard, io.Discard); err != nil {
			t.Errorf("run with a cancelled context = %v, want nil", err)
		}
	})
}

var addrRE = regexp.MustCompile(`"addr":"([^"]+)"`)

// startHTTP runs the server on a free port and returns its base URL and a
// function that cancels it and returns what run returned.
func startHTTP(t *testing.T, extra ...string) (string, func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	var stderr syncBuffer
	done := make(chan error, 1)
	args := append([]string{"--data", t.TempDir(), "--http", "127.0.0.1:0"}, extra...)
	go func() { done <- run(ctx, args, noEnv, strings.NewReader(""), io.Discard, &stderr) }()

	var addr string
	deadline := time.Now().Add(10 * time.Second)
	for addr == "" {
		if m := addrRE.FindStringSubmatch(stderr.String()); m != nil {
			addr = m[1]
			break
		}
		select {
		case err := <-done:
			t.Fatalf("run returned before listening: %v; stderr: %s", err, stderr.String())
		case <-time.After(10 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("server never logged its address; stderr: %s", stderr.String())
		}
	}
	stopped := false
	stop := func() error {
		stopped = true
		cancel()
		select {
		case err := <-done:
			return err
		case <-time.After(20 * time.Second):
			t.Fatal("run did not return after cancel")
			return nil
		}
	}
	t.Cleanup(func() {
		if !stopped {
			_ = stop()
		}
	})
	return "http://" + addr, stop
}

func TestRunHTTP(t *testing.T) {
	url, stop := startHTTP(t)

	resp, err := http.Get(url + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("/healthz status = %d, want 200", resp.StatusCode)
	}
	cs := connectHTTP(t, url+"/mcp/agent-a", "")
	if out, isErr := callText(t, cs, "notebook_list", nil); isErr {
		t.Errorf("notebook_list: %s", out)
	}
	cs.Close()

	if err := stop(); err != nil {
		t.Errorf("run after cancel = %v, want nil", err)
	}
}

// TestRunHTTPCutsOpenStreams holds a standalone SSE stream open, which never
// goes idle, so graceful shutdown hits its deadline and the server closes
// the connection instead. It waits out the 5 second deadline.
func TestRunHTTPCutsOpenStreams(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the shutdown deadline")
	}
	url, stop := startHTTP(t)

	transport := &mcp.StreamableClientTransport{Endpoint: url + "/mcp", MaxRetries: -1}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(t.Context(), transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cs.Close() })
	time.Sleep(200 * time.Millisecond) // let the stream open

	if err := stop(); err != nil {
		t.Errorf("run after cancel = %v, want nil", err)
	}
}

func TestServeHTTPListenError(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })

	tests := []struct{ name, addr string }{
		{"address in use", ln.Addr().String()},
		{"not an address", "not an address"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := serveHTTP(t.Context(), config{http: tt.addr}, slog.New(slog.DiscardHandler),
				func(notebook.NotebookID, *mcp.SchemaCache) *mcp.Server { return nil })
			if err == nil || !strings.Contains(err.Error(), "listen on") {
				t.Errorf("error = %v, want a listen failure", err)
			}
		})
	}
}

// TestHTTPInvalidNotebookInitialize sends a well-formed initialize request, so
// the handler asks for a server and is refused for the bad notebook name.
func TestHTTPInvalidNotebookInitialize(t *testing.T) {
	url := newTestHTTP(t, "")
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"0"}}}`
	req, err := http.NewRequestWithContext(t.Context(), "POST", url+"/mcp/Not_Valid", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", resp.StatusCode)
	}
}

func TestMain(m *testing.M) {
	if os.Getenv("KBNOOK_TEST_AS_MAIN") == "1" {
		main() // the child process of TestMainExitCodes
		return
	}
	os.Exit(m.Run())
}

// TestMainInProcess runs main for the one outcome that returns instead of
// exiting: --version, reported as flag.ErrHelp.
func TestMainInProcess(t *testing.T) {
	oldArgs := os.Args
	t.Cleanup(func() { os.Args = oldArgs })
	os.Args = []string{"kbnook", "--version"}
	main()
}

// TestMainExitCodes runs main in a child process: it must exit 1 with the
// error on stderr when run fails, and 0 when it succeeds.
func TestMainExitCodes(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name     string
		args     []string
		wantExit int
		wantErr  string
	}{
		{"unknown flag", []string{"--nope"}, 1, "kbnook:"},
		{"command succeeds", []string{"--data", t.TempDir(), "notebook", "list"}, 0, ""},
		{"version", []string{"--version"}, 0, "kbnook "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), exe, tt.args...)
			cmd.Env = append(os.Environ(), "KBNOOK_TEST_AS_MAIN=1")
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			err := cmd.Run()
			code := 0
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				code = ee.ExitCode()
			} else if err != nil {
				t.Fatal(err)
			}
			if code != tt.wantExit {
				t.Errorf("exit code = %d, want %d; stderr: %s", code, tt.wantExit, stderr.String())
			}
			if !strings.Contains(stderr.String(), tt.wantErr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tt.wantErr)
			}
		})
	}
}

func storeS3(endpoint string) store.S3Config {
	return store.S3Config{Endpoint: endpoint, Region: "us-east-1", AccessKey: "k", SecretKey: "s"}
}

func TestVersionOf(t *testing.T) {
	info := &debug.BuildInfo{Main: debug.Module{Version: "v1.4.0"}}
	for _, tc := range []struct {
		name   string
		linked string
		info   *debug.BuildInfo
		ok     bool
		want   string
	}{
		{"linked in wins", "1.2.3", info, true, "1.2.3"},
		{"module version", "", info, true, "v1.4.0"},
		{"module without a version", "", &debug.BuildInfo{}, true, "(devel)"},
		{"no build information", "", nil, false, "(devel)"},
	} {
		if got := versionOf(tc.linked, tc.info, tc.ok); got != tc.want {
			t.Errorf("%s: versionOf = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// failingListener accepts nothing: the first Accept fails.
type failingListener struct{ net.Listener }

func (failingListener) Accept() (net.Conn, error) { return nil, errors.New("accept broke") }

// A listener that fails ends the server with an error that says so, rather
// than leaving it running without a way to take connections.
func TestServeOnListenerFailure(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	newServer := func(notebook.NotebookID, *mcp.SchemaCache) *mcp.Server { return nil }
	err = serveOn(t.Context(), failingListener{ln}, config{}, slog.New(slog.DiscardHandler), newServer)
	if err == nil || !strings.Contains(err.Error(), "serve http") || !strings.Contains(err.Error(), "accept broke") {
		t.Errorf("serveOn error = %v, want a serve http failure naming the cause", err)
	}
}
