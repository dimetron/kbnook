---
type: ADR
title: Store notebooks as versioned blobs on a filesystem or S3 without a database
description: "The domain reaches persistence through one four-method interface, `notebook.Store`: `Get`, `Put` with a precondition, `Delete` and `List` by prefix, over a flat key space of versioned blobs."
tags: [adr]
status: stable
generated: { by: claude-code/fable-5.2, at: 2026-12-20T18:28:22Z }
adr_status: accepted
---

# Context

The server must run in Docker and keep its data either on a regular filesystem, by default, or in S3. A database would need its own volume, migrations and backups, and would be a second source of truth beside the markdown files that ADR 2 makes the format.

Agents write concurrently: several sessions can append to one note, and several server replicas can share one bucket. Lost updates must be impossible without a lock service. S3 has supported conditional writes on PutObject since 2024 (`If-None-Match: *` and `If-Match: <etag>`), and MinIO supports the same headers.

# Decision

The domain reaches persistence through one four-method interface, `notebook.Store`: `Get`, `Put` with a precondition, `Delete` and `List` by prefix, over a flat key space of versioned blobs. Notes are `bundles/<notebook>/<note-id>.md`; notebook metadata is `notebooks/<notebook>.json`, kept outside the bundle so a bundle directory holds only OKF files.

- `store.FS` is the default. A version is a hash of the content, so an edit made outside the server shows up as a new version. Writes go through a temporary file and a rename. Conditional writes are atomic within one process.
- `store.S3` is selected by `--data s3://bucket/prefix`. A version is the object's ETag and conditional writes use `If-Match` and `If-None-Match`, so any number of replicas can share a bucket.
- Every read-modify-write in the domain (edit, append, log entry, ADR status) reads a version, writes with that version as the precondition and retries a bounded number of times on conflict.
- The S3 client is `github.com/minio/minio-go/v7`: it speaks to AWS S3 and to S3-compatible services, supports the conditional headers and role credentials, and is one module where the AWS SDK is several.
- There is no database and no index on disk. Listing and search read the bundle and keep parsed notes in memory, keyed by version.

# Consequences

- Deployment is one container and one volume or bucket. Backup is copying files.
- Two server processes on the same directory can overwrite each other; run one server per directory, or use S3 when there are several replicas.
- The first search of a notebook fetches every note (eight at a time); later ones fetch only what changed. This is fine for thousands of notes per notebook and is the limit to revisit first.
- The S3 contract is tested against a real service, not a mock: `go test ./internal/store` runs it when `KBNOOK_TEST_S3_BUCKET` is set.
- An S3-compatible service without conditional writes would silently lose the optimistic-concurrency guarantee. The contract test detects this.
