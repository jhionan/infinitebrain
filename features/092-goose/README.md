# T-092 — Versioned SQL migrations with Goose

**Decision, 16 December 2026.** Use [Goose](https://github.com/pressly/goose)
for PostgreSQL migrations. Conversion of the tooling and scripts is pending.

## Why

The Makefile applies Atlas HCL. sqlc reads SQL migrations. The shared test helper
stops at 005, while auth and capture tests also load 006. The SQL history includes
the sessions table, which is absent from HCL. A new worker can therefore build
against a schema that differs from the one it runs.

## Approaches

Atlas could run versioned SQL, retaining schema diff tooling. Goose fits the
existing SQL files and lets the Go tests run the same history as deployment.
The trade-off is that removing Atlas also removes its HCL drift comparison.
Use clean installation and upgrade tests to verify the supported paths.

## Proposed transition

- Preserve the version numbers and forward behavior of 001 through 006. Add
  Goose Up and Down sections and let Goose manage transactions. Keep filenames
  zero-padded so [sqlc reads them in the same order](https://docs.sqlc.dev/en/latest/howto/ddl.html#goose).
- Use the same pinned Goose release and migration directory for local commands,
  integration tests and CI. Remove duplicate filename lists. Retire the HCL
  files and Atlas commands once the SQL path has been verified.
- For a populated database without Goose history, compare the schema with a
  clean reference at the intended version before recording a baseline. Stop on
  differences and reconcile them explicitly. Never replay initial table creation
  against an existing schema or assume that a database is at version 006.
- If parallel work introduces a duplicate migration number, reject it before
  integration and assign a new number to the unpublished migration. Preserve
  migrations that have already shipped.

## Acceptance criteria

- [ ] An empty PostgreSQL 18 instance with pgvector reaches 006. A second Up
      makes no changes.
- [ ] Upgrading a database at 005 preserves seeded rows and creates the 006
      objects. A mismatched existing schema cannot silently acquire a baseline.
- [ ] Down and Up paths pass on disposable databases. Tests account for data
      constraints and pre-existing extensions.
- [ ] A clean checkout can generate sqlc code, build the server and run
      database tests from the same migration history.
