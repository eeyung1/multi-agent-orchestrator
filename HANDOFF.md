# Handoff - optimization execution

**Updated:** 24 December 2026
**For:** the next agent continuing `OPTIMIZATION_PLAN.md`
**Authority:** the plan wins over this file. The plan's review conditions (C1-C5) are binding.

> **Corrective round 1** (branch `corrective/integration-1`) resolved the audit
> findings C4/C5 and the handoff, metrics, ETA and strict-JSON defects. Items
> 3, 4, 6, 12, 15 and 17 moved from "done" to "implemented pending
> verification"; C5 (state backup/verification) is now satisfied. The full
> status matrix and root-cause evidence are in `CORRECTIVE_BACKLOG.md`.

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
| 3 | Lock holder metadata, bound release, guarded `Recover`, `--lock-inspect`/`--unlock`; lock-order tracker + `CheckOrder` for tests | PR #49 + corrective round |
| 4 | `0700` authority dirs, `0600` ledgers; `MigratePermissions` with rollback + backup | PR #49 + corrective round |
| 5 | `internal/fsutil.AtomicWrite/AtomicCreate` used by state, coordination, bootstrap | PR #49 |
| 6 | No reverse lock nesting; `--publish-session` retry; lock order documented; `PublishSession` verifies session in state first | PR #49 + corrective round |
| 7 | Fuzz targets (`strictjson`, envelope) + benchmarks | PR #49 |
| 8 | Background contexts audited and documented as deliberate roots | PR #49 |
| 9 | `Makefile`, `golangci-lint` config | PR #49 |
| 10 | `SECURITY.md`, `CONTRIBUTING.md`, PR template. **LICENSE still needs the owner's choice.** | PR #49 |
| 11 | `internal/agentlog` redacting slog handler, `--log-level`, shared `operations.RedactText` | PR #50 |
| 12 | Usage capture, v4→v5 migration, stage metrics; acceptance fixed to require COMPLETE + APPROVED | PR #52 + corrective round |
| 13 | Read-only MCP facade `cmd/mcp-server` (gated; owner security review pending) | PR #50 |
| 14 | Measured controller suite; `-short` split (190s → 66s, full suite unchanged) | PR #50 |
| 15 | Advisory p50/p90 estimates + ETA range; ETA excludes COMPLETE dependencies | PR #54 + corrective round |
| 16 | Cached strictjson struct-field lookup (decode median 42.7µs→37.0µs, 153→138 allocs) | PR #54 |
| 17 | `status --handoff [--json]` read-only reconciliation; redaction at source; session parsing + blocked-task classification fixed | PR #49 + corrective round |

## Partially done

| Item | Done | Left |
|---|---|---|
| 12 | Read-only `metrics [--json]` projection with explicit coverage (`PARTIAL` timings, `UNAVAILABLE`/null usage and cost); `internal/budget` lease logic (percentile estimate, warn/checkpoint/stop, bounded extension); provider usage capture at the execution boundary; locked v4→v5 migration (interruption, rollback, old readers) | Clarify acceptance (COMPLETE+APPROVED only) — fixed in corrective round; provider coverage and migration-recovery evidence in ongoing work |

## Left, in dependency order

1. **15** - planner effort estimates + calibrated ETA (done in PR #54; corrective round fixed ETA to exclude COMPLETE dependencies).
2. **16** - latency reduction (done in PR #54).
3. **18** - approval, dependencies and integration policy (define policy first).
4. **21** - supervised completion and independent acceptance.
5. **20** - interrupted handoffs and resumption (after 19 and 21).
6. **19** - atomic multi-path ownership.
7. **18 enforcement** - dispatch and integration.
8. **22** - read-only dashboard (after 12 and 17; both now done).
9. **23** - per-turn checkpoints and rewind (after 19).
10. **24, 25** - provider adapters, authenticated remote access (optional; 25 after 10's threat model).

## Review conditions (binding, from the plan review)

- **C1:** execute the delivery order, not all P0s at once.
- **C2:** one owner per overlapping file set.
- **C3:** honor inter-item dependencies (12→15/16, 17→18, 19→20).
- **C4:** item 6 needs an enforceable lock-order check, not just a convention. **Satisfied** by `lockOrderTracker` + exported `CheckOrder` in the corrective round.
- **C5:** add state backup and verification (`state verify`/rotating backup). **Satisfied** by `state.Verify`, `MigratePermissions`, `backupPrevious` (bounded rotation) and `writeChecksum` in the corrective round.

## Current workspace facts

- Branches with PRs: `optimization/execution` (#49), `optimization/batch-2` (#50), `optimization/batch-3` (#51), `optimization/batch-4` (#52), `optimization/batch-5` (#53), `optimization/batch-6` (#54), and `corrective/integration-1` (this round).
- All: full Go suite green locally; CI runs the strengthened workflow.
- Local Go 1.26.8; `go.mod` declares `go 1.24`.
- `bin/` is now gitignored.
- The controller package dominates runtime; `-short` skips its slowest `t.Setenv` cases by design.
