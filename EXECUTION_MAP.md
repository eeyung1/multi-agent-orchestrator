# Execution Map - Optimization Plan

**Status:** proposed execution guide, not an authority change.
**Purpose:** any agent - human or AI worker - can pick up any item in `OPTIMIZATION_PLAN.md`, do it, verify it and hand it off with the same evidence standard.
**Source of truth:** `OPTIMIZATION_PLAN.md`. If this map and the plan disagree, the plan wins.

---

## 0. Bootstrap - the orchestrator on itself

**Answer to "do we need this first?"** Not for the first three items strictly - any agent with git and Go can do 17, 1 and 2. But for the goal "any agent can execute the plan end to end", yes: dogfooding is the natural execution vehicle, and it should be set up once, deliberately.

**Current facts (checked 23 December 2026):**
- Repo at `920d1ba` on `main`; `OPTIMIZATION_PLAN.md` and `bin/` untracked.
- No `multi-agent-orchestrator/` state directory yet - the workspace is not enrolled.
- Providers: `codex` and `claude` installed; `gemini` not installed.
- One worktree only.
- Go 1.26.8 local; `go.mod` declares 1.24.

**Bootstrap sequence:**
1. Commit `OPTIMIZATION_PLAN.md` and this map; decide `bin/` (gitignore or remove).
2. Run the baseline checks from the plan's evidence section and record the output.
3. Enroll the repository:
   ```sh
   go run ./cmd/orchestrator --workspace . --preflight
   go run ./cmd/orchestrator --workspace . --enroll \
     --enrollment-disposition NATIVE \
     --enrollment-provenance "owner: EY, decision: execute optimization plan"
   ```
4. Start the Planner and configure validators:
   ```sh
   go run ./cmd/planner --workspace . --planner codex --workers codex,claude --max-workers 2
   ```
   Approve only validators that are deterministic: `go build ./...`, `go vet ./...`, `gofmt -l`, `go test ./...`.
5. Exercise it on one trivial task (e.g. the gofmt change from item 2) in a disposable clone first.
6. Keep the review gate on. Nothing merges without the owner.

**Bootstrap rules:**
- Never run it against a workspace containing uncommitted work you care about.
- Workers never edit `state.json` or the coordination ledgers directly.
- The orchestrator may propose changes to its own authority code, but a human reviews them - that is exactly the invariant the project exists to protect.
- Do not start Phase B (shared-write changes) until Phase A has produced the read-only view.

**Bootstrap exit:** `status` shows the objective; one trivial task is completed, validated and reviewed; evidence package inspected.

---

## 1. Dependency graph

```
17 ──► 18 ──► 21 ──► 20
 │       │
 │       └──► (18 enforcement)
 1 ──► 2
 6 ──► 3 ──► 4 ──► 5 ──► 19 ──► 23
 7, 8, 9, 10, 11 ──► 12 ──► 15, 16 ──► 14
                     │
                     └──► 22
 13 (optional), 24, 25 (after 10)
```

Hard edges: `12 → 15, 16` (measure before optimizing), `17 → 18` (view before policy), `19 → 20` (ownership before resume), `12, 17 → 22` (dashboard reads recorded metrics). `1 → 2` is practical: CI's vet gate fails until the literals are fixed.

---

## 2. Per-item protocol (every item, no exceptions)

1. **Claim.** One owner, exact file scope, assignment recorded.
2. **Read.** The item section, `OPTIMIZATION_PLAN.md` guarantees, and every file it references.
3. **Baseline.** Run the focused tests before changing anything; save the output.
4. **Implement** the smallest change that satisfies the proposal.
5. **Verify.** Focused tests, then `go vet`, `gofmt`, `go build`, then the full suite.
6. **Evidence.** Commit with the item ID; record commands, outputs, artifacts, blockers and limitations.
7. **Review.** Human approves. Nothing merges before that.
8. **Close.** Update the status board below on your branch.

**Definition of done:** acceptance criteria met with evidence, full suite green, docs updated, status row updated, no secrets or real private data in fixtures.

---

## 3. Phases

### Phase A - Baseline and visible state (delivery step 1)

| Order | Item | Work | Exit evidence |
|---|---|---|---|
| A1 | 17 | Opt-in read-only handoff/reconciliation report in `internal/operations`, exposed via `cmd/orchestrator`, documented in `docs/operations.md` | Synthetic mixed ledger reports both backlog rows; second run changes nothing; structured-only tests still pass |
| A2 | 1 | Key the six `agentregistry.Ref` literals | `go vet ./...` clean |
| A3 | 2 | gofmt the 18 tracked files; add vet, build, gofmt, race subset and coverage to CI | A race or vet error fails CI; coverage artifact published |

**Gate:** vet, format, build and required tests pass. A planner can explain a mixed workspace without writing to it.
**Do not start Phase B until A1 is merged.**

### Phase B - Protect shared writes (delivery step 2)

Order: **6 → 3 → 4 → 5 → 19**, then 23 later.

| Item | Work | Key files |
|---|---|---|
| 6 | Standardize state-before-coordination lock order; refactor activation; document every writer | `internal/activation`, `internal/coordination`, `internal/scheduler`, `internal/state` |
| 3 | Lock metadata (acquisition ID, host, PID, operation, time), bounded cancellable retries, diagnostics, recovery procedure | `internal/locking` |
| 4 | Private modes: `0700` dirs, `0600` files, migration for existing repos | `internal/state`, `internal/coordination` |
| 5 | One `fsutil.AtomicWrite` with directory fsync | `internal/state`, `internal/coordination`, `cmd/planner` |
| 19 | Explicit multi-path ownership; reserve all paths or none | `internal/coordination`, `internal/scheduler`, `internal/worktree`, `internal/review` |

**Conflict warning:** 3 and 6 both touch locking; 4 and 5 both touch state/coordination. Run them sequentially, not in parallel.
**Gate:** concurrency fixtures under `-race` preserve ownership and durable records across restart.

### Phase C - Repeatable handoffs (delivery step 3)

1. **18 policy** - write the reviewed plan revision, eligibility and integration policy.
2. **21** - supervised completion and independent acceptance.
3. **20** - interrupted handoff and resumption.
4. **18 enforcement** - dispatch and integration.

**Gate:** replay the four-phase graph offline with one interruption and one rejected result; no duplicated work, false completion or unauthorized action.

### Phase D - Measurement (delivery step 4)

Order: **7 → 8 → 9 → 10 → 11 → 12**.

- 7 fuzz + benchmarks, 8 context audit, 9 tooling/release, 10 repository standards, 11 slog with redaction, 12 metrics.
- 12 is the foundation for 15, 16 and 22 - do not shortcut it.

**Gate:** redacted timings and coverage exist; queue, validation, review, pause and execution costs are separable; unknown data is visible as `null`.

### Phase E - Optimize from measurements (delivery step 5)

Order: **16 → 14 → 15**, 13 optional.

- 16 first: latency profile and lock critical sections.
- 14: profile and parallelize controller tests using 16's data.
- 15: ETA only after calibration data from 12.
- 13: only if a real interoperability need appears.

**Gate:** repeatable improvement with unchanged acceptance criteria.

### Phase F - Product surface (delivery step 6)

Order: **22 → 23 → 24 → 25** (each only on demonstrated need).

- 22 dashboard: read-only, localhost, depends on 12 and 17.
- 23 per-turn checkpoints/rewind: depends on 19.
- 24 providers, 25 remote access: after 10's threat model.

---

## 4. File-ownership map (prevents two workers on one package)

| Package/area | Items that touch it |
|---|---|
| `internal/locking` | 3, 6 |
| `internal/state` | 4, 5, 12, 19 |
| `internal/coordination` | 4, 5, 6, 19, 20 |
| `internal/scheduler` | 6, 7, 19 |
| `internal/execution` | 7, 16, 21 |
| `internal/completion`, `internal/review` | 21 |
| `internal/operations`, `cmd/orchestrator` | 17, 12, 22 |
| `internal/agentregistry` | 1 |
| `.github/`, release tooling | 2, 9 |
| Prompt docs (`planner_activation_prompt.md`, `agent_activation_prompt.md`, `setup.md`) | 18 |

Rule: at most one active item per row. Parallel items must have disjoint file sets.

---

## 5. Repeatable verification commands

```sh
export GOTOOLCHAIN=local GOPROXY=off

go build ./...
git ls-files -z '*.go' | xargs -0 gofmt -l
go vet ./...
go test -count=1 ./...

# Race subset (concurrency areas)
go test -race -count=1 ./internal/state ./internal/scheduler \
  ./internal/coordination ./internal/execution \
  ./internal/agentregistry ./internal/agenttransport ./internal/agentattachment
```

Per item, add its focused package tests and the fixture named in its acceptance criteria.

---

## 6. Handoff artifact template

Every item ends with this record (in the result package or commit message):

```
item: <ID and title>
branch/worktree: <...>
commit(s): <sha>
validation:
  - <command> -> <exit code, summary>
acceptance:
  - <criterion> -> <evidence>
blockers: <none | ...>
limitations: <none | ...>
```

---

## 7. Human gates

- Plan approval: once, before Phase A.
- Merge/review: every item.
- Authority, permission or schema changes: explicit owner approval (items 4, 12, 18, 25).
- Remote access or MCP exposure: security review (13, 25).
- Anything touching `internal/state` or `internal/coordination`: mandatory `-race` evidence.

---

## 8. Status board

One authoritative status per item. Classifications: Not Started / In Progress /
Implemented / Awaiting Independent Verification / Verified / Blocked / Deferred /
Owner Approval Required.

| Item | Status | Evidence |
|---|---|---|
| 1 Vet (keyed Ref literals) | Verified | PR #49: keyed `agentregistry.Ref` literals; `go vet ./...` clean; audit confirmed |
| 2 CI (gofmt + checks) | Verified | PR #49: gofmt + CI build/vet/fmt/race-subset/coverage; audit confirmed |
| 3 Lock metadata and recovery | Implemented | PR #49: holder metadata, Recover, CLI, tests; corrective round added guarded recovery evidence (C4) |
| 4 Private modes and migration | Implemented | PR #49: 0700/0600 + tests; corrective round added explicit `MigratePermissions` with rollback and backup (C4/C5) |
| 5 Atomic write with fsync | Verified | PR #49: `fsutil.AtomicWrite` with directory fsync; audit confirmed |
| 6 Lock order standardization | Implemented | PR #49: activation reordered; corrective round added `lockOrderTracker` + exported `CheckOrder` for test enforcement (C4) |
| 7 Fuzz and benchmarks | Deferred | `FuzzDecode`/`FuzzDecodeEnvelope` + decoder benchmarks delivered; full repeatable CI fuzz and representative scheduler/protocol benchmarks outstanding (documented in CORRECTIVE_BACKLOG.md CR-11) |
| 8 Context audit | Implemented | PR batch-2: context review documented; handoff Git commands still start from a background context (residual gap) |
| 9 Release tooling | Deferred | Makefile (check/fmt/vet/test/race/lint/cover/build/fuzz) delivered; release builds, binary checksums and inventory outstanding |
| 10 Repository standards | Owner Approval Required | SECURITY.md, CONTRIBUTING.md and PR template delivered; owner license decision and issue templates pending |
| 11 Structured logging with redaction | Deferred | Redacted slog handler + `--log-level` delivered; extend coverage and test all output paths outstanding |
| 12 Metrics | Implemented | PR #52: usage capture, v4→v5 migration, latency/reliability/quality/throughput; corrective round fixed acceptance to require COMPLETE + APPROVED (CR-08) |
| 13 MCP authorization | Owner Approval Required | Read-only `cmd/mcp-server` delivered; scope enforcement and security review pending owner decision (CR-07) |
| 14 Test runtime short mode | Verified | PR batch-2: `-short` skips controller heavy fixtures (190s→66s) without dropping required cases |
| 15 Estimates and ETA | Implemented | PR #54: advisory p50/p90 persisted (schema 6), critical-path ETA + open waits; corrective round excludes COMPLETE dependencies from the critical path (CR-09) |
| 16 Latency profiling | Verified | PR batch-6: cached strictjson struct-field lookup (decode median 42.7µs→37.0µs, 153→138 allocs); fuzz 20s clean |
| 17 Read-only handoff | Implemented | PR #49: handoff report + CLI; corrective round redacted private paths/tokens at source and fixed session parsing and blocked-task classification (CR-01/CR-02) |
| 18 Policy | Not Started | Reviewed plan revision, eligibility and integration policy not yet written |
| 19 Multi-path ownership | Not Started | Atomic multi-path claims and scope expansion not yet proven |
| 20 Resumption | Not Started | Reconcile interrupted work and replay without duplicates not yet delivered |
| 21 Independent acceptance | Not Started | Demonstrate independent validation, rejection and review throughout completion not yet delivered |
| 22 Dashboard | Deferred | Read-only dashboard awaits reliable 12 and 17 (both now Implemented) |
| 23 Rewind | Not Started | Per-turn checkpoints/rewind requires reliable 19 and accepted revision preservation |
| 24 Providers | Deferred | Optional, demand-driven |
| 25 Remote access | Owner Approval Required | Requires owner authority and security review |

> Corrective round 1 (this branch): items 3, 4, 6, 12, 15, 17 moved from
> "Done" to "Implemented" because the audit found concrete defects that this
> branch corrects; 13 remains gated. Items 1, 2, 5, 14, 16 are Verified — no
> corrective defect was found. The owner reconciles this board at merge.
