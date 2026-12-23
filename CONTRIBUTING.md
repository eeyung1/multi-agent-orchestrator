# Contributing

## Build and test

```sh
go build ./...
go vet ./...
go test ./...          # full suite, ~4 minutes
make race              # concurrency packages under the race detector
make check             # format, vet, tests
```

`internal/controller` is the slow package. Keep required concurrency, recovery
and validation cases in the normal suite.

## Authority invariants

Changes must preserve these:

1. **One authority.** Only the Go controller decides task ownership,
   assignment, completion and review state. Agents propose and execute.
2. **Untrusted agents.** Agent-provided fields never create state. Validate
   identity, generation and claim at every boundary.
3. **Fencing.** A stale assignment (old generation) is rejected even with an
   apparently valid token.
4. **No second control plane.** Views (`status`, inspections, dashboards) are
   read-only projections. They never write state or grant ownership.
5. **Fail closed.** Ambiguous, absent or unreadable authority refuses rather
   than guesses.
6. **Durable writes.** State publication is atomic with fsync and directory
   sync. Do not trade it for speed.

## Lock order

Structured state (`.orchestrator-state-lock`) before coordination
(`.agent-coordination-lock`) when nesting is unavoidable. Prefer sequential,
non-nested acquisition. Never run Git, validators or network operations while
holding both.

## Data handling

- Keep private data out of worktrees, fixtures, logs, prompts and commits.
- Use synthetic records in tests.
- Never commit credentials, raw ledgers or real session identifiers.
- Redact before display; claim material is never published.

## Pull requests

- One concern per change, with tests.
- Run `make check` and, for concurrency changes, `make race`.
- Fill the PR checklist: does this give an agent authority? Does it change state
  schema? Does it weaken a check?
- A human reviews and merges. No auto-merge.

## Dependencies

The Go runtime has zero third-party dependencies and should stay that way. A new
module needs a written justification, its license, and a security rationale.
