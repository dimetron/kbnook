// Command kbnook is an MCP server and a command line for AI knowledge
// notebooks.
//
// Without a command, or with "serve", it speaks MCP over stdio by default and
// over Streamable HTTP with --http. Any other command ("note read", "adr
// create", ...) runs once against the same notebooks and exits.
// Notebooks live in a local directory by default, or in an S3 bucket when
// --data is an s3:// URL.
package main

import (
	"context"
	"crypto/subtle"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/dimetron/kbnook/internal/cli"
	"github.com/dimetron/kbnook/internal/mcpserver"
	"github.com/dimetron/kbnook/internal/notebook"
	"github.com/dimetron/kbnook/internal/store"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Getenv, os.Stdin, os.Stdout, os.Stderr); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return
		}
		if errors.Is(err, cli.ErrFoundProblems) {
			// The command printed what it found; exiting nonzero is the
			// whole signal, and repeating it would be noise in a CI log.
			os.Exit(1)
		}
		fmt.Fprintln(os.Stderr, "kbnook:", err)
		os.Exit(1)
	}
}

// config is everything read from flags and the environment, once.
type config struct {
	data     string
	http     string
	notebook notebook.NotebookID
	token    string
	s3       store.S3Config
	// command is the CLI command to run instead of serving; empty to serve.
	command []string
	// actor is recorded as the author of changes made by CLI commands.
	actor string
}

func parseConfig(args []string, getenv func(string) string, stderr io.Writer) (config, error) {
	env := func(fallback string, keys ...string) string {
		for _, k := range keys {
			if v := getenv(k); v != "" {
				return v
			}
		}
		return fallback
	}

	fs := flag.NewFlagSet("kbnook", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var (
		cfg      config
		nb       string
		showVers bool
	)
	fs.StringVar(&cfg.data, "data", env("", "KBNOOK_DATA"), "where notebooks are stored: a directory, or s3://bucket/prefix (env KBNOOK_DATA; default ~/.kbnook)")
	fs.StringVar(&cfg.http, "http", env("", "KBNOOK_HTTP"), "serve Streamable HTTP on this address, e.g. :8080, instead of stdio (env KBNOOK_HTTP)")
	fs.StringVar(&nb, "notebook", env("default", "KBNOOK_NOTEBOOK"), "notebook that tools use when the caller names none: the agent's own memory (env KBNOOK_NOTEBOOK)")
	fs.StringVar(&cfg.s3.Endpoint, "s3-endpoint", env("", "AWS_ENDPOINT_URL_S3", "AWS_ENDPOINT_URL"), "S3 endpoint URL for non-AWS services such as MinIO (env AWS_ENDPOINT_URL_S3)")
	fs.StringVar(&cfg.s3.Region, "s3-region", env("", "AWS_REGION", "AWS_DEFAULT_REGION"), "S3 region (env AWS_REGION)")
	fs.StringVar(&cfg.actor, "actor", env("kbnook-cli/"+buildVersion(), "KBNOOK_ACTOR"), "who a command's changes are attributed to in the notebook log, e.g. human:ada (env KBNOOK_ACTOR)")
	fs.BoolVar(&showVers, "version", false, "print the version and exit")
	fs.Usage = func() {
		fmt.Fprintln(stderr, "Usage: kbnook [flags] [command]")
		fmt.Fprintln(stderr)
		fmt.Fprintln(stderr, "Without a command kbnook serves MCP. 'kbnook help' lists the commands.")
		fmt.Fprintln(stderr)
		fs.PrintDefaults()
		fmt.Fprintln(stderr)
		fmt.Fprintln(stderr, "Environment: KBNOOK_TOKEN requires 'Authorization: Bearer <token>' on HTTP requests.")
		fmt.Fprintln(stderr, "S3 credentials come from AWS_ACCESS_KEY_ID / AWS_SECRET_ACCESS_KEY / AWS_SESSION_TOKEN,")
		fmt.Fprintln(stderr, "or else from the shared credentials file or the instance, pod or task role.")
	}
	if err := fs.Parse(args); err != nil {
		return config{}, err
	}
	switch {
	case fs.NArg() == 0:
	case fs.Arg(0) == "serve":
		// "serve" names the default; its flags may follow it.
		if err := fs.Parse(fs.Args()[1:]); err != nil {
			return config{}, err
		}
		if fs.NArg() > 0 {
			return config{}, fmt.Errorf("unexpected argument %q after serve", fs.Arg(0))
		}
	default:
		cfg.command = fs.Args()
	}
	if showVers {
		fmt.Fprintln(stderr, "kbnook", buildVersion())
		return config{}, flag.ErrHelp
	}

	id, err := notebook.ParseNotebookID(nb)
	if err != nil {
		return config{}, fmt.Errorf("--notebook: %w", err)
	}
	cfg.notebook = id
	cfg.token = getenv("KBNOOK_TOKEN")
	cfg.s3.AccessKey = getenv("AWS_ACCESS_KEY_ID")
	cfg.s3.SecretKey = getenv("AWS_SECRET_ACCESS_KEY")
	cfg.s3.SessionToken = getenv("AWS_SESSION_TOKEN")

	if cfg.data == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return config{}, fmt.Errorf("no --data given and no home directory to default to: %w", err)
		}
		cfg.data = filepath.Join(home, ".kbnook")
	}
	return cfg, nil
}

// version is the release version. Release builds set it at link time with
// -ldflags "-X main.version=1.2.3"; it is never assigned at run time.
var version string

// buildVersion reports the version of this binary: the one linked in by a
// release build, or else the module version that `go install` records.
func buildVersion() string {
	info, ok := debug.ReadBuildInfo()
	return versionOf(version, info, ok)
}

// versionOf picks the version to report from the linked-in one and the
// build information, which a binary built without module support lacks.
func versionOf(linked string, info *debug.BuildInfo, ok bool) string {
	if linked != "" {
		return linked
	}
	if ok && info.Main.Version != "" {
		return info.Main.Version
	}
	return "(devel)"
}

func run(ctx context.Context, args []string, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer) error {
	cfg, err := parseConfig(args, getenv, stderr)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	if len(cfg.command) > 0 {
		// A command reports its own errors; only absorbed failures are logged.
		logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
		return cli.Run(ctx, cli.Config{
			Open: func(ctx context.Context) (*notebook.Service, error) {
				st, err := openStore(ctx, cfg)
				if err != nil {
					return nil, err
				}
				return notebook.NewService(st, notebook.WithLogger(logger)), nil
			},
			DefaultNotebook: cfg.notebook,
			Actor:           cfg.actor,
			Version:         buildVersion(),
			Stdin:           stdin,
			Stdout:          stdout,
			Stderr:          stderr,
		}, cfg.command)
	}

	// stdout is the protocol stream on stdio: all logging goes to stderr.
	logger := slog.New(slog.NewJSONHandler(stderr, nil))

	st, err := openStore(ctx, cfg)
	if err != nil {
		return err
	}
	svc := notebook.NewService(st, notebook.WithLogger(logger))
	newServer := func(nb notebook.NotebookID, cache *mcp.SchemaCache) *mcp.Server {
		return mcpserver.New(svc, mcpserver.Config{
			Version:         buildVersion(),
			DefaultNotebook: nb,
			Logger:          logger,
			SchemaCache:     cache,
		})
	}

	if cfg.http == "" {
		logger.Info("serving on stdio", "data", cfg.data, "notebook", cfg.notebook)
		err := newServer(cfg.notebook, nil).Run(ctx, &mcp.StdioTransport{})
		if ctx.Err() != nil {
			return nil // stopped by a signal
		}
		return err
	}
	return serveHTTP(ctx, cfg, logger, newServer)
}

// openStore picks the backend from the form of --data.
func openStore(ctx context.Context, cfg config) (notebook.Store, error) {
	if !strings.HasPrefix(cfg.data, "s3://") {
		return store.OpenFS(cfg.data)
	}
	u, err := url.Parse(cfg.data)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("--data %q: want s3://bucket or s3://bucket/prefix", cfg.data)
	}
	s3 := cfg.s3
	s3.Bucket = u.Host
	if prefix := strings.Trim(u.Path, "/"); prefix != "" {
		s3.Prefix = prefix + "/"
	}
	return store.OpenS3(ctx, s3)
}

// newHTTPHandler serves MCP at /mcp, using the server's default notebook,
// and at /mcp/{notebook}, where the URL names the connecting agent's own
// notebook. Both require the bearer token if one is configured; /healthz
// does not.
func newHTTPHandler(cfg config, logger *slog.Logger, newServer func(notebook.NotebookID, *mcp.SchemaCache) *mcp.Server) http.Handler {
	cache := mcp.NewSchemaCache()
	mcpHandler := mcp.NewStreamableHTTPHandler(func(r *http.Request) *mcp.Server {
		nb := cfg.notebook
		if name := r.PathValue("notebook"); name != "" {
			id, err := notebook.ParseNotebookID(name)
			if err != nil {
				return nil // answered with 400 Bad Request
			}
			nb = id
		}
		return newServer(nb, cache)
	}, &mcp.StreamableHTTPOptions{Logger: logger, SessionTimeout: 30 * time.Minute})

	protected := bearer(cfg.token, mcpHandler)
	mux := http.NewServeMux()
	mux.Handle("/mcp", protected)
	mux.Handle("/mcp/{notebook}", protected)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintln(w, "ok")
	})
	return mux
}

// serveHTTP serves until ctx is cancelled, then shuts down gracefully.
func serveHTTP(ctx context.Context, cfg config, logger *slog.Logger, newServer func(notebook.NotebookID, *mcp.SchemaCache) *mcp.Server) error {
	ln, err := net.Listen("tcp", cfg.http)
	if err != nil {
		return fmt.Errorf("listen on %q: %w", cfg.http, err)
	}
	return serveOn(ctx, ln, cfg, logger, newServer)
}

// serveOn serves on ln until ctx is cancelled or the listener fails.
func serveOn(ctx context.Context, ln net.Listener, cfg config, logger *slog.Logger, newServer func(notebook.NotebookID, *mcp.SchemaCache) *mcp.Server) error {
	srv := &http.Server{Handler: newHTTPHandler(cfg, logger, newServer), ReadHeaderTimeout: 10 * time.Second}
	logger.Info("serving on http", "addr", ln.Addr().String(), "data", cfg.data, "notebook", cfg.notebook, "auth", cfg.token != "")

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	select {
	case err := <-serveErr:
		return fmt.Errorf("serve http: %w", err)
	case <-ctx.Done():
	}
	// Shutdown gets its own deadline, detached from the cancelled ctx.
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err := srv.Shutdown(shutdownCtx)
	<-serveErr // Serve has returned http.ErrServerClosed
	if errors.Is(err, context.DeadlineExceeded) {
		return srv.Close() // open MCP streams never go idle; cut them
	}
	return err
}

// bearer requires the given token on every request. An empty token disables
// the check, for stdio-like trust on a private network.
func bearer(token string, next http.Handler) http.Handler {
	if token == "" {
		return next
	}
	want := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := []byte(r.Header.Get("Authorization"))
		if subtle.ConstantTimeCompare(got, want) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, "missing or wrong bearer token", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}
