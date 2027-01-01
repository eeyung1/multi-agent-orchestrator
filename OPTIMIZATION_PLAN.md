# Multi-Agent Orchestrator optimization plan

**Approved for implementation · 22 December 2026 · Owner EY · Go baseline `920d1ba`**

The owner approved this plan under the [independent review conditions](#conditions). **Step 1 is open for local implementation.** Begin with item 17. Items 1 and 2 may proceed alongside it where ownership is disjoint. Review Step 1 results and reprioritize before opening later steps. Approval does not confer merge, remote publication, deployment or release authority.

Start with a **read-only view of the work handed to the next planner** (17). Show which tasks are approved, claimed, validated, integrated and still awaiting a decision. Today a planner has to reconstruct this by reading Markdown, running Go commands and inspecting Git. Until those stages are distinguishable, cost, throughput and ETA figures would be misleading.

The first implementation should use a disposable repository and leave existing workspaces untouched. Items 1–16 retain their original IDs. Items 17–21 address what we learned operating ChronicleRAG. The [delivery order](#delivery-order) groups them by dependency.

## What the ChronicleRAG runs established

At **12:19 UTC on 22 December**, ChronicleRAG main was at `8a4a9eb`. These are observations during active development, independent of subsequent changes or acceptance decisions.

| Planner or worker action | Evidence and outcome | Change to the plan |
|---|---|---|
| Published a dependency graph for another planner | The 2D.4 handoff listed 18 tasks in four phases. Only A1 and A2 were initially open. At inspection the ledger marked all five A rows Done. B4 still has an external input gate. | Preserve the difference between approval, dispatch, integration and an external prerequisite. Validate a graph before making work available (17, 18). |
| Coordinated parallel workers with isolated worktrees | 15 of the 18 rows list multiple paths. During 2D.3 the historical parser worker paused, released and reacquired its scope to include two more paths. | Make all paths one ownership decision. A failed extension should leave existing protection intact (19). |
| Resumed work across planner sessions | The 2D.1 handover saved a draft and an untracked test. In 2D.3 the planner resumed a committed handoff and finished the pending Go validation on the same revision. | Separate draft preservation, resumed validation and reassignment. Record who performed each step (20). |
| Reviewed and integrated locally, then independently retested | An independent review reopened three cases on `09df9d8`. All three failed on the earlier implementation and passed at `f9b1adc`. The final offline suite recorded 1,664 passed and 31 skipped in 730.46 s, with 21/21 recovery scenarios matching. | Keep review and regression evidence separate from worker completion. Time the application suite separately from Go tests and interruptions (12, 14, 16, 21). |
| Compared the active backlog, Go registration and Git | The backlog had 117 rows, 98 Done and 19 Blocked. Go status returned zero structured objectives and tasks. Of 120 registrations marked ACTIVE, 102 corresponding session rows showed COMPLETE. Three showed WORKING with no live claim rows observed. | Expose the source of each count and flag disagreements for review. These observations cannot establish worker liveness or authorize cleanup (17). |

**Why the counts diverge.** The prompt workflow uses [Start](internal/workflow/workflow.go), [activation](internal/activation/activation.go) and [completion](internal/completion/completion.go). Go records an ACTIVE registration in structured state and maintains operational sessions and claims in the primary ledger. The planner maintains backlog and integration status. The [operations reader](internal/coordination/observation.go) correlates that ledger with structured tasks. It does not turn backlog rows into scheduled objectives. A zero task count here is accurate for the scheduler and incomplete for the incoming planner.

**Reproduction.** In a fresh local NATIVE fixture, we started one session, added a second path as a separate claim, then completed with a successful validator. Markdown moved from WORKING with two claims to COMPLETE with zero. The registration stayed ACTIVE and `status --json` showed zero tasks both times. No backlog row was created. This reproduced the workflow distinction without modifying the project under review.

**Keep these practices.** Go owns coordination. Workers use isolated branches and worktrees. Planners check the exact change, rerun the agreed tests and record integration before unblocking dependents. The owner keeps decisions reserved for them. The operational controls below turn repeated manual checks into supported behavior.

## Existing guarantees to preserve

- State publication uses a temporary file, `0600`, `fsync`, rename, then directory sync (`internal/state/store.go:299-330`).
- Process-group supervision with `Setpgid`, group `SIGKILL` and `WaitDelay` on Unix (`internal/execution/process_unix.go`), with a Windows counterpart (`process_windows.go`).
- Bounded reads for protocol envelopes, read-only state and attachment handshakes. Direct completion has separate output handling (21).
- Strict JSON checks UTF-8, rejects duplicate keys and unknown fields, and limits depth to 32 (`internal/strictjson`).
- Private Unix socket directory at `0700` and bounded handshake/idle timeouts (`internal/agentattachment/socket_unix.go:36`, `server.go:43-44`).
- Zero third-party Go dependencies (`go.mod`), which keeps the authority code's supply chain small.
- Symlink checks before trusting paths (`internal/state/store.go:431-438`, `internal/review/validation.go:269-273`, `internal/recon/recon.go:179-184`).

## Priority summary

| # | Priority | Item | Effort |
|---|---|---|---|
| 1 | P0 | Make `go vet` clean (unkeyed literals) | S |
| 2 | P0 | Add vet, gofmt, build, race checks and coverage to CI | S |
| 3 | P0 | Test lock behavior and support explicit recovery | M |
| 4 | P0 | Private coordination files on creation and rewrite | S |
| 5 | P1 | Durable writes, state verification and rotating backups | M |
| 6 | P0 | Resolve opposing lock order in activation and recovery | M |
| 7 | P1 | Fuzz + benchmarks for parsers, state and scheduler | M |
| 8 | P2 | Remove avoidable `context.Background()` | S |
| 9 | P2 | Standardize linting, builds and release versions | M |
| 10 | P2 | Document licensing, threat model and contribution rules | S |
| 11 | P2 | Structured logging (`log/slog`) with redaction rules | M |
| 12 | P2 | Agent usage and run metrics (tokens, cost, wall time, exit code) | M |
| 13 | P3 | MCP facade for interoperability with standard AI clients | L |
| 14 | P3 | Profile and parallelize independent controller tests | M |
| 15 | P2 | Planner effort estimation and calibrated ETA | M |
| 16 | P2 | Execution and validation latency reduction | M |
| 17 | P0 | Read-only handoff and reconciliation | M |
| 18 | P0 | Approval, dependencies and integration policy | L |
| 19 | P0 | Atomic multi-path ownership | L |
| 20 | P0 | Interrupted handoffs and resumption | M |
| 21 | P0 | Supervised completion and independent acceptance | L |
| 22 | P2 | Read-only agent dashboard (TUI, then thin web view) | M |
| 23 | P2 | Per-turn checkpoints and rewind | M |
| 24 | P3 | Broaden provider adapters | M |
| 25 | P3 | Optional authenticated remote access | S |

Effort is a rough relative size. P0 means required before expanding unattended execution. See the delivery order for the first change.

## P0 — Planner and worker workflow

### 17. Read-only handoff and reconciliation

- [x] Done

**Dependencies.** First change. Use the current operations reader and synthetic fixtures. No prerequisite code change.

Extend [operations](docs/operations.md) with an opt-in, versioned report for prompt-driven projects. Preserve the current status contract. Show structured tasks, operational sessions, live claims, planner backlog rows and Git evidence in separate fields. Distinguish absent, unreadable and empty inputs. Use bounded reads, redact private fields and flag inconsistent observations during concurrent updates.

- Parse a named backlog section with or without outer pipes and with escaped cells. Both the [planner template](planner_activation_prompt.md) and actual task-ID-first ledgers must coexist with session and claim rows. Ignore historical prose when computing eligibility.
- Report a working session without a claim, claim without an assignment, handoff missing validation, and a Done row without integration evidence as review items. Keep held, historical and owner-only tasks separate. Show an integration reference only when verified.
- Do not infer structured generations for legacy tasks. Use a stable assignment reference where available and show ambiguous joins as unknown.

**Acceptance.** A synthetic mixed ledger with two dependent tasks and zero scheduled objectives reports both backlog rows. One task remains pending review after completion. The dependent stays blocked. A second run leaves file contents, state generation, claims and Git unchanged. Malformed or changing inputs yield an explicit diagnostic. A structured-only fixture still passes its existing status tests.

### 18. Approval, dependencies and integration policy

- [ ] Not done

**Dependencies.** 18a defines policy after 17 and 19. 18b enforces it after 20.

The [planner prompt](planner_activation_prompt.md) assumes a remote publication pipeline and the [worker prompt](agent_activation_prompt.md) encourages immediate repeat assignment. ChronicleRAG used owner-approved local merges and separate planning-only handoffs. [Start](internal/workflow/workflow.go) takes a caller-supplied feature and scope. It does not evaluate the Markdown dependency graph.

1. Define a reviewed plan revision with stable task IDs, required capabilities, dependencies, external evidence, exact paths, acceptance checks, dispatch authority and integration policy. Route approved work through existing Go admission and scheduling where possible. Markdown remains a human view. Never execute free-form commands copied from a row.
2. Validate unknown or duplicate IDs, cycles, conflicting concurrent scopes and missing prerequisites before dispatch. Recheck the selected revision and eligibility under Go ownership at assignment time. A changed plan needs review of the affected approvals.
3. Support planning-only, authorized local integration and explicitly authorized remote publication. Apply separate permissions for dispatch, merge, publication and release. Update both prompts and [setup](setup.md) together. Remove instructions to hand-edit state generations or publish private ledgers.

**Acceptance.** Replay a fictional 5/5/4/4 graph. Planning-only dispatches nobody. Authorized execution initially offers A1 and A2. A3 waits for both integrations. After A5, B1, C1 and D1 can run independently. Missing artifacts hold B4, B5 and D4 while C and eligible D work continue. Owner-only rows never enter the worker queue. Offline mode makes zero remote calls, even with a configured remote.

### 19. Atomic multi-path ownership

- [ ] Not done

**Dependencies.** Build on 6, 3, 4 and 5. Establish the complete ownership set before 20.

The CLI accepts one scope string. [ClaimScope and scopesOverlap](internal/coordination/coordination.go) compare individual paths. A comma-separated display cell does not express independent Go claims. [CompleteSession](internal/coordination/session.go) already releases all claims for one session together. Preserve that behavior.

**Proposal.** Accept an explicit list of canonical paths for one task, owner, generation and worktree. Keep single-path callers compatible. Share path validation across admission, scheduling, worktree review and completion. Reserve the whole set or none. Allow an approved expansion under the same ownership check. Preserve the prior set on failure. Until supported, record and verify each individual claim before editing any of the required paths.

**Acceptance.** Two simultaneous requests sharing only their second path cannot both win. Cover parent/child paths, unrelated siblings, duplicate paths, a failed expansion, restart, release and a change outside the owned set. On failure the existing worker retains exactly its prior ownership. No partial new assignment survives.

### 20. Interrupted handoffs and resumption

- [ ] Not done

**Dependencies.** Require 19 and 21 so a resumed operation can verify ownership and validation identity.

Keep [structured blocked recovery](internal/coordination/recovery.go) and [recorded validation recovery](internal/review/validated.go). Extend equivalent support to the prompt flow. Do not direct a Markdown-only session to a recovery command requiring a structured task.

| Last durable observation | Next action |
|---|---|
| Dirty worktree or untracked files | Inventory the draft privately, preserve it in place and confirm the old writer has stopped before an authorized transfer. |
| Committed handoff without validation | Verify owner, exact worktree, base, branch, clean HEAD, scope and trusted validation policy. Resume only the missing checks. Record the validating actor separately. |
| Evidence persisted, ledger update interrupted | Reconcile by assignment, revision and validation identity. Retry safely without duplicate acceptance or releasing another session's claims. |
| Validated handoff awaiting integration | Resume planner review. Changed HEAD or validation policy invalidates prior evidence. A changed merge result needs integrated checks. |

**Acceptance.** Interrupt a disposable fixture at each boundary and resume twice. Preserve tracked and untracked changes, avoid duplicate worktrees and duplicate results, reject ownership drift, and require explicit human recovery for reassignment. A stale heartbeat alone grants no permission.

### 21. Supervised completion and independent acceptance

- [ ] Not done

**Dependencies.** Use 19 and the policy definition from 18a. Supply recorded validation to 20 before final policy enforcement.

[Direct completion](internal/completion/completion.go) invokes a validator with `CombinedOutput` and appends arguments and output to the resolution. [Execution](internal/execution/execution.go) already has cancellation, heartbeat and bounded output support. [Structured review](internal/review/validated.go) already checks branch, ancestry, clean output and validated HEAD. Reuse those guarantees in the prompt flow.

- Verify the assigned feature, session, ownership, worktree and commit before and after validation. Use trusted validator IDs, bounded runtime and output, sanitized summaries and separate evidence for each attempt. Keep validation outside write locks.
- Record worker completion, planner review, integrated revision, regression results and owner decision separately. Preserve the worker commit when integration differs. Make a correction link to the failed check and retain the original result.
- Support project-specific test profiles with explicit exclusions, skips and environment prerequisites. A scoped pass cannot satisfy an outstanding integrated check.

**Acceptance.** Exercise cancellation, timeout, oversized output, changed HEAD, failed validation and interrupted evidence publication. No failed case reports success or silently drops ownership. In a regression fixture, a previously green implementation fails an independent case, the correction passes it, and only the reviewed integrated revision unblocks dependent work. Preserve skip counts and reasons.

## P0 and P1 — Correctness, durability and standards

### 1. Make `go vet` clean

- [x] Done

**Dependencies.** Can run alongside 17 in the two agentregistry files. Finish before enabling the vet gate in 2.

**Finding.** `go vet ./...` fails with "struct literal uses unkeyed fields" for `agentregistry.Ref` at `internal/agentregistry/planner.go:109,156,187,217,241` and `planner_test.go:261`.

**Proposal.** Key all six literals with `AgentID`, `SessionID` and `Generation`. The alias points to [state.AgentRef](internal/state/agentref.go). Keep vet enabled.

**Acceptance.** `go vet ./...` exits 0 and CI enforces it.

### 2. Strengthen CI

- [x] Done

**Dependencies.** Coordinate formatting with 17. Enable checks after the keyed literals in 1 and the formatting pass.

**Finding.** `.github/workflows/ci.yml` runs only `go test ./...` for Go. It does not run `go vet`, a format check, an explicit build, the race detector, or coverage.

**Proposal.**
- Format the 18 files currently listed by `gofmt -l` in a separate mechanical change before enforcing a clean format check. Limit the check to tracked Go files.
- Add `go vet ./...` and `go build ./...`.
- Add `go test -race` for the concurrency-heavy packages first (`state`, `scheduler`, `coordination`, `execution`, `agentregistry`, `agenttransport`, `agentattachment`) to keep CI time sane. Run the full `-race` suite nightly.
- Publish a coverage profile as an artifact and a per-package coverage summary in the job log.
- Record the tested Go version in CI and check the supported minimum from `go.mod`. Choose the release toolchain explicitly. A `toolchain` directive alone does not enforce identical local and CI versions.

**Acceptance.** A detected race or vet error fails CI. Coverage is visible for every run.

### 3. Lock hardening

- [x] Done

**Dependencies.** Follow 6 so recovery respects the enforced lock order.

**Finding.** `internal/locking` has no tests. After a crash, lock directories persist. The package deliberately avoids takeover based on age and lacks a supported recovery path. Acquisition also retries a fixed 5ms sleep against a 1s deadline with no holder information.

**Proposal.** Store a private holder record with a unique acquisition ID, host, process identity, operation name and time. Exclude command arguments. Bind release to the same acquisition and make repeated release harmless. Use bounded, cancellable retries with useful diagnostics. Keep compatibility with older metadata-free directories and external ledger writers during migration.

**Acceptance.** Test contention, double release, interruption during metadata publication and changed ownership. A read-only diagnostic must precede any human-authorized recovery. Require stopped writers, verify the same lock instance at recovery, and refuse ambiguous, live or remote holders. Document a manual quiescence procedure for legacy locks. Never take over on elapsed time or PID alone. Unlocking a directory does not transfer a task.

### 4. Permission consistency

- [x] Done

**Dependencies.** Use the writer inventory from 6. Coordinate shared writer changes with 3 and 5.

**Finding.** `state.json` is written `0600`, but its directory is created `0755` (`internal/state/store.go:161`). Coordination files are written `0644` (`internal/coordination/coordination.go:124-137`). The disposable exercise confirmed `0755` for the directory, `0600` for state and `0644` for all three Markdown ledgers.

**Proposal.** Use `0700` for private state/coordination directories and `0600` for all files that can contain session IDs, claim tokens, paths or agent content. Keep `0755` only for intentionally shareable locations. Assert the modes in tests.

**Acceptance.** Check the directory, `state.json` and all three ledgers after activation, a heartbeat, a claim and successful and failed validation. Include existing repositories. Require an explicit migration command for existing repositories. Record prior modes and test rollback for intentionally shared directories. Preserve private modes across replacements.

### 5. Durable writes and state recovery

- [x] Done

**Dependencies.** Use the lock order in 6 and the private file rules in 4. Verify the backup path before migrating existing state.

**Finding.** `internal/state` syncs the parent directory after rename (`store.go:324-330`). `internal/coordination.atomicWrite` returns `os.Rename` directly (`coordination.go:145`) and `cmd/planner/bootstrap.go:196` does the same, so a crash can lose the rename even though the file content was synced.

**Proposal.** Extract one shared helper, e.g. `internal/fsutil.AtomicWrite(path string, data []byte, mode os.FileMode)`, that does temp file + chmod + write + fsync + close + rename + directory fsync. Use it in `state`, `coordination` and `planner/bootstrap`.

**Acceptance.** Exercise both exclusive creation and replacement, preserve the bootstrap no-overwrite rule and handle directory sync errors explicitly on supported systems. Inject failures before and after rename. Reopen and reconcile published data before retrying. Preserve append-only evidence semantics and test partial writes separately.

**State verification and backup (C5).** Extend [read-only state inspection](internal/state/readonly.go) with a proposed `state verify` command. Check schema, repository identity, generation, consistent task and ownership references, and a separately recorded checksum for the same snapshot. Report missing checksum evidence as unverified. A checksum alone cannot prove the current authority is safe to resume.

Keep a bounded rotation of private, verified snapshots. Preserve the last known good copy if writing or verifying a replacement fails. Keep verification read-only. Require a separate operator action with writers stopped for any recovery. Reconcile live claims, generations, worktrees and pending operations before resuming. Never silently restore an older assignment.

**Recovery acceptance.** Use disposable state to test a valid copy, missing evidence, corruption, mismatched repository, interrupted rotation and a stale generation. Demonstrate bounded retention, no writes during verification and recovery without reviving obsolete claims.

### 6. The two-lock hierarchy

- [x] Done

**Dependencies.** Start after the Step 1 review. Establish the order before 3 and any new nested writer.

**Finding.** [Activation](internal/activation/activation.go) holds the coordination lock while registering a session through `store.Update`. [Recovery](internal/coordination/recovery.go) explicitly documents the reverse order. [Scheduler blocking](internal/scheduler/scheduler.go) also enters coordination while holding the state lock. The one-second acquisition timeout bounds waiting. This is a potential contention failure. No production deadlock was established.

**Proposal.** Standardize on state before coordination wherever nesting is necessary. Refactor activation so failure between registration and publication is visible and retryable. Specify the order for every writer, including planner updates. Provide a supported Go ledger writer so separate ad hoc file locks are unnecessary. Never run Git, validators or network operations under both locks.

**Acceptance.** A deterministic concurrency test interleaves activation, blocking and recovery, then restarts after each publication boundary. Prove consistent ownership, no duplicate registration on retry and no lost ledger update. Make the ordering test a required CI check. Demonstrate that reversing the order in a test fixture fails the check even if retries eventually succeed. Document the order and run the cases under the race detector.

### 7. Fuzzing and benchmarks

- [ ] Not done

**Dependencies.** Use the CI checks in 2 and the stabilized state and ownership fixtures from 5 and 19.

**Rationale.** `strictjson` and the protocol envelope decoder are parser code fed by untrusted agents - the highest-value fuzz targets in the repo.

**Proposal.**
- `FuzzDecode` in `internal/strictjson` with a seed corpus of valid and adversarial records (deep nesting, duplicate keys, invalid UTF-8, huge strings, trailing data).
- `FuzzEnvelope` in `internal/agentprotocol`.
- Short fuzz runs in CI (`-fuzztime=30s`), longer runs locally or nightly.
- Benchmarks for state read/write, scheduler acquire, and envelope encode/decode to catch regressions.

**Acceptance.** Fuzz targets run clean for the configured time. Retain discovered failures as regression tests.

---

## P2 - Robustness and standardization

### 8. Context audit

- [x] Done

**Dependencies.** Coordinate with the supervised validation path in 21.

**Finding.** Avoidable `context.Background()` fallbacks appear in `internal/execution/execution.go:80` (only when no context is supplied), `internal/scheduler/worker.go:52` (`WorkerEvent` wraps `WorkerEventContext`), `internal/agentattachment/client.go:127`.

**Proposal.** Keep `WorkerEvent` as a compatibility wrapper but document that new callers must use `WorkerEventContext`. Audit remaining call sites. Where cancellation matters, thread the caller's context. Where a background context is a deliberate root (CLI entry), leave it and comment why.

**Acceptance.** Every remaining `context.Background()` in non-test code is either a documented root or removed.

### 9. Tooling and release standards

- [ ] Not done

**Dependencies.** Extend the checks in 2. Keep a single owner for shared tooling files.

**Proposal.**
- A `Makefile` (or `Taskfile`) with `fmt`, `vet`, `test`, `race`, `lint`, `cover`, `build`.
- A `golangci-lint` config enabling at least `govet`, `staticcheck`, `errcheck`, `ineffassign`, `revive`, `gosec`. Start non-blocking for new linters, blocking for the P0 set.
- Version stamping via `-ldflags "-X main.version=..."` and a `--version` flag on each binary.
- Reproducible release builds (GoReleaser or a small release script), checksums and a dependency inventory from `go version -m`. Generate a separate SBOM if required.
- Keep the Go runtime free of third-party dependencies. Require written justification in CONTRIBUTING for new modules.

**Acceptance.** `make check` runs everything locally. A release produces four binaries with a version and checksums.

### 10. Repository standards

- [ ] Not done

**Dependencies.** Document the policies from 18 and 21. The owner chooses the license.

**Proposal.**
- `LICENSE` (the README mentions open source but no license file was found).
- Use `SECURITY.md` to document the trusted local user, untrusted agent output, Unix socket privacy and limits of worktree isolation.
- Document build, test, Go authority and data handling in `CONTRIBUTING.md`.
- Issue templates and PR checklist noting "does this give an agent authority?"

**Acceptance.** Files exist. The PR checklist is enforced by CI or review.

### 11. Structured logging with redaction

- [ ] Not done

**Dependencies.** Use the redacted view in 17 and the evidence rules in 21 before collecting metrics in 12.

**Finding.** No `log/slog` or `log` usage in non-test code. Output is formatted text in the CLIs.

**Proposal.** Add optional structured decision logs using `log/slog`. Reuse the [operations redaction policy](internal/operations/redact.go) and allowlist fields at every level, including debug. Keep raw prompts, credentials, claim tokens, command arguments, absolute paths and validator output out of shared logs. Apply this at evidence creation as well as display (21). Retain a private channel for necessary ownership data.

**Acceptance.** Synthetic markers never appear in public CLI reports, exported evidence, logs or error paths. Existing operator output contracts remain compatible.

## P2 — Measurement

### 12. Agent usage and run metrics

- [x] Done

**Dependencies.** Use 11 and the lifecycle events in 17, 20 and 21. Establish measurement coverage before 14–16.

**Finding.** `ResultRecord` (`internal/state/store.go:101-114`) stores branch, head SHA, validation, artifacts, blockers and limitations, but no token usage, cost, wall time, exit code or attempt metrics. `Event` (`store.go:125-131`) stores only actor, operation, generation and UTC. The protocol envelope has no usage fields, and there is no structured logging, so an operator cannot answer "how many tokens did this objective cost?" or "which task was slow?".

**Constraint.** Distinguish controller-launched processes, attached agents and prompt-driven sessions. Go can measure validator runtime and exit status when it runs the validator. A prompt worker can start elsewhere, pause for hours and resume under another planner. Elapsed time between ledger entries includes that gap. Worker runtime, provider tokens and actual cost may all be unknown.

**Proposal.**
- Start with stage timestamps and attempt IDs for dispatch, claim, worktree setup, execution, validation, review, integration and explicit pauses. Keep worker, validator and reviewer attribution separate. Deduplicate retries by event identity.
- Collect optional provider-reported usage with provenance. Mark unavailable values `null`. Identify estimated cost with pricing basis, currency and date. Never infer worker cost from wall time.
- Expose versioned, redacted aggregates with coverage counts for each metric. Decide storage after testing a read-only projection. If persistent fields require schema 5, test locked migration from v4, interruption, rollback policy and existing readers first. No schema migration is needed for item 17.

**Budget allocation (refinement).** The purpose of the metrics is to let the controller assign an estimated token budget per task without harming quality.
- Estimate p75–p90 by provider, task type and scope. Begin with generous or uncapped budgets while collecting history.
- Once calibrated, warn near 70%, request a checkpoint near 90% and pause safely at 100% when supported. Never interrupt an edit on a token estimate. Providers reporting only at exit support retrospective accounting.
- Allow reasoned extension requests within approved objective limits and escalate larger overruns to the owner. Track worker, retry and validation costs separately from timeouts.
- A budget stop is BLOCKED with evidence. Track overruns, failures and tokens per accepted task before adjusting thresholds.

**Proposed metrics.** Record missing values as `null` and publish aggregate coverage.

| Group | Metrics |
|---|---|
| Usage/cost | input tokens, output tokens, cached/reasoning tokens (if reported), cost estimate, cost per accepted task |
| Latency | queue wait, execution wall time, validation time, review wait, time-to-first-assignment |
| Reliability | exit code/signal, timeout vs cancel vs crash, attempts/retries, failure class (transient vs deterministic), heartbeat gaps, stale-claim reclaims, reassignment count |
| Quality | validation pass/fail and validator version, first-pass accept rate, review outcome, rounds of CHANGES_REQUESTED, diff size (files/lines) |
| Human load | interventions, approval latency, blockers raised |
| Safety/authority | policy denials, path-scope violations, generation fences rejected, denied tool attempts |
| Throughput | tasks/hour, parallel utilization, queue depth, cost per objective |

Report coverage alongside cost per accepted task. Count each accepted task once and include retry costs. Keep partial figures labeled. Report scoped validation, merged validation and subsequent corrective rounds separately.

**Acceptance.** Managed, attached and prompt fixtures distinguish zero from unknown. Replaying a handoff leaves totals unchanged. One paused assignment reports elapsed time separately from measured work. Budgets remain advisory until usage and acceptance data are reliable.

---

## P3 - Larger directions

### 13. MCP facade

- [ ] Not done

**Dependencies.** Evaluate separately after 17 and 18 if a client needs this interface.

**Rationale.** A read-only adapter could let other AI clients inspect progress while preserving Go authority.

**Proposal.** Map `status`, `inspect_agent`, `inspect_task`, `list_objectives` and `get_result` to the existing operations package. Permit only authenticated, scoped local reads with an approved purpose and destination. Deny writes.

**Acceptance.** A standard MCP client can read status and task details, and every write tool is denied.

### 14. Test-suite runtime

- [x] Done

**Dependencies.** Use the baseline from 2 and timings from 12. Serialize shared test changes with 16.

**Finding.** The original baseline measured ~197 s for `internal/controller`, the slowest package in that run.

**Proposal.** Measure test-level timings on repeated uncached runs and parallelize only independent fixtures. Keep required concurrency, recovery and validation cases in PR CI. Use short runs for the development loop and run the full suite before merge. Use nightly runs for additional stress coverage.

**Acceptance.** Compare the same required cases and outcomes before and after the change. Report median and tail latency, toolchain and runner details. Keep the ChronicleRAG application benchmark separate from controller timings.

---

## P2 addendum - Planning and latency

### 15. Planner effort estimation and calibrated ETA

- [x] Done

**Dependencies.** Require measured stage durations and sample coverage from 12. Show ranges with confidence until calibrated.

**Rationale.** After decomposing a plan, the Planner already knows the files, tests and dependencies involved, so it can attach an effort estimate. Used well, that improves scheduling and attention. Used badly, it becomes a deadline that pressures workers and reviewers into cutting corners.

**Proposal.**
- The planner gives per-task p50 and p90 estimates with a basis and confidence. Estimate completion from the dependency graph, worker limits and competing scopes. Show unresolved owner decisions and missing inputs as open waits.
- The controller uses estimates for ordering, worker count, ETA display with ranges, anomaly detection (a task at 3x its estimate gets attention) and as a prior for token/time leases.
- Estimates are advisory. They never change acceptance criteria, never hard-kill a worker, and never compress human review. Overrun triggers warn, checkpoint, extension request, or human escalation.
- Record estimate errors by task type, provider and scope. Report median absolute error and the share within p90 before applying corrections.
- Begin with wide ranges and no enforcement while collecting history.

**Quality guardrail.** Validation and human review remain the only success criteria. A task that overruns is inspected, not truncated.

**Acceptance.** Status shows an ETA range per objective. The recorded estimate error is reported. No code path changes a task's acceptance or kills it based on an estimate.

### 16. Execution and validation latency reduction

- [x] Done

**Dependencies.** Require stage timings from 12. Coordinate overlapping test changes with 14.

**Finding.** Structured state mutations write a snapshot when the callback reports a change. [UpdateIf](internal/state/store.go) can skip publication. Prompt workflow heartbeats and claims rewrite the operational ledger under a different lock. There is no stage profile proving either is the main delay.

**Proposal.** Benchmark both workflows with the same dependency graph, worker limit and validation policy. Measure lock wait and hold time, worktree setup, execution, validation, human wait and retries. Record cold and warm cache conditions. Optimize the largest measured component first.

- Try bounded parallel validation for independent worktrees. Keep scoped feedback distinct from the mandatory integration suite. Share only appropriate build caches. Do not reuse a dirty worktree or accept cached validation based on tree hash alone.
- Measure progress streaming and repeated deterministic failures. Heartbeats indicate liveness. Retain ownership checks and adequate validation timeouts.
- Consider event logs, compaction or worktree templates only after a measured bottleneck and a separate crash-recovery design. Preserve fsync and generation checks.

**Acceptance.** Compare repeated runs on a fixed fixture. Report per-stage median, tail, sample count, failures and retries. Require identical validated revisions, checks, ownership outcomes and recovery results before accepting a speed change.

## P2/P3 addendum - Product surface

These borrow the parts of a commercial agent cockpit that fit this system, without adopting its model of authority. Item 22 is the dashboard; 23-25 are the small pieces worth taking.

### 22. Read-only agent dashboard

- [ ] Not done

**Rationale.** An operator tracking several agents needs a live view of each agent's work and recorded metrics. `status --json` already provides a machine-readable projection, so the dashboard can be a client of the existing read model rather than a new control plane.

**Proposal.**
- Start with a TUI (terminal-first, SSH-friendly), then a thin web view: `net/http` plus SSE (or server-rendered HTML) over the same versioned JSON contract.
- Data source: the read model from 17 and the metrics from 12. **Depends on 12**: the UI can only display what is recorded, and unavailable values stay `null`, never zero.
- Views: task board by state; per-agent cards (session, assignment generation, heartbeat age, worktree, elapsed, tokens/cost, last validation, last event); queue depth and parallel utilization; cost per objective and per accepted task; alerts (stale claim, circuit breaker, overrun); event timeline; review queue with blockers and limitations.
- Rules: bind localhost by default; no writes; redact before rendering using the operations policy; label stale data with its timestamp; `unknown` is distinct from `0`; SSE event IDs with dedupe on reconnect; paginate the event log.
- Later actions (release claim, approve review) go only through the same Go authority and the same checks - the UI is another caller, never a bypass.

**Acceptance.** With a fixture running two workers, the dashboard shows each assignment's state, heartbeat age, validation and cost without writing state. A synthetic secret marker never appears. Reconnecting mid-stream neither duplicates nor loses events. A stale source is labelled, not shown as live.

### 23. Per-turn checkpoints and rewind

- [ ] Not done

**Rationale.** Task-level worktree isolation is coarse for interactive use. A per-turn checkpoint lets a user inspect or rewind one exchange without losing the accepted result.

**Proposal.**
- After each agent turn, record a hidden Git checkpoint (commit or tree object) in the worktree, keyed to the assignment generation.
- Support per-turn diff inspection and rewind to before a chosen turn. Never cross an assignment boundary.
- Rewind starts a new attempt; the discarded attempt's evidence is retained, never deleted.
- Prune checkpoints after result collection, keeping the accepted revision.

**Acceptance.** Rewind restores the exact tree. Generation checks reject rewinding into another worker's work. The discarded attempt remains in evidence. Pruning is bounded.

### 24. Broaden provider adapters

- [ ] Not done

**Rationale.** The managed integration currently supports Codex, Claude Code and Gemini CLI, plus enrolled protocol clients.

**Proposal.** Add adapters behind the existing provider interface (for example Cursor or ACP-compatible agents when available), each declaring its capabilities explicitly. Provider names stay informational; selection is capability-based. One shared conformance suite covers every adapter.

**Acceptance.** Each adapter passes the shared conformance suite. Unsupported capabilities are declared and refused, never emulated.

### 25. Optional authenticated remote access

- [ ] Not done

**Rationale.** The default is local Unix sockets. Access from another device is a convenience, not a requirement.

**Proposal.** Off by default and explicitly enabled. Prefer an SSH tunnel or TLS with token authentication, scoped read-only access, rate limiting, an audit log and a documented threat model. Do not depend on a public relay in the first version.

**Acceptance.** The default binds localhost only. Enabling requires explicit configuration. Unauthorized requests are denied and logged with redaction. Disabling restores local-only operation.

## Non-goals

- Replacing the native agent protocol with MCP.
- Distributed operation, a hosted service, or consensus.
- OS sandboxing (namespaces, containers) - out of scope, but the threat model in SECURITY.md must say so.
- Rewriting the Python prototype.

## Delivery order

| Step | Work | Exit condition |
|---|---|---|
| 1. Establish a baseline | **17** first. In parallel, isolate keyed literals and formatting, then enable CI checks (1, 2). | A new planner can explain a mixed workspace without changing it. Vet, format, build and required tests pass. |
| 2. Protect shared writes | 6, 3, 4 and 5 including C5 verification and backup, followed by the ownership changes in 19. Coordinate changes touching the same files. | Concurrent starts, scope expansion and interruption fixtures preserve ownership and durable records. |
| 3. Make handoffs repeatable | Split item 18 into policy definition (18a) and enforcement (18b). Run 18a → 21 → 20 → 18b. | Replay the four-phase graph offline with one interruption and one rejected result. No duplicated work, false completion or unauthorized action. |
| 4. Measure real work | 7–11, then 12. Start with redacted timings and coverage. | Separate queue, validation, review, pause and execution costs. Unknown data stays visible. |
| 5. Optimize from measurements | 14–16 after profiling. Evaluate 13 separately if an interoperability need emerges. | A repeatable improvement with unchanged acceptance criteria. |
| 6. Product surface | 22 first, after 12 and 17 exist. Then 23. Evaluate 24 and 25 only on demonstrated need. | The dashboard shows recorded metrics with zero writes, and per-turn rewind preserves every accepted revision. |

### Step 1 implementation approval

| Order | Authorized work | Ownership and evidence |
|---|---|---|
| First | 17 · Read-only handoff report | One owner for `internal/coordination`, `internal/operations`, `cmd/orchestrator` and `docs/operations.md`. Use the checklist below. |
| Parallel | 1 · Key the six literals | Limit edits to `internal/agentregistry/planner.go` and `internal/agentregistry/planner_test.go`. Rerun vet. |
| Coordinated | 2 · Format, then configure CI | Keep formatting in a separate change. The observed list includes `internal/coordination/coordination_test.go`. Have the item 17 owner format it separately or wait for ownership to transfer. Recheck the file list before formatting. Update `.github/workflows/ci.yml` after the baseline is clean. |

**Step 1 exit.** Record the exact revision, read-only fixture results, format check, build, vet, full Go suite, designated race subset and coverage results. Distinguish local results from any later hosted CI run. Keep outstanding failures visible and reassess the later priorities before further dispatch.

### First implementation checklist

1. Build synthetic tests for the two ledger shapes in `internal/coordination` and the existing structured-only view in `internal/operations`. Include a completion followed by a pending review and an owner-held row.
2. Implement only the opt-in read model in those packages and expose it through `cmd/orchestrator`. Document its limits in `docs/operations.md`. No state migration, claim changes, auto-repair or remote operations.
3. Confirm stable output apart from observation time, zero writes and redaction on all paths. Run the focused checks below and the full suite before merging. Keep real project ledgers out of fixtures.

## Evidence and repeatable checks

**Local verification on 22 December 2026.** The inspected binary reported Go 1.26.8, linux/amd64, revision `920d1ba`, matching the source checkout. Build passed. Vet reported the six unkeyed literals in item 1. Formatting listed 18 tracked files. Tests passed in 15 packages. `locking` and `planning` had no test files. The original full-suite pass and ~196.6 s controller timing are historical. This review ran the focused packages below and the disposable workflow exercise, without rerunning the full or race suites.

```sh
export GOTOOLCHAIN=local GOPROXY=off
go build ./...
git ls-files -z '*.go' | xargs -0 gofmt -l
go vet ./...
go test -count=1 ./internal/workflow ./internal/activation ./internal/coordination ./internal/locking ./internal/completion ./internal/state ./internal/operations ./internal/scheduler ./internal/agentregistry ./internal/execution
go test -count=1 ./internal/review ./internal/worktree ./internal/objective ./internal/planning ./internal/strictjson ./internal/agentprotocol ./cmd/orchestrator
```

**Local evidence index.** The ChronicleRAG primary checkout holds private planner records in `multi-agent-orchestrator/`. Consult `coordination.md` for the 2D.1 draft transfer and 2D.3 scope change, `milestone-2d3-reaudit-20261222.md` and `milestone-2d3-closeout-20261222.md` for the corrective comparison, and `milestone-2d4-handoff.md` for the 18-task graph. The snapshot used `agentmeeting.md`, registration counts in `state.json`, Git history and read-only `status --json`. All live counts can change independently of the Git revision. Do not publish raw ledgers or copy operational identifiers into tests.

---

## Independent review - approval with conditions

**Verdict: APPROVED WITH CONDITIONS.** The plan is directionally correct and evidence-grounded. The conditions below do not change its items; they constrain how it is executed.

### What the review found strong

- Every item traces to an observed symptom: `go vet` output, 18 unformatted files, the ~196.6 s controller package, and the measured divergence between backlog rows, Go registrations and live claims.
- The "existing guarantees to preserve" list protects exactly the properties a hardening plan should not disturb: atomic publication with fsync, process-group supervision, strict JSON, private sockets, zero dependencies.
- Items 17-21 address what real operation exposed (unintegrated handoffs, multi-path ownership, interrupted resumption, self-reported completion) and matter more than cosmetic work.
- The quality guardrails are correct: estimates are advisory, a budget stop is BLOCKED with evidence, review is never compressed, and a speed change requires identical validated revisions before acceptance.
- Unknowns are labelled as unknown ("no production deadlock was established", `null` provider cost) rather than guessed. That restraint is what makes the document trustworthy.

### Conditions

**C1. Execute only step 1 of the delivery order first.**
Reason: there are ten P0 items. Starting them together multiplies merge conflicts and makes it impossible to attribute a regression to one change. Step 1 (item 17 plus the mechanical fixes 1 and 2) produces a read-only diagnostic and a clean CI gate, which is the cheapest way to learn whether the rest is worth doing. Re-prioritize after it.

**C2. Assign one owner per overlapping file set.**
Reason: 14 overlaps 16 (both latency), 2 overlaps 9 (both tooling), 3 and 6 are both lock work, and 21 overlaps completion/review. Two workers editing the same package reintroduce exactly the shared-state problem the orchestrator exists to prevent.

**C3. Make inter-item dependencies explicit in each section.**
Reason: 12 must precede 15 and 16, or "optimizations" cannot be validated against a measurement. 17 must precede 18, or policy is designed against a guessed view. 19 must precede 20, or resumption has no ownership model to resume into. The delivery order implies this; the item sections do not state it.

**C4. Item 6 needs an enforceable lock-order check, not only a written convention.**
Reason: a documented order decays the first time someone adds a nested writer. The one-second acquisition timeout masks an ordering bug as retry latency rather than exposing it. A test that interleaves writers, or a static check that fails on a new wrong-order nesting, is what keeps the invariant true.

**C5. Add state backup and verification.**
Reason: `state.json` is the authority. Atomic writes protect against torn writes, but not against disk corruption, a buggy migration or operator error. A `state verify` (schema, checksum, referential consistency) and a rotating backup would close the last single point of failure. Without it, every other item assumes the authority file is intact.

### Smaller notes

- Item 4: the permission change on existing repositories must stay behind an explicit migration command with a rollback path. Reason: old permissions may be intentional for shared directories, and silently changing them can break other local clients.
- Item 15: show an ETA range, not a single number, until calibration data exists. Reason: an uncalibrated single number is read as a promise, and it is the version most likely to be wrong.
- Item 12: keeping the schema-5 decision until a read-only projection has been tested is correct and should not be shortcut.
- Cosmetic: item numbering is not in reading order (item 5 appears after item 6). Harmless, but fix it when the document is next edited.

### Approval statement

The plan is approved for execution under C1-C5. The first change is item 17, as the delivery order states. Nothing in this review authorizes execution or publication beyond what the repository owner grants separately.
