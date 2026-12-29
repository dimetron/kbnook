package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// The end-to-end tests build the real binary and run it as separate
// processes, the way it is deployed: several commands and a server sharing
// one store. That is the one thing the package tests cannot show, since
// they share a process and its locks.

// TestE2EFS runs against a local directory.
func TestE2EFS(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs the binary")
	}
	e2e(t, t.TempDir())
}

// TestE2ES3 runs against a real S3-compatible service, RustFS in
// `task test:e2e` and in CI. It is skipped unless KBNOOK_TEST_S3_BUCKET
// names a bucket, with the service given by the usual AWS_* variables.
func TestE2ES3(t *testing.T) {
	bucket := os.Getenv("KBNOOK_TEST_S3_BUCKET")
	if bucket == "" {
		t.Skip("KBNOOK_TEST_S3_BUCKET not set")
	}
	ensureBucket(t, bucket)
	e2e(t, fmt.Sprintf("s3://%s/e2e-%d", bucket, time.Now().UnixNano()))
}

// ensureBucket waits for a local S3 service to answer and creates the test
// bucket if it is missing.
func ensureBucket(t *testing.T, bucket string) {
	t.Helper()
	u, err := url.Parse(os.Getenv("AWS_ENDPOINT_URL_S3"))
	if err != nil || u.Host == "" {
		return // AWS itself: the bucket must exist
	}
	client, err := minio.New(u.Host, &minio.Options{
		Creds:  credentials.NewStaticV4(os.Getenv("AWS_ACCESS_KEY_ID"), os.Getenv("AWS_SECRET_ACCESS_KEY"), ""),
		Secure: u.Scheme == "https",
		Region: os.Getenv("AWS_REGION"),
	})
	if err != nil {
		t.Fatalf("s3 client: %v", err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for {
		ok, err := client.BucketExists(t.Context(), bucket)
		if err == nil && !ok {
			err = client.MakeBucket(t.Context(), bucket, minio.MakeBucketOptions{Region: os.Getenv("AWS_REGION")})
		}
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("s3 service at %s is not ready: %v", u, err)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// binary is kbnook built for the tests, and the store it is pointed at.
type binary struct {
	t    *testing.T
	path string
	data string
}

func buildBinary(t *testing.T, data string) *binary {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kbnook")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", path, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return &binary{t: t, path: path, data: data}
}

// try runs one command as its own process and returns its stdout.
func (b *binary) try(stdin string, args ...string) (string, error) {
	cmd := exec.CommandContext(b.t.Context(), b.path, append([]string{"--data", b.data}, args...)...)
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return stdout.String(), fmt.Errorf("%w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return stdout.String(), nil
}

// run is try for a command that must succeed.
func (b *binary) run(args ...string) string {
	b.t.Helper()
	out, err := b.try("", args...)
	if err != nil {
		b.t.Fatalf("kbnook %s: %v", strings.Join(args, " "), err)
	}
	return out
}

// json runs a command with --json and decodes the object it printed.
func (b *binary) json(args ...string) map[string]any {
	b.t.Helper()
	out := b.run(append(args, "--json")...)
	var v map[string]any
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		b.t.Fatalf("kbnook %s --json printed %q: %v", strings.Join(args, " "), out, err)
	}
	return v
}

// serve starts the HTTP server on a free port and returns its base URL.
func (b *binary) serve() string {
	b.t.Helper()
	cmd := exec.CommandContext(b.t.Context(), b.path, "serve", "--data", b.data, "--http", "127.0.0.1:0")
	stderr, err := cmd.StderrPipe()
	if err != nil {
		b.t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		b.t.Fatalf("start server: %v", err)
	}
	b.t.Cleanup(func() {
		cmd.Process.Signal(os.Interrupt)
		cmd.Wait()
	})
	// The server logs its address once it listens.
	addr := make(chan string, 1)
	go func() {
		defer close(addr)
		lines := bufio.NewScanner(stderr)
		for lines.Scan() {
			var entry struct{ Msg, Addr string }
			if json.Unmarshal(lines.Bytes(), &entry) == nil && entry.Msg == "serving on http" {
				addr <- entry.Addr
				break
			}
		}
		for lines.Scan() { // keep draining so the server never blocks on its log
		}
	}()
	select {
	case a, ok := <-addr:
		if !ok {
			b.t.Fatal("server exited before it was listening")
		}
		return "http://" + a
	case <-time.After(30 * time.Second):
		b.t.Fatal("server did not start listening")
		return ""
	}
}

// together runs n functions at once and reports how many returned nil.
func together(n int, f func(i int) error) int {
	var (
		wg sync.WaitGroup
		mu sync.Mutex
		ok int
	)
	for i := range n {
		wg.Go(func() {
			if f(i) == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return ok
}

// e2e is the scenario, the same for every store.
func e2e(t *testing.T, data string) {
	kb := buildBinary(t, data)

	t.Run("commands", func(t *testing.T) {
		body := "# Billing\n\nOwned by [Ada](/people/ada.md). Retries are capped at three.\n"
		if out, err := kb.try(body, "note", "write", "services/billing", "--body-file", "-", "--tags", "payments"); err != nil || !strings.HasPrefix(out, "created services/billing") {
			t.Fatalf("note write: %q, %v", out, err)
		}
		if got := kb.run("note", "read", "services/billing", "--raw"); got != body {
			t.Errorf("note read --raw = %q, want what was written", got)
		}
		kb.run("note", "write", "people/ada", "--body", "On call for [billing](/services/billing.md).", "--title", "Ada")
		kb.run("note", "edit", "services/billing", "--old", "three", "--new", "five")
		if got := kb.run("note", "search", "retries", "capped"); !strings.Contains(got, "services/billing") {
			t.Errorf("note search = %q", got)
		}
		if got := kb.run("note", "list", "--linked-to", "services/billing"); !strings.HasPrefix(got, "people/ada") {
			t.Errorf("note list --linked-to = %q", got)
		}
		if got := kb.run("note", "read", "index"); !strings.Contains(got, "(services/billing.md)") || !strings.Contains(got, "[Ada](people/ada.md)") {
			t.Errorf("index does not list both notes:\n%s", got)
		}
		if got := kb.run("note", "read", "log"); strings.Count(got, "services/billing.md") < 2 {
			t.Errorf("log lacks the creation and the edit:\n%s", got)
		}
		kb.run("note", "delete", "people/ada")
		if got := kb.run("note", "read", "services/billing"); !strings.Contains(got, "people/ada (missing)") {
			t.Errorf("after deleting its target, the link is not reported missing:\n%s", got)
		}
		if _, err := kb.try("", "note", "read", "people/ada"); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Errorf("reading a deleted note: %v, want not found and a failing exit", err)
		}
	})

	t.Run("history survives a separate process", func(t *testing.T) {
		// Each command is its own process, so this is what holds between
		// them: the revision written by one is readable by the next.
		kb.run("note", "write", "hist", "--body", "first body\n")
		first := kb.json("note", "read", "hist")["version"].(string)
		kb.run("note", "write", "hist", "--body", "second body\n")

		if got := kb.run("note", "read", "hist", "--version", first, "--raw"); got != "first body\n" {
			t.Errorf("reading a revision from another process = %q, want the replaced body", got)
		}
		kb.run("note", "delete", "hist")
		if got := kb.run("note", "read", "hist", "--version", first, "--raw"); got != "first body\n" {
			t.Errorf("reading a deleted note's revision from another process = %q", got)
		}
	})

	t.Run("check reports problems and exits nonzero", func(t *testing.T) {
		// The check must see what separate processes wrote, and its exit code
		// is what CI gates on.
		kb.run("--notebook", "checked", "note", "write", "good", "--body", "Body.\n")
		if _, err := kb.try("", "--notebook", "checked", "notebook", "check"); err != nil {
			t.Fatalf("check on a clean notebook: %v", err)
		}
		kb.run("--notebook", "checked", "note", "write", "broken", "--body", "See [gone](/gone.md).\n")

		out, err := kb.try("", "--notebook", "checked", "notebook", "check")
		if err == nil {
			t.Fatalf("check on a broken notebook succeeded, want a nonzero exit")
		}
		if !strings.Contains(out, "gone") {
			t.Errorf("check output = %q, want the broken link named", out)
		}
		// --fix repairs the index the broken note created, and nothing else.
		if out, err := kb.try("", "--notebook", "checked", "notebook", "check", "--fix"); err == nil {
			t.Errorf("check --fix on a broken link succeeded; the link is not the server's to fix: %q", out)

		}
	})

	t.Run("notebooks are separate", func(t *testing.T) {
		kb.run("notebook", "create", "team", "--title", "Team")
		kb.run("--notebook", "team", "note", "write", "handbook", "--body", "Shared xylophone policy.")
		if got := kb.run("note", "search", "xylophone"); got != "" {
			t.Errorf("the default notebook finds the team's note: %q", got)
		}
		if got := kb.run("note", "search", "xylophone", "--notebook", "team"); !strings.Contains(got, "handbook") {
			t.Errorf("the team notebook does not find its own note: %q", got)
		}
		if got := kb.run("note", "search", "xylophone", "--notebooks", "default,team"); !strings.Contains(got, "team:handbook") {
			t.Errorf("a search over both notebooks does not find the team's note: %q", got)
		}
		if got := kb.run("notebook", "list"); !strings.Contains(got, "* default") || !strings.Contains(got, "team") {
			t.Errorf("notebook list:\n%s", got)
		}
	})

	t.Run("concurrent ADRs get distinct numbers", func(t *testing.T) {
		const writers = 8
		if ok := together(writers, func(i int) error {
			_, err := kb.try("", "--notebook", "decisions", "adr", "create", fmt.Sprintf("Decision %c", 'a'+i), "--decision", "Decided.")
			return err
		}); ok != writers {
			t.Fatalf("%d of %d concurrent adr create commands succeeded", ok, writers)
		}
		numbers := regexp.MustCompile(`(?m)^adr/(\d{4})-`).FindAllStringSubmatch(kb.run("--notebook", "decisions", "note", "list", "--prefix", "adr/"), -1)
		var got []string
		for _, m := range numbers {
			got = append(got, m[1])
		}
		want := []string{"0001", "0002", "0003", "0004", "0005", "0006", "0007", "0008"}
		if !slices.Equal(got, want) {
			t.Errorf("ADR numbers = %v, want %v", got, want)
		}
		// Every writer also updates the index and the log; none may be lost.
		if index := kb.run("--notebook", "decisions", "note", "read", "index"); strings.Count(index, "](adr/000") != writers {
			t.Errorf("index lists %d of %d ADRs:\n%s", strings.Count(index, "](adr/000"), writers, index)
		}
		if log := kb.run("--notebook", "decisions", "note", "read", "log"); strings.Count(log, "**Creation**") != writers {
			t.Errorf("log has %d of %d creations:\n%s", strings.Count(log, "**Creation**"), writers, log)
		}
		kb.run("--notebook", "decisions", "adr", "update", "3", "accepted")
		if got := kb.run("--notebook", "decisions", "adr", "create", "Replace three", "--decision", "Again.", "--supersedes", "3"); !strings.HasPrefix(got, "created adr/0009-replace-three") {
			t.Errorf("the next ADR = %q, want number 9", got)
		}
		if got := kb.run("--notebook", "decisions", "note", "list", "--prefix", "adr/0003"); !strings.Contains(got, "superseded") {
			t.Errorf("ADR 3 after being superseded: %q", got)
		}
	})

	t.Run("a server and commands share a notebook", func(t *testing.T) {
		base := kb.serve()
		agent := connectHTTP(t, base+"/mcp/agent-a", "")
		other := connectHTTP(t, base+"/mcp/agent-b", "")

		if out, isErr := callText(t, agent, "note_write", map[string]any{"id": "memo", "body": "The zeppelin ships on Friday."}); isErr {
			t.Fatalf("note_write over MCP: %s", out)
		}
		if got := kb.run("--notebook", "agent-a", "note", "read", "memo", "--raw"); got != "The zeppelin ships on Friday.\n" {
			t.Errorf("a command reads %q, want what the agent wrote", got)
		}
		kb.run("--notebook", "agent-a", "note", "write", "plan", "--body", "The marmalade budget is approved.")
		if out, isErr := callText(t, agent, "note_search", map[string]any{"query": "marmalade"}); isErr || !strings.Contains(out, `"id":"plan"`) {
			t.Errorf("the running server does not find a note written by a command: %s", out)
		}
		if out, _ := callText(t, other, "note_search", map[string]any{"query": "zeppelin marmalade"}); !strings.Contains(out, `"hits":[]`) {
			t.Errorf("agent-b finds agent-a's notes: %s", out)
		}

		// Half the appends go through the server, half through commands.
		// Each either lands or is refused; none may be lost silently.
		const writers = 8
		ok := together(writers, func(i int) error {
			line := fmt.Sprintf("\nappended %d", i)
			if i%2 == 0 {
				if out, isErr := callText(t, agent, "note_edit", map[string]any{"id": "memo", "new_text": line}); isErr {
					return fmt.Errorf("%s", out)
				}
				return nil
			}
			_, err := kb.try("", "--notebook", "agent-a", "note", "edit", "memo", "--new", line)
			return err
		})
		kept := strings.Count(kb.run("--notebook", "agent-a", "note", "read", "memo", "--raw"), "\nappended ")
		if kept != ok || ok == 0 {
			t.Errorf("%d appends reported success and %d are in the note; want the same, and more than none", ok, kept)
		}
		if out, _ := callText(t, agent, "note_read", map[string]any{"id": "memo"}); strings.Count(out, `appended `) < kept {
			t.Errorf("the server serves a stale memo after concurrent edits: %s", out)
		}
	})
}
