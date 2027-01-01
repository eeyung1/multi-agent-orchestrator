## What and why

<!-- The change, and the problem it solves. Link the plan item if any. -->

## Verification

- [ ] `go build ./...`
- [ ] `go vet ./...`
- [ ] `go test ./...`
- [ ] `make race` (for concurrency/state/coordination changes)

## Authority checklist

- [ ] Does this give an agent authority, or let a view write state?
- [ ] Does it change the state schema or a migration?
- [ ] Does it weaken a check (validation, permission, fencing, fsync)?
- [ ] Does it add a dependency?
- [ ] Does it include private data, credentials or real session identifiers?

## Evidence

<!-- Commands run, outputs, artifacts, blockers, limitations. A worker's claim of
success is not evidence; the controller-run validation is. -->
