---
name: go-senior
description: Senior Go engineering bar and patterns for kbnook. Use when writing, refactoring or reviewing Go code - designing a package or API, handling errors, adding goroutines, writing tests.
---

# Go senior

Write the code a senior Go reviewer would approve on first read: boring, explicit, small. `AGENTS.md` holds the project rules; this skill is the judgement and the patterns behind them.

## The bar

Apply every item to every changed line before calling the work done.

- **Clear beats clever.** A reader follows the control flow top to bottom: guard clauses return early, the happy path stays at the left margin.
- **Earn every abstraction.** An interface, generic or option exists because two real callers need it today. One implementation means a concrete type.
- **Small API.** Export the minimum; everything else is lowercase. Each exported symbol has a doc comment starting with its name, stating behaviour, errors returned and goroutine-safety.
- **Useful zero values.** A type works after `var x T` or has a constructor that makes the invalid state unreachable.
- **Every error is handled once**: wrapped and returned, or logged and absorbed, never both. A discarded error carries a comment saying why it is safe.
- **Every goroutine has an owner** that starts it, can stop it through a `context`, and waits for it to finish.
- **Every resource is released** on the line after it is acquired: `defer rows.Close()`, `defer cancel()`, `defer f.Close()`.
- **Modern standard library.** Use what the pinned Go version ships: `slices`, `maps`, `cmp`, `min`/`max`, `for range n`, `errors.Join`, `errors.AsType`, `sync.WaitGroup.Go`, `iter.Seq`, `new(expr)`, `t.Context()`, `testing/synctest`.
- **Tests state behaviour.** A test name and failure message tell the reader what broke without opening the test body.

## Patterns

Read the file for the area you are touching; each holds compiled, idiomatic shapes to copy.

- [`errors.md`](errors.md): sentinels, typed errors, wrapping, translating at boundaries, transactions.
- [`design.md`](design.md): package shape, consumer interfaces, constructors and options, domain types, `main` and graceful shutdown.
- [`concurrency.md`](concurrency.md): bounded fan-out, cancellation, shared state, iterators over streaming data.
- [`testing.md`](testing.md): table tests, helpers, fakes, time, the race detector.

## Review pass

Before finishing, reread the diff as the reviewer and answer each question with a line number or "none":

1. Where can this block forever, and what cancels it?
2. Which error path loses context, or reports the same failure twice?
3. Which exported symbol could be unexported, and which interface could be a concrete type?
4. What does the caller see when the input is empty, nil, huge, or duplicated?
5. Which behaviour has no test that would go red if it broke?

Done when every answer is "none" or fixed, and the gate in `AGENTS.md` passes.
