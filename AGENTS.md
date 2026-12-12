# Agent Development Guide

Guidance for AI coding agents working on `f2`.

## Commands

Use the `justfile` recipes (tools are pinned in `tools.mod`):

- **Test:** `just test` (runs with `-race`) or `just test <regex>`
- **Update golden files:** `just update-golden <regex>`
- **Lint:** `just lint` (`golangci-lint run ./...`)
- **Format:** `just fmt` (`gofumpt`, `goimports`, `golines`)
- **Vulnerability check:** `just vulncheck` (`govulncheck ./...`)
- **Build:** `just build`

Always run `just fmt`, `just lint`, and `just test` before finishing a change.

## Project Structure

- `cmd/f2/` — CLI entrypoint
- `app/` — CLI config, flags, and app wiring
- `find/`, `replace/`, `validate/`, `rename/`, `report/` — core renaming pipeline
- `internal/` — internal helpers (not part of the public Go API)
- `f2_test/` — integration and golden test fixtures

## Go Conventions

- Target Go 1.27+ idioms; keep functions small, cohesive, and shallowly nested with early returns.
- Return explicit errors with context (`fmt.Errorf("...: %w", err)`); never swallow errors silently.
- Avoid unnecessary abstractions, global mutable state, or new dependencies when the standard library suffices.
- Write table-driven tests; use `t.Helper()` in helpers and `t.TempDir()` for filesystem tests.
- Keep comments focused on _why_, not _what_, and preserve existing docstrings/comments unrelated to your change.

## Git & Commits

- **No conventional commits** (do not use `feat:`, `fix:`, `chore:`, etc.).
- Write concise, **lowercase** imperative commit messages (e.g., `fix conflict detection for nested renames`).
