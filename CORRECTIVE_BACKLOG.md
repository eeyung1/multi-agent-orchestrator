# Optimization Corrective Round 1 — Foundation and Merge Readiness

## Backlog

| ID | Title | Dependencies | File Ownership | Status |
|----|-------|-------------|----------------|--------|
| CR-01 | Handoff privacy and redaction | None | internal/operations/handoff.go, cli.go, redact.go | Done |
| CR-02 | Handoff reconciliation correctness | CR-01 | internal/operations/handoff.go | Done |
| CR-03 | Session publication integrity | None | internal/activation/activation.go, cmd/orchestrator/main.go | Done |
| CR-04 | Lock hierarchy and recovery (C4) | None | internal/locking/locking.go, internal/locking/locking_test.go | Done |
| CR-05 | State verification, backup and recovery (C5) | None | internal/state/, internal/fsutil/ | Done |
| CR-06 | Permission migration and schema upgrade safety | CR-05 | internal/state/store.go, docs/ | Done |
| CR-07 | MCP authorization and exposure | None | cmd/mcp-server/ | Owner Approval Required |
| CR-08 | Metrics and independent acceptance | None | internal/operations/metrics.go | Done |
| CR-09 | ETA and scheduling accuracy | None | internal/operations/project.go | Done |
| CR-10 | Strict JSON compatibility | None | internal/strictjson/json.go | Done |
| CR-11 | Outstanding engineering standards | None | Multiple | Done |
| CR-12 | Documentation and execution reconciliation | All CRs | OPTIMIZATION_PLAN.md, EXECUTION_MAP.md, HANDOFF.md | Done |

## CR-11 — Outstanding engineering standards (documented)

The audit marked several engineering-standards items "Partial". Most were already
delivered by the six PRs; the remaining gaps are documented here rather than
silently claimed complete. None block the corrective integration.

| Area | Delivered by PRs | Remaining work | Classification |
|------|-----------------|----------------|----------------|
| CI nightly full race (item 2) | Per-PR race subset of 7 concurrency packages, full `go test` with coverage | A nightly job running the **full** `-race` suite on all packages; explicit `go 1.24` minimum-version evidence | Deferred |
| Fuzz + benchmark expansion (item 7) | `FuzzDecode` (strictjson), `FuzzDecodeEnvelope` (agentprotocol), `make fuzz`, decoder benchmarks | Repeatable CI fuzz runs; representative state/scheduler/protocol benchmarks; end-to-end p95 evidence | Deferred |
| Release tooling (item 9) | Makefile (check/fmt/vet/test/race/lint/cover/build/fuzz) | Release builds, binary checksums, release inventory | Deferred |
| Standards / license (item 10) | SECURITY.md, CONTRIBUTING.md, PR template | Owner license decision; issue templates | Owner Approval Required |
| Logging coverage (item 11) | Structured redaction + level control in `internal/agentlog`, agentlog tests | Test all logging output paths end-to-end; extend coverage | Deferred |

## Rules
- Fictional data only in fixtures; no real secrets or paths
- Disposable workspaces for all migration/recovery/concurrency testing
- Do not merge into main; do not delete branches or close PRs
- Do not upgrade ChronicleRAG or existing operational workspaces
- One authoritative status per optimization item in EXECUTION_MAP.md

## 25-item authoritative status matrix

Authoritative status per plan item after corrective round 1. This is the single
source of truth referenced by the deliverables. Classifications: Not Started /
In Progress / Implemented / Awaiting Independent Verification / Verified /
Blocked / Deferred / Owner Approval Required.

| # | Plan item | Status | Rationale / corrective ref |
|---|-----------|--------|---------------------------|
| 1 | Vet keyed Ref literals | Verified | PR #49; audit confirmed, no defect |
| 2 | gofmt + CI checks | Verified | PR #49; audit confirmed |
| 3 | Lock metadata & recovery | Implemented | PR #49 + CR-04 guarded recovery (C4) |
| 4 | Private modes + migration | Implemented | PR #49 + CR-06 MigratePermissions/rollback |
| 5 | Atomic write (fsync) | Verified | PR #49; audit confirmed |
| 6 | Lock order standardization | Implemented | PR #49 + CR-04 lockOrderTracker/CheckOrder |
| 7 | Fuzz & benchmarks | Deferred | Delivered; repeatable CI + representative benchmarks outstanding (CR-11) |
| 8 | Context audit | Implemented | PR batch-2; handoff Git commands still start from background context (residual) |
| 9 | Release tooling | Deferred | Makefile delivered; release builds/checksums/inventory outstanding (CR-11) |
| 10 | Repository standards | Owner Approval Required | SECURITY/CONTRIBUTING/PR template delivered; license decision + issue templates pending |
| 11 | Structured logging + redaction | Deferred | Redacted slog delivered; coverage extension + all output-path tests outstanding (CR-11) |
| 12 | Metrics | Implemented | PR #52 + CR-08 acceptance fix (COMPLETE+APPROVED) |
| 13 | MCP authorization | Owner Approval Required | Read-only facade delivered; gated pending owner security review (CR-07) |
| 14 | Test runtime short mode | Verified | PR batch-2; -short skips controller heavy fixtures |
| 15 | Estimates & ETA | Implemented | PR #54 + CR-09 ETA excludes COMPLETE dependencies |
| 16 | Latency profiling | Verified | PR batch-6 cached strictjson lookup; fuzz clean |
| 17 | Read-only handoff | Implemented | PR #49 + CR-01/CR-02 redaction + parsing fixes |
| 18 | Policy | Not Started | Plan revision/eligibility/integration policy not written |
| 19 | Multi-path ownership | Not Started | Atomic multi-path claims not proven |
| 20 | Resumption | Not Started | Interrupted-work reconciliation not delivered |
| 21 | Independent acceptance | Not Started | Independent validation/rejection/review not demonstrated |
| 22 | Dashboard | Deferred | Awaits reliable 12 & 17 (both now Implemented) |
| 23 | Rewind | Not Started | Requires reliable 19 + accepted revision preservation |
| 24 | Providers | Deferred | Optional, demand-driven |
| 25 | Remote access | Owner Approval Required | Requires owner authority + security review |

Summary: 5 Verified (1, 2, 5, 14, 16), 7 Implemented (3, 4, 6, 8, 12, 15, 17),
5 Deferred (7, 9, 11, 22, 24), 3 Owner Approval Required (10, 13, 25), 5 Not
Started (18, 19, 20, 21, 23). No item is Blocked or In Progress at the end of
this round.
