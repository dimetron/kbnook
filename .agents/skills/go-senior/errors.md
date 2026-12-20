# Errors

An error message is read by someone who cannot see the code. It names the operation and the subject: `get notebook "nb_42": not found`.

## Three kinds

- **Sentinel**: a condition callers branch on, with no extra data. `var ErrNotFound = errors.New("not found")`. Tested with `errors.Is`.
- **Typed**: a condition callers branch on that carries data. Pointer receiver, tested with `errors.AsType`.
- **Opaque**: everything else. Wrapped with context and passed up; nobody inspects it.

```go
var ErrNotFound = errors.New("not found")

type ValidationError struct{ Field, Reason string }

func (e *ValidationError) Error() string { return e.Field + ": " + e.Reason }

if ve, ok := errors.AsType[*ValidationError](err); ok {
	// ve.Field
}
```

## Wrapping

Add what this function knows and the caller does not: the operation and the identifier. Lowercase, no trailing punctuation, no "failed to" (a chain of them reads as noise).

```go
return "", fmt.Errorf("get notebook %q: %w", id, err)
```

`%w` makes the cause part of your API: callers may match on it. Use `%v` to deliberately hide an implementation detail.

## Translate at the boundary

Each layer speaks its own errors. The store turns driver errors into domain sentinels; the MCP handler turns domain sentinels into messages for the model. `sql.ErrNoRows` stays inside `internal/store`.

```go
err := s.db.QueryRowContext(ctx, `SELECT title FROM notebooks WHERE id = ?`, id).Scan(&title)
if errors.Is(err, sql.ErrNoRows) {
	return "", fmt.Errorf("notebook %q: %w", id, ErrNotFound)
}
if err != nil {
	return "", fmt.Errorf("get notebook %q: %w", id, err)
}
```

## Handle once

Return the error **or** log it. The top of the call stack (the MCP handler, `main`) is where logging happens, with the full wrapped chain.

## Cleanup that can fail

A named return lets a deferred cleanup add its own failure with `errors.Join`.

```go
func (s *Store) inTx(ctx context.Context, fn func(*sql.Tx) error) (err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, tx.Rollback())
		}
	}()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
```

## Panics

`panic` is for programmer errors that make continuing meaningless (an impossible `switch` default, a nil dependency in a constructor). Anything caused by input or the outside world is an `error`.
