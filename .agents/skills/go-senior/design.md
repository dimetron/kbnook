# Design

## Package shape

A package is named for what it provides and has one reason to change. Start with one file; split by concept when a file passes a few hundred lines. A new package is justified by a boundary (different dependencies, different rate of change), never by tidiness. Names like `util`, `common`, `helpers`, `models` mean the boundary was not found: put the function beside its only caller.

Import cycles are design feedback: the shared piece belongs in the package both sides already depend on, or the dependency points the wrong way.

## Consumer interfaces

The caller declares the interface, sized to what it calls. The implementation package returns a concrete type and knows nothing about the interface.

```go
// internal/notebook
type Store interface {
	Notebook(ctx context.Context, id NotebookID) (Notebook, error)
	SaveNote(ctx context.Context, n Note) error
}

type Service struct{ store Store }

func NewService(store Store) *Service { return &Service{store: store} }
```

```go
// internal/store
func Open(ctx context.Context, path string) (*DB, error) // *DB satisfies notebook.Store
```

Keep interfaces to one to three methods; a consumer that needs less declares a smaller one.

## Constructors and options

Required dependencies are positional arguments. Optional behaviour with a sensible default is a functional option. Reach for options only when there are optional knobs; a struct with two required fields needs no constructor at all.

```go
type Option func(*config)

type config struct {
	logger *slog.Logger
	now    func() time.Time
}

func WithLogger(l *slog.Logger) Option      { return func(c *config) { c.logger = l } }
func WithClock(now func() time.Time) Option { return func(c *config) { c.now = now } }

func NewService(store Store, opts ...Option) *Service {
	cfg := config{logger: slog.New(slog.DiscardHandler), now: time.Now}
	for _, o := range opts {
		o(&cfg)
	}
	return &Service{store: store, cfg: cfg}
}
```

Injecting `now` and the logger is what makes the service testable without globals.

## Domain types

Give identifiers their own types so the compiler catches a swapped argument: `type NotebookID string`, `type SourceID string`. Validate at the edge (the MCP handler or a `Parse` function) and pass validated types inward, so the domain trusts its inputs.

Closed sets are typed constants with a `String` method and an exhaustive `switch` whose default panics.

## Receivers and values

Pointer receivers for types with identity, mutexes or mutation (`*Service`, `*DB`); value receivers and value passing for small immutable data (`Notebook`, `Note`, `Citation`). One type uses one kind of receiver throughout. Return `nil` slices freely, but JSON output types initialise slices so a client sees `[]`.

## main

`main` parses flags, builds dependencies, and calls `run`; `run` returns an error, so every exit path is testable and deferred cleanup runs.

```go
func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "kbnook:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()

	logger := slog.New(slog.NewJSONHandler(os.Stderr, nil))
	// parse flags with a flag.FlagSet, open the store, build the service and server...

	<-ctx.Done()
	// Shutdown gets its own deadline, detached from the cancelled ctx.
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
```

Configuration is read once in `run` into a struct and passed down; inner packages receive values, never read flags or the environment themselves.
