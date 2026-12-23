# Handoff - optimization execution

**Updated:** 23 December 2026
**For:** the next agent continuing `OPTIMIZATION_PLAN.md`
**Authority:** the plan wins over this file. The plan's review conditions (C1-C5) are binding.

## How to work (the protocol)

1. **Pick one item.** Read its section in `OPTIMIZATION_PLAN.md` and its phase in `EXECUTION_MAP.md`.
2. **Branch from the branch that contains its dependencies:** `git switch -c optimization/batch-N`.
3. **Baseline first.** Run the focused tests before changing anything and keep the output.
4. **Implement the smallest complete change.** One item per commit, with tests.
5. **Verify locally:**
   ```sh
   export GOTOOLCHAIN=local GOPROXY=off
   go build ./...
   git ls-files -z '*.go' | xargs -0 gofmt -l
   go vet ./...
   go test -count=1 ./...        # ~4 minutes; -short on the controller is ~66s
   ```
6. **Push and open a PR.** CI runs on pull requests (the workflow triggers on `pull_request` and pushes to `main`, not on plain branch pushes).
   ```sh
   git push -u origin optimization/batch-N
   gh pr create --draft --title "optimization batch N: ..." --body "..."
   gh pr ready <number>
   ```
7. **Never merge.** The owner inspects and merges. Move to the next independent item only after pushing.
8. **Update the status board** in `EXECUTION_MAP.md` on your branch.
9. **Never start two items that touch the same package** (see the file-ownership map in `EXECUTION_MAP.md`).

**Hard rules:** never commit `bin/` (gitignored), never force-push a shared branch (only `--force-with-lease` on your own), never leave the suite red, never mark an item done without its acceptance evidence.

## Done

| Item | Summary | Where |
|---|---|---|
| 1 | Keyed `agentregistry.Ref` literals; `go vet` clean | PR #49 |
| 2 | gofmt + CI: build, format, vet, race subset, coverage | PR #49 |
| 3 | Lock holder metadata, bound release, guarded `Recover`, `--lock-inspect`/`--unlock` | PR #49 |
| 4 | `0700` authority dirs, `0600` ledgers | PR #49 |
| 5 | `internal/fsutil.AtomicWrite/AtomicCreate` used by state, coordination, bootstrap | PR #49 |
| 6 | No reverse lock nesting; `--publish-session` retry; lock order documented | PR #49 |
| 7 | Fuzz targets (`strictjson`, envelope) + benchmarks | PR #49 |
| 8 | Background contexts audited and documented as deliberate roots | PR #49 |
| 9 | `Makefile`, `golangci-lint` config | PR #49 |
| 10 | `SECURITY.md`, `CONTRIBUTING.md`, PR template. **LICENSE still needs the owner's choice.** | PR #49 |
| 11 | `internal/agentlog` redacting slog handler, `--log-level`, shared `operations.RedactText` | PR #50 |
| 13 | Read-only MCP facade `cmd/mcp-server` | PR #50 |
| 14 | Measured controller suite; `-short` split (190s → 66s, full suite unchanged) | PR #50 |
| 17 | `status --handoff [--json]` read-only reconciliation | PR #49 |

## Partially done

| Item | Done | Left |
|---|---|---|
| 12 | Read-only `metrics [--json]` projection with explicit coverage (`PARTIAL` timings, `UNAVAILABLE`/null usage and cost); `internal/budget` lease logic (percentile estimate, warn/checkpoint/stop, bounded extension) | Provider usage capture at the execution boundary; optional persistent fields with a locked v4→v5 migration (interruption, rollback, existing readers); wiring aggregates and leases into the controller; schema-5 decision record |

## Left, in dependency order

1. **12 remainder** - start with the schema-5 usage migration. Suggested shape:
   - Optional `Usage` on `ResultRecord`/`WorkerDispatch` and a versioned envelope field.
   - Parse only usage a provider CLI actually reports; `null` otherwise. Never infer cost from wall time.
   - Migration tests: v4 fixture, interruption mid-migration, rollback policy, old readers.
2. **15** - planner effort estimates + calibrated ETA (only after 12 has data).
3. **16** - latency reduction (profile first; depends on 12).
4. **18** - approval, dependencies and integration policy (define policy first).
5. **21** - supervised completion and independent acceptance.
6. **20** - interrupted handoffs and resumption (after 19 and 21).
7. **19** - atomic multi-path ownership.
8. **18 enforcement** - dispatch and integration.
9. **22** - read-only dashboard (after 12 and 17).
10. **23** - per-turn checkpoints and rewind (after 19).
11. **24, 25** - provider adapters, authenticated remote access (optional; 25 after 10's threat model).

## Review conditions (binding, from the plan review)

- **C1:** execute the delivery order, not all P0s at once.
- **C2:** one owner per overlapping file set.
- **C3:** honor inter-item dependencies (12→15/16, 17→18, 19→20).
- **C4:** item 6 needs an enforceable lock-order check, not just a convention.
- **C5:** add state backup and verification (`state verify`/rotating backup) - still open.

## Current workspace facts

- Branches with PRs: `optimization/execution` (#49), `optimization/batch-2` (#50), `optimization/batch-3` (#51).
- All three: full Go suite green locally; CI runs the strengthened workflow.
- Local Go 1.26.8; `go.mod` declares `go 1.24`.
- `bin/` is now gitignored.
- The controller package dominates runtime; `-short` skips its slowest `t.Setenv` cases by design.
