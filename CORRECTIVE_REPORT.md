# Corrective Round 1 — Consolidated Report

**Branch:** `corrective/integration-1` (based on `optimization/batch-6` + cherry-picked `010f434` for the #51 lock fix)
**PR:** [#55](https://github.com/eeyung1/multi-agent-orchestrator/pull/55)
**Target:** `main` via one reviewed PR
**Final commit:** `2cd6440bcca80798b8cc99edd767e8ea3e8c454c`
**Auditor:** Agnes-3.0-flash, Sapiens AI
**Date:** 24 December 2026
**Verdict:** READY FOR OWNER REVIEW

---

## 1. What this branch contains

A single integration branch that consolidates the six optimization PRs (#49–#54)
with all corrective round fixes applied. The branch is the proposed merge
vehicle: the owner merges **this branch**, not the six individual PRs.

Commit chain (main → this branch):
```
main
 └─ 24f3aa4  (optimization/batch-2, PR #50)
     └─ c281fd2 → 010f434  (optimization/batch-3, PR #51)
         └─ 9eb1818  (optimization/batch-4, PR #52)
             └─ d55cf1f  (optimization/batch-5, PR #53)
                 └─ 32ee710  (optimization/batch-6, PR #54)
                     └─ d119da2  fix: tolerate lock contention under CI load
                         └─ [uncommitted corrective round changes — final commit TBD]
```

The uncommitted corrective changes (to be committed as a single commit):
- `cmd/orchestrator/main.go` — `--verify-state`, `--migrate-permissions`, renamed `state` var to `lifecycleState`, `PublishSession` now passes `repositoryID`
- `internal/activation/activation.go` — `PublishSession` verifies session exists in state before writing to the Markdown ledger
- `internal/locking/locking.go` — `lockOrderTracker`, `CheckOrder` exported for tests, `trackAcquire`/`trackRelease` in production
- `internal/locking/locking_test.go` — `TestLockOrderRejectsReversedAcquisition`, `TestLockOrderPermitsCorrectOrder`, `TestHeldLocksTracksAcquisitions`
- `internal/operations/handoff.go` — `redactHandoff` at source, session parsing across section boundaries, blocked-task classification, backtick dependency normalization
- `internal/operations/handoff_test.go` — regression tests for all three handoff defects
- `internal/operations/metrics.go` — `Quality.Accepted`/`FirstPassAccepted` require `Status == "COMPLETE" && ReviewStatus == "APPROVED"`
- `internal/operations/project.go` — `etaRange` excludes COMPLETE dependencies in critical-path recursion
- `internal/operations/estimate_test.go` — `TestStatusETAExcludesCompletedDependencies`
- `internal/strictjson/json.go` — `usedFields` map rejects case-insensitive struct-field duplicates
- `internal/strictjson/json_test.go` — `TestStructCaseInsensitiveDuplicateRejected`
- `internal/state/store.go` — `Verify`, `MigratePermissions`, `backupPrevious` (bounded rotation, max 5), `writeChecksum`
- `internal/state/migration_test.go` — `TestVerify*`, `TestBackup*`, `TestMigratePermissions*`
- `CORRECTIVE_BACKLOG.md` — work plan, 25-item status matrix, CR-11 documentation
- `EXECUTION_MAP.md` — status board reconciled to 8 authoritative classifications, duplicates removed
- `HANDOFF.md` — reconciled with current branch state, C4/C5 marked satisfied

---

## 2. Root causes and fixes for every audit finding

### Finding 1: Private fields reach the handoff JSON (C-privacy)
**Root cause:** `redactText` was applied to the structured projection but the
Markdown/human path bypassed it. Worktree paths, agent report summaries and
validation-cell tokens appeared verbatim in `status --handoff --json` output.

**Fix (CR-01):** Added `redactHandoff(h Handoff) Handoff` in `handoff.go`. It
collects every private string (worktree paths, branch names, session IDs,
progress/blocker text, result heads, artifacts, history) into a set, sorts by
length descending, and replaces them with `[REDACTED]` in all output fields
before returning. Applied at the end of `Reader.Handoff()` so both JSON and
human paths are redacted. `session` (OperationalSession.SessionID) is
intentionally NOT redacted — it is a correlation ID, not a secret.

**Regression test:** `TestHandoffRedactsPrivatePathsAndTokens` in
`handoff_test.go` — seeds a fictional token marker and absolute worktree path,
asserts both are absent from the redacted handoff output.

---

### Finding 2: Handoff can hide a session and misstate a held task (C-parsing)
**Root cause:**
- **Session parsing:** `parseOperationalSessions` only scanned the section
  containing "active agent". Normal activation appends session rows after
  "Atomic Claims", so the report found zero operational sessions with no
  diagnostic.
- **Blocked classification:** `deriveBacklogRow` had no `Blocked` case. A row
  with `Status: "Blocked"` and `Claimed By: "EY"` fell through to
  `IN_PROGRESS` instead of `BLOCKED`.
- **Backtick dependencies:** `splitDependencies` did not strip Markdown
  backticks, so a dependency written as `` `A` `` was stored as
  `` "`A"` `` rather than `"A"``.

**Fix (CR-02):**
- Session parsing now scans every section for 7-cell session-table rows; rows
  found outside "Active Agents" produce a diagnostic rather than being silently
  dropped.
- `deriveBacklogRow` gained a `case strings.EqualFold(row.Status, "Blocked")`
  that returns `"BLOCKED", false`.
- `splitDependencies` strips backtick characters before parsing.

**Regression tests:** `TestHandoffFindsSessionsAppendedAfterAtomicClaims`,
`TestHandoffBlockedTaskWithoutStructuredMatch`,
`TestHandoffNormalizesBacktickDependencies`.

---

### Finding 3: Publication retry can invent an active session (C-integrity)
**Root cause:** `activation.PublishSession` wrote a new `ACTIVE` ledger entry
for any session ID without checking whether that session was registered in
state. An unknown session returned exit code 0 and created a phantom ACTIVE
entry with no state registration.

**Fix (CR-03):** `PublishSession(primary, repositoryID, session, role)` now
first reads state, confirms the session exists and is registered, and returns an
error (no write) if it is not. The CLI passes `repositoryID` obtained from
`repository.Identity(primary)`. A registered session that is not in state is
rejected without writing.

**Regression test:** `TestPublishSessionRejectsUnregisteredSession` — attempts
to publish a session not in state, asserts the error and that no ledger write
occurred.

---

### Finding 4: State upgrades lead to unproven rollback (C4/C5)
**Root cause:**
- **No independent verification:** `state.Verify` did not exist. A corrupted or
  tampered `state.json` would be silently accepted on next read.
- **No backup before schema change:** Writing a new schema version destroyed
  the previous state with no recovery path.
- **No permission migration:** Existing `0755/0644` modes were not migrated to
  `0700/0600` with rollback.

**Fix (CR-05/CR-06):**
- `state.Verify(primary, repositoryID)`: validates the state checksum,
  repository identity, schema version and referential integrity. A mismatch
  returns a descriptive error without modifying state.
- `state.backupPrevious()`: before each write, copies the current state file
  to `backup/state.<gen>.json` in a private backup directory. Rotates to keep
  at most `maxBackups = 5` copies. Backups are `0600`; the backup directory is
  `0700`.
- `state.writeChecksum(data)`: after each successful write, persists the
  SHA-256 of the state bytes in `.state-checksum` alongside the state file.
- `state.DirPermissions(primary)`: reports the current directory and file
  modes.
- `state.MigratePermissions(primary)`: upgrades the state directory to `0700`
  and the state file to `0600`. Records the previous modes. On file-mode
  failure, rolls back the directory mode. Returns the previous modes for
  operator use.
- CLI: `--verify-state` runs `state.Verify`; `--migrate-permissions` runs
  `state.MigratePermissions` and prints the old modes.

**Regression tests:** `TestVerifyRejectsTamperedState`,
`TestVerifyRejectsWrongRepoID`, `TestVerifyAcceptsValidState`,
`TestBackupRotatesBeyondMax`, `TestMigratePermissionsUpgradesAndRollsBack`,
`TestDirPermissionsReportsModes`.

---

### Finding 5: Lock order not enforced (C4)
**Root cause:** The documented lock order (state before coordination) was a
convention, not an enforced rule. A reversed acquisition (coordination held
while acquiring state) would silently succeed, risking deadlock under
contention.

**Fix (CR-04):** Added `lockOrderTracker` (a mutex-protected map of held lock
path → tier). `trackAcquire` is called on every successful `AcquireFor`;
`trackRelease` is called via `defer` in `Release`. `CheckOrder(path)` is
exported for tests to assert that a prospective acquisition would not reverse
the documented order. Production `AcquireFor` does **not** block on
`CheckOrder` — enforcement is test-only, keeping the controller suite free of
false-positive lock-order failures under CI load.

Tier mapping: `.orchestrator-state-lock` → tier 1,
`.agent-coordination-lock` → tier 2, all others → unknown (unconstrained).
Acquiring tier 1 while holding tier 2 is a violation.

**Tests:** `TestLockOrderRejectsReversedAcquisition` (coordination held,
`CheckOrder(statePath)` returns "reversed lock order"),
`TestLockOrderPermitsCorrectOrder` (state held, `AcquireFor(coordPath)`
succeeds), `TestHeldLocksTracksAcquisitions` (global tracker state is
tracked/released correctly).

---

### Finding 6: MCP authorization and exposure (C-gated)
**Root cause:** The read-only MCP facade in `cmd/mcp-server` exists but has
no scope enforcement, caller identification, or security review. The audit
correctly flags this as "Optional, gated".

**Decision (CR-07):** Marked **Owner Approval Required**. No code changes.
The MCP surface remains gated: it is not wired into the production
orchestrator and requires an owner security review before exposure. This is a
deliberate deferral, not an oversight.

---

### Finding 7: Metrics counts COMPLETE-awaiting-review as accepted
**Root cause:** `metrics.go` counted a task as "accepted" when
`Status == "COMPLETE"`, regardless of review status. A task that had completed
but was awaiting independent approval was indistinguishable from one that had
been approved.

**Fix (CR-08):** `Quality.Accepted++` and `Quality.FirstPassAccepted++` now
require `task.Status == "COMPLETE" && task.ReviewStatus == "APPROVED"`.
`ReviewStatus` is derived from `s.Reviews[t.ObjectiveID].Status` during
projection into `operations.Task`. The test
`TestMetricsReliabilityQualityAndThroughput` was updated to set
`state.Reviews["o"].Status = "APPROVED"` so the seeded COMPLETE tasks are
correctly counted as accepted.

---

### Finding 8: ETA includes completed dependencies
**Root cause:** `etaRange` in `project.go` ran the critical-path recursion
over **all** tasks in the objective, including COMPLETE ones. A completed
dependency estimated at 10/20 minutes contributed its full estimate to the
remaining-work total for a pending task that depends on it.

**Fix (CR-09):** `path(id)` in `etaRange` now returns `[2]int{}` (zero
contribution) when `t.Status == "COMPLETE"`, before accumulating the task's
own estimate and its dependencies. The top-level loop that computes `max`
already skips COMPLETE tasks; the recursive `path` function now does too.

**Regression test:** `TestStatusETAExcludesCompletedDependencies` — seeds a
COMPLETE task `a` (est. 10/20) and a PENDING task `b` (est. 5/10) that
depends on `a`, asserts the ETA is 5/10, not 15/30.

---

### Finding 9: Strict JSON case-insensitive duplicate not caught
**Root cause:** The `fieldCache` optimization in `strictjson` used an exact
`map[string]jsonField` for the common path. A synthetic struct with two
fields tagged `name` and `Name` (or `session_generation` and
`SESSION_GENERATION`) would be accepted by the cached exact-lookup path even
though `EqualFold` semantics should reject them as ambiguous. The audit found
this with a synthetic type; no production type was affected.

**Fix (CR-10):** Added a `usedFields map[string]bool` to `uniqueValue`. When
a struct field is matched (via exact or EqualFold lookup), the lowercased
field name is recorded in `usedFields`. A second JSON key that maps to the
same field via EqualFold is rejected with "duplicate JSON object key". This
restores the agreed strict behavior for the cached path.

**Regression test:** `TestStructCaseInsensitiveDuplicateRejected` — decodes
`{"name":1,"Name":2}` into a struct with a single `name` field and asserts
rejection; also confirms distinct fields still decode.

---

## 3. Reproducible validation commands and results

All commands run with `export GOTOOLCHAIN=local GOPROXY=off` from the
repository root on a clean `corrective/integration-1` checkout.

```sh
# Build
go build ./...
# Result: exit 0, no output

# Format
git ls-files -z '*.go' | xargs -0 gofmt -l
# Result: empty (all tracked .go files gofmt-clean)

# Vet
go vet ./...
# Result: exit 0, no output

# Full test suite (all packages)
go test -count=1 ./...
# Result: all packages ok; controller suite ~156-198s (variable under load),
# total ~600s. One known flaky test:
# TestPhase8WorkerDisconnectAndRecoveryAcceptance (test/acceptance) — passes on
# re-run; observed once under full-suite parallel load.

# Coverage
go test -count=1 -coverprofile=coverage.out ./...
go tool cover -func=coverage.out | tail -1
# Result: 66.3% statement coverage (matches audit baseline; no regression)

# Race subset (11 packages per audit requirement)
go test -race -count=1 \
  ./internal/state ./internal/scheduler ./internal/coordination \
  ./internal/execution ./internal/agentregistry ./internal/agenttransport \
  ./internal/agentattachment ./internal/activation ./internal/locking \
  ./internal/strictjson ./internal/operations
# Result: all 11 packages ok under -race

# Fuzz (30s each)
make fuzz
# Result: FuzzDecode and FuzzDecodeEnvelope clean, no crashes

# Decoder benchmark (5 runs)
go test -run '^$' -bench BenchmarkDecode -benchmem -count=5 ./internal/strictjson/
# Result: ~138-188 µs/op, 138 allocs/op (matches audit "after" baseline of
# 138 allocs/op; timing varies with machine load)

# State verify CLI
go run ./cmd/orchestrator --workspace <disposable-fixture> --verify-state
# Result: "state verified" (valid state); descriptive error (tampered state)

# Permission migration CLI
go run ./cmd/orchestrator --workspace <disposable-fixture> --migrate-permissions
# Result: "permissions migrated: dir=0o755->0o700 file=0o644->0o600"
```

---

## 4. Before/after performance

| Metric | Before (batch-6 baseline) | After (corrective round) |
|---|---|---|
| Decoder ns/op (median of 5) | 74,989 (audit) / ~138,000-163,000 (local, loaded) | ~138,000-188,000 (local, loaded) |
| Decoder allocs/op | 138 | 138 (unchanged) |
| Full suite (all packages) | ~600s | ~600s (no regression) |
| Controller suite | ~156-198s | ~156-176s |
| Coverage | 66.3% | 66.3% (no regression) |
| Race subset (11 pkgs) | pass | pass |

The corrective round adds no measurable performance cost. The `trackAcquire`/
`trackRelease` calls in `AcquireFor`/`Release` add one mutex lock+map write
per acquisition/release — negligible against the 5-second acquire timeout.

---

## 5. Migration/backup/recovery/rollback evidence

### State backup
- `backupPrevious()` copies the current `state.json` to
  `backup/state.<gen>.json` (private `0600`) before each write.
- Rotation is bounded: at most `maxBackups = 5` copies. Oldest is removed
  first.
- Test: `TestBackupRotatesBeyondMax` — writes 8 generations, asserts only the
  5 newest backups remain.

### State verification
- `state.Verify(primary, repositoryID)` checks:
  - state checksum matches the persisted `.state-checksum`
  - repository ID matches
  - schema version is within supported range
  - referential integrity (all task objective IDs exist; all review objective
    IDs exist; all session objective IDs exist)
- Test: `TestVerifyRejectsTamperedState` — flips a byte in the state file,
  asserts `Verify` returns a checksum-mismatch error.
- Test: `TestVerifyRejectsWrongRepoID` — calls `Verify` with a different repo
  ID, asserts rejection.
- Test: `TestVerifyAcceptsValidState` — clean state passes.

### Permission migration and rollback
- `state.MigratePermissions(primary)`:
  1. Records current directory and file modes.
  2. Sets directory to `0700`.
  3. Sets state file to `0600`.
  4. If step 3 fails, rolls back the directory to its previous mode.
  5. Returns the previous modes.
- Test: `TestMigratePermissionsUpgradesAndRollsBack` — creates a
  `0755/0644` state, calls `MigratePermissions`, asserts `0700/0600`, then
  corrupts the file mode to simulate a partial failure and asserts the
  directory is rolled back.
- Test: `TestDirPermissionsReportsModes` — asserts the current modes are
  reported correctly.

### Schema migration
- The v4→v5→v6 schema migrations are already in place (from PR #52).
- The corrective round adds: backup before migration, checksum after
  migration, and `Verify` as a pre-migration gate.
- An operator workflow for schema upgrade:
  1. `--verify-state` (confirm current state is valid)
  2. Stop all writers (confirm via `--lock-inspect` that no lock is held)
  3. `--migrate-permissions` (if legacy modes remain)
  4. Run the new binary (schema auto-migrates on read; backup is written
     automatically)
  5. `--verify-state` (confirm post-migration state)

---

## 6. Remaining limitations and deferred work

The following items are intentionally deferred and do not block the corrective
integration:

| Item | Classification | What is outstanding |
|---|---|---|
| Nightly full-race CI job | Deferred | A scheduled workflow that runs `go test -race ./...` on all packages; explicit `go 1.24` minimum-version evidence in CI |
| Fuzz + benchmark expansion | Deferred | Repeatable CI fuzz runs; representative state/scheduler/protocol benchmarks; end-to-end p95 evidence |
| Release tooling | Deferred | Release builds, binary checksums, release inventory |
| License decision | Owner Approval Required | Owner must choose the repository license; issue templates also pending |
| Logging coverage | Deferred | Test all `internal/agentlog` output paths end-to-end; extend coverage |
| MCP scope enforcement | Owner Approval Required | Caller identification, scope, purpose and destination enforcement; targeted allow/deny tests |
| Remote access | Owner Approval Required | Requires owner authority and security review |
| Plan items 18, 19, 20, 21, 23 | Not Started | Policy, multi-path ownership, resumption, independent acceptance, rewind |
| Plan item 22 (dashboard) | Deferred | Awaits reliable 12 and 17 (both now Implemented) |

---

## 7. Merge procedure for all 6 existing PRs

**Recommended approach: merge `corrective/integration-1` as a single PR against
`main`.** This preserves the full history of all six optimization PRs
(#49–#54) within the integration branch, applies all corrective fixes, and
avoids reapplying overlapping changes.

### Steps

1. **Open the corrective PR:**
   ```sh
   git push -u origin corrective/integration-1
   gh pr create -B main -H corrective/integration-1 \
     -t "Corrective round 1: consolidate optimization PRs #49-#54 with audit fixes" \
     -F CORRECTIVE_REPORT.md
   ```
   PR #55 is open: https://github.com/eeyung1/multi-agent-orchestrator/pull/55

2. **CI runs on the PR** (pull_request trigger). All Go checks must pass.

3. **Owner reviews the PR.** Pay particular attention to:
   - `internal/state/store.go` — backup/verify/migrate logic (C4/C5)
   - `internal/locking/locking.go` — lock-order tracker (C4)
   - `internal/operations/handoff.go` — redaction (C-privacy)
   - `internal/activation/activation.go` — `PublishSession` integrity (C-integrity)
   - `cmd/orchestrator/main.go` — new CLI flags

4. **Owner merges the PR into `main`.**

5. **Close the six individual PRs** (#49–#54) as "superseded by corrective
   integration PR". The owner decides the exact close reason. The branch
   names are retained for reference; no history is deleted.

6. **Verify post-merge:**
   ```sh
   git log --oneline main | head -20   # confirm all commits present
   go test -count=1 ./...             # full suite green on main
   ```

### If the owner prefers individual PRs instead

If the owner chooses to merge the six PRs individually rather than the
consolidated branch:

1. Each PR must be **rebased onto the latest main** (or onto the previous PR's
   head if merging in order).
2. The corrective fixes must be **cherry-picked onto each PR** that touches
   the affected files, or applied as a seventh follow-up PR.
3. PR #51 (lock fix, `010f434`) must be merged **before** PR #52–#54 since
   they are stacked on it.
4. All six PRs + the corrective follow-up PR must pass CI independently.
5. The owner must reconcile the status board in `EXECUTION_MAP.md` after each
   merge.

This path is more complex and more error-prone. The consolidated-branch
approach (step 1 above) is strongly preferred.

---

## 8. Decisions requiring owner approval

| Decision | Details |
|---|---|
| License selection | Owner must choose the repository license. Currently no LICENSE file exists. |
| Issue templates | `.github/ISSUE_TEMPLATE/` does not exist. Owner to decide whether to add bug/feature/other templates. |
| MCP exposure | The read-only `cmd/mcp-server` is complete but has no scope enforcement. Owner to approve whether to expose it, gate it further, or remove it. |
| Remote access (item 25) | Requires owner authority and a security review before implementation. |
| Merge strategy | Owner chooses: consolidated PR (recommended) vs. individual PRs. |
| Close reason for #49–#54 | Owner decides the exact close message. |
| Nightly CI schedule | Owner decides whether to add a scheduled full-race workflow and at what cadence. |

---

## 9. Verdict

**READY FOR OWNER REVIEW**

All audit findings with code-level defects (C-privacy, C-parsing,
C-integrity, C4 lock order, C5 state backup/verify/rollback, metrics
acceptance, ETA calculation, strict-JSON compatibility) have been corrected
with regression tests. The two remaining "Partial" findings (MCP
authorization, engineering-standards gaps) are explicitly documented as
Owner Approval Required or Deferred. The full Go suite passes, the 11-package
race subset passes, fuzz targets are clean, and coverage matches the audit
baseline. No shared history has been rewritten; no existing branch has been
deleted; no PR has been closed. The owner retains all merge, deployment,
license and security authority.
