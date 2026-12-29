package store_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dimetron/kbnook/internal/notebook"
	"github.com/dimetron/kbnook/internal/store"
)

// fakeS3 answers every request about an object with a fixed status, and says
// the bucket exists unless noBucket is set. It records what it was sent.
type fakeS3 struct {
	mu         sync.Mutex
	status     int
	noBucket   bool
	truncate   bool // answer a GET with the start of a body, then stall
	lastType   string
	lastMethod string
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastMethod = r.Method
	f.lastType = r.Header.Get("Content-Type")
	io.Copy(io.Discard, r.Body)
	if strings.Count(strings.Trim(r.URL.Path, "/"), "/") == 0 && r.URL.Path != "" && r.URL.Query().Get("prefix") == "" && r.Method == http.MethodHead { // HEAD bucket
		if f.noBucket {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(http.StatusOK)
		return
	}
	if f.truncate && r.Method == http.MethodGet {
		w.Header().Set("Content-Length", "10")
		w.Header().Set("ETag", `"abc"`)
		w.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
		w.WriteHeader(http.StatusOK)
		io.WriteString(w, "abc")
		w.(http.Flusher).Flush()
		<-r.Context().Done() // stall mid-body until the client gives up
	}
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(f.status)
	io.WriteString(w, `<?xml version="1.0"?><Error><Code>Fault</Code><Message>injected</Message></Error>`)
}

func openFake(t *testing.T, f *fakeS3) *store.S3 {
	t.Helper()
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	s, err := store.OpenS3(t.Context(), store.S3Config{Bucket: "bkt", Prefix: "p/", Endpoint: srv.URL, Region: "us-east-1", AccessKey: "k", SecretKey: "s"})
	if err != nil {
		t.Fatalf("OpenS3: %v", err)
	}
	return s
}

func TestOpenS3Failures(t *testing.T) {
	ctx := t.Context()
	cfg := store.S3Config{Bucket: "bkt", Region: "us-east-1", AccessKey: "k", SecretKey: "s"}

	bad := cfg
	bad.Endpoint = "not a url"
	if _, err := store.OpenS3(ctx, bad); err == nil || !strings.Contains(err.Error(), "http://host:9000") {
		t.Errorf("a malformed endpoint: error = %v, want the expected form", err)
	}

	refused := cfg
	refused.Endpoint = "http://-bad-:9000" // a URL, but not a host name
	if _, err := store.OpenS3(ctx, refused); err == nil || !strings.Contains(err.Error(), "open s3") {
		t.Errorf("a host name the client refuses: error = %v, want an open s3 failure", err)
	}

	missing := &fakeS3{noBucket: true}
	srv := httptest.NewServer(missing)
	defer srv.Close()
	cfg.Endpoint = srv.URL
	if _, err := store.OpenS3(ctx, cfg); err == nil || !strings.Contains(err.Error(), "bucket does not exist") {
		t.Errorf("a missing bucket: error = %v, want it named", err)
	}

	srv.Close() // nothing is listening any more
	short, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel() // the client would otherwise retry for seconds
	if _, err := store.OpenS3(short, cfg); err == nil || !strings.Contains(err.Error(), `bucket "bkt"`) {
		t.Errorf("an unreachable service: error = %v, want the bucket named", err)
	}
}

// Failures the service reports are wrapped with the key and, where the
// contract has a sentinel for them, mapped to it.
func TestS3ErrorMapping(t *testing.T) {
	ctx := t.Context()
	f := &fakeS3{}
	s := openFake(t, f)

	set := func(code int) { f.mu.Lock(); f.status = code; f.mu.Unlock() }

	set(http.StatusNotFound)
	if _, _, err := s.Get(ctx, "a.md"); !errors.Is(err, notebook.ErrNotFound) {
		t.Errorf("Get 404 error = %v, want ErrNotFound", err)
	}
	set(http.StatusForbidden)
	if _, _, err := s.Get(ctx, "a.md"); err == nil || errors.Is(err, notebook.ErrNotFound) || !strings.Contains(err.Error(), `get "a.md"`) {
		t.Errorf("Get 403 error = %v, want a failure naming the key that is not ErrNotFound", err)
	}

	for _, tc := range []struct {
		name     string
		cond     notebook.Cond
		status   int
		conflict bool
	}{
		{"create, taken", notebook.Cond{Absent: true}, http.StatusPreconditionFailed, true},
		{"update, changed", notebook.Cond{Version: "v"}, http.StatusPreconditionFailed, true},
		{"update, in flight", notebook.Cond{Version: "v"}, http.StatusConflict, true},
		{"update, gone", notebook.Cond{Version: "v"}, http.StatusNotFound, true},
		{"unconditional 412 is not a conflict", notebook.Cond{}, http.StatusPreconditionFailed, false},
		{"unconditional 404 is not a conflict", notebook.Cond{}, http.StatusNotFound, false},
		{"server fault", notebook.Cond{Version: "v"}, http.StatusForbidden, false},
	} {
		set(tc.status)
		_, err := s.Put(ctx, "a.md", []byte("x"), tc.cond)
		if err == nil || errors.Is(err, notebook.ErrConflict) != tc.conflict || !strings.Contains(err.Error(), `put "a.md"`) {
			t.Errorf("%s: error = %v, want conflict=%v naming the key", tc.name, err, tc.conflict)
		}
	}

	set(http.StatusForbidden)
	if err := s.Delete(ctx, "a.md"); err == nil || !strings.Contains(err.Error(), `delete "a.md"`) {
		t.Errorf("Delete 403 error = %v, want a failure naming the key", err)
	}
	if _, err := s.List(ctx, "a/"); err == nil || !strings.Contains(err.Error(), `list "a/"`) {
		t.Errorf("List 403 error = %v, want a failure naming the prefix", err)
	}
}

// Notes are stored as markdown and everything else the store is given as
// JSON when the key says so.
func TestS3ContentType(t *testing.T) {
	f := &fakeS3{status: http.StatusOK}
	s := openFake(t, f)
	for _, tc := range []struct{ key, want string }{
		{"n/a.md", "text/markdown; charset=utf-8"},
		{"n/meta.json", "application/json"},
	} {
		s.Put(t.Context(), tc.key, []byte("x"), notebook.Cond{}) // the reply is an error; the request is what is checked
		f.mu.Lock()
		got := f.lastType
		f.mu.Unlock()
		if got != tc.want {
			t.Errorf("Put(%q) sent Content-Type %q, want %q", tc.key, got, tc.want)
		}
	}
}

// A bucket name the client refuses fails before any request is made.
func TestS3GetRefusedByClient(t *testing.T) {
	srv := httptest.NewServer(&fakeS3{})
	defer srv.Close()
	// The bucket exists for OpenS3's check, then the client is pointed at an
	// invalid object name by a key that no HTTP client can send.
	s, err := store.OpenS3(t.Context(), store.S3Config{Bucket: "bkt", Endpoint: srv.URL, Region: "us-east-1", AccessKey: "k", SecretKey: "s"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Get(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "get") {
		t.Errorf("Get with an empty key error = %v, want a failure", err)
	}
}

// A body that stops short is an error, not a shorter note: the headers
// arrive, the rest does not, and the read fails when the caller gives up.
func TestS3GetTruncatedBody(t *testing.T) {
	s := openFake(t, &fakeS3{truncate: true})
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	if data, _, err := s.Get(ctx, "a.md"); err == nil || errors.Is(err, notebook.ErrNotFound) {
		t.Errorf("Get of a truncated body = %q, %v; want a failure", data, err)

	}
}

// replacedOnSecondRead answers the first GET (the Stat) with one ETag, then
// the body read with the 412 the service returns when the object changed in
// between: the race an ordinary Get meets while another writer replaces the
// object. After the given number of 412s it answers normally.
type replacedOnSecondRead struct {
	mu     sync.Mutex
	reads  int
	races  int // how many body reads to fail with 412 first
	body   string
	etag   string
	status int
}

func (f *replacedOnSecondRead) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Method == http.MethodHead && r.URL.Query().Get("prefix") == "" && strings.Count(strings.Trim(r.URL.Path, "/"), "/") == 1 {
		w.WriteHeader(http.StatusOK) // the bucket exists
		return
	}
	io.Copy(io.Discard, r.Body)
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.WriteHeader(f.status)
		return
	}
	f.reads++
	// A GET with a Range is the body read that follows the Stat; the client
	// conditions it on the ETag the Stat reported.
	bodyRead := r.Header.Get("Range") != "" || r.Header.Get("If-Match") != ""
	if bodyRead && f.races > 0 {
		f.races--
		w.Header().Set("Content-Type", "application/xml")
		w.WriteHeader(http.StatusPreconditionFailed)
		io.WriteString(w, `<?xml version="1.0"?><Error><Code>PreconditionFailed</Code><Message>At least one of the preconditions you specified did not hold.</Message></Error>`)
		return
	}
	w.Header().Set("ETag", `"`+f.etag+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(f.body)))
	w.Header().Set("Last-Modified", "Mon, 02 Jan 2006 15:04:05 GMT")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		io.WriteString(w, f.body)
	}
}

// TestS3GetRetriesWhenTheObjectChangesMidRead holds the fix for the lost
// log entries: a Get whose body read fails with 412 because another writer
// replaced the object starts again, so the caller gets one object's content
// and its version instead of an error that silently drops work.
func TestS3GetRetriesWhenTheObjectChangesMidRead(t *testing.T) {
	f := &replacedOnSecondRead{races: 2, body: "log entries\n", etag: "v9", status: http.StatusOK}
	srv := httptest.NewServer(f)
	defer srv.Close()
	s, err := store.OpenS3(t.Context(), store.S3Config{Bucket: "bkt", Endpoint: srv.URL, Region: "us-east-1", AccessKey: "k", SecretKey: "s"})
	if err != nil {
		t.Fatal(err)
	}
	data, version, err := s.Get(t.Context(), "bundles/n/log.md")
	if err != nil {
		t.Fatalf("Get after the object changed mid-read = %v, want a retry to succeed", err)
	}
	if string(data) != "log entries\n" || version != "v9" {
		t.Errorf("Get = %q version %q, want the object's content and its ETag", data, version)
	}
	if f.reads < 3 {
		t.Errorf("reads = %d, want the stat and body read retried after each 412", f.reads)
	}
}

// A 412 that never clears is reported rather than retried forever.
func TestS3GetGivesUpOnAPersistentPreconditionFailure(t *testing.T) {
	f := &replacedOnSecondRead{races: 1000, body: "x", etag: "v1", status: http.StatusOK}
	srv := httptest.NewServer(f)
	defer srv.Close()
	s, err := store.OpenS3(t.Context(), store.S3Config{Bucket: "bkt", Endpoint: srv.URL, Region: "us-east-1", AccessKey: "k", SecretKey: "s"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Get(t.Context(), "a.md"); err == nil || !strings.Contains(err.Error(), `get "a.md"`) {
		t.Errorf("Get on a persistent 412 = %v, want a failure naming the key", err)
	}
}
