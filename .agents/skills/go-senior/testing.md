# Testing

Test behaviour through the package's exported API, at the level a caller uses it. A refactor that keeps behaviour keeps every test green.

## Table tests

One table per function under test; each row is a named case; the failure message prints input, got and want.

```go
func TestClassify(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"validation", &ValidationError{Field: "title", Reason: "empty"}, "title"},
		{"wrapped not found", fmt.Errorf("get: %w", ErrNotFound), "nf"},
		{"other", errors.New("boom"), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := classify(tt.err); got != tt.want {
				t.Errorf("classify(%v) = %q, want %q", tt.err, got, tt.want)
			}
		})
	}
}
```

Use a table when the cases share one shape. Cases needing different setup or assertions are separate `Test` functions.

## Assertions

Plain `if got != want { t.Errorf(...) }`. `t.Errorf` to keep going and report every mismatch; `t.Fatalf` only when continuing would panic or mislead. Compare structs with `reflect.DeepEqual` or `slices.Equal`/`maps.Equal`; match errors with `errors.Is`, never by string.

## Helpers and fixtures

A helper takes `t`, calls `t.Helper()`, fails the test itself, and registers its own cleanup, so call sites are one line.

```go
func newStore(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "kb.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}
```

`t.Context()` is cancelled when the test ends; `t.TempDir()` is removed automatically. File fixtures live in `testdata/`.

## Real over fake

Run the domain against the real store on a temp database: it is fast, and it tests the SQL. Write a fake only for what cannot run in a test (the network, an external model), as a small hand-written struct implementing the consumer interface, kept in the `_test.go` file that uses it.

## Time

Inject `now func() time.Time` for code that reads the clock. For code that waits (timeouts, tickers, retries), run it in a `synctest` bubble: time is virtual and advances only when every goroutine is blocked.

```go
func TestTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		time.Sleep(31 * time.Second) // virtual: returns immediately
		synctest.Wait()
		if ctx.Err() == nil {
			t.Fatal("context still live after its deadline")
		}
	})
}
```

## Coverage that matters

Each behaviour has a test that goes red when it breaks: the happy path, every error the function documents, and the edges (empty, nil, duplicate, over the limit). Parsers and anything taking untrusted text also get a `Fuzz` function seeded from the table.

Always `go test -race ./...`. A flaky test is a bug in the test or the code; find the shared state or the real-time dependency and remove it.
