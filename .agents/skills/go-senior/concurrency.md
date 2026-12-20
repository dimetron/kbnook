# Concurrency

Start sequential. Add a goroutine when a measurement or a blocking dependency calls for one, and keep the concurrency inside the function that needs it: callers see an ordinary blocking call that takes a `context`.

## Ownership

Whoever starts a goroutine guarantees three things: it can be told to stop (`ctx`), it is waited for (`WaitGroup`), and its failure reaches someone (a returned error). A function returns only after the goroutines it started have finished.

## Bounded fan-out

`sync.WaitGroup.Go` runs and tracks the goroutine; a buffered channel bounds how many run at once; `errors.Join` collects every failure.

```go
func fanout(ctx context.Context, ids []string, work func(context.Context, string) error) error {
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		errs []error
		sem  = make(chan struct{}, 4)
	)
	for _, id := range ids {
		wg.Go(func() {
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			if err := work(ctx, id); err != nil {
				mu.Lock()
				errs = append(errs, fmt.Errorf("%s: %w", id, err))
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return errors.Join(append(errs, ctx.Err())...)
}
```

When the first failure should cancel the rest, `golang.org/x/sync/errgroup` with `SetLimit` is the accepted dependency for it.

## Cancellation

Every blocking operation selects on `ctx.Done()`: channel sends and receives, sleeps (`time.After` inside a `select`), acquiring a semaphore. I/O takes the context directly (`QueryContext`, `http.NewRequestWithContext`). `context.WithTimeout` at the boundary where a deadline is known; `defer cancel()` on the next line.

## Shared state

A mutex guards data, so it sits directly above the fields it protects and the comment names them. Keep the critical section to memory operations: copy what you need, unlock, then do I/O.

```go
type cache struct {
	mu    sync.RWMutex // guards items
	items map[NotebookID]Notebook
}
```

Counters and flags use `sync/atomic` types (`atomic.Int64`, `atomic.Bool`). One-time initialisation uses `sync.OnceValue`.

## Channels

The sender closes; receivers `range`. Unbuffered by default; a buffer size is a number you can justify (a semaphore's limit, a known batch size). A channel carries ownership of work between goroutines; state shared in place takes a mutex.

## Streaming with iterators

Expose large result sets as `iter.Seq2[T, error]` so callers `range` over rows while the store keeps control of the cursor and its cleanup.

```go
func (s *Store) All(ctx context.Context) iter.Seq2[NotebookID, error] {
	return func(yield func(NotebookID, error) bool) {
		rows, err := s.db.QueryContext(ctx, `SELECT id FROM notebooks`)
		if err != nil {
			yield("", err)
			return
		}
		defer rows.Close()
		for rows.Next() {
			var id NotebookID
			if err := rows.Scan(&id); err != nil {
				yield("", err)
				return
			}
			if !yield(id, nil) {
				return
			}
		}
		if err := rows.Err(); err != nil {
			yield("", err)
		}
	}
}
```

## Proof

`go test -race` on a test that actually exercises the concurrent path. Timing-dependent code is tested under `testing/synctest` (see [`testing.md`](testing.md)) so it is deterministic.
