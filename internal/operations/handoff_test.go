package operations

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eeyung1/multi-agent-orchestrator/internal/agentprotocol"
	"github.com/eeyung1/multi-agent-orchestrator/internal/state"
)

func writeLedger(t *testing.T, root, body string) string {
	t.Helper()
	dir := filepath.Join(root, "multi-agent-orchestrator")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "agentmeeting.md")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

const mixedLedger = `# Agent Meeting

## Active Agents

| Agent/session ID | Role | Status | Heartbeat UTC | Feature | Branch/worktree | Claim reference |
| --- | --- | --- | --- | --- | --- | --- |
| sess-1 | backend | WORKING | now | user-auth | agent/user-auth @ .agent-worktrees/user-auth | bootstrap |

## Atomic Claims

| Token | Agent/session ID | Feature | Scope | Claimed UTC |
| --- | --- | --- | --- | --- |
| tok-secret-value | sess-1 | user-auth | internal/auth/ | now |

## Feature Backlog
| # | Feature | Scope | Status | Claimed By | Depends On | Acceptance Criteria | Validation |
|---|---|---|---|---|---|---|---|
| 1 | user-auth | internal/auth/ | COMPLETE | sess-1 | - | auth works | go test ./internal/auth/... |
| 2 | metrics-api | internal/metrics/ | Unclaimed | - | 1 | metrics works | go test ./internal/metrics/... |
`

func hasReview(items []HandoffReview, code string) bool {
	for _, item := range items {
		if item.Code == code {
			return true
		}
	}
	return false
}

func TestHandoffMixedLedgerIsReadOnly(t *testing.T) {
	f := setup(t)
	git(t, f.root, "checkout", "-b", "agent/user-auth")
	if err := os.WriteFile(filepath.Join(f.root, "auth"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, f.root, "add", "auth")
	git(t, f.root, "commit", "-m", "auth work")
	git(t, f.root, "checkout", "main")

	ledger := writeLedger(t, f.root, mixedLedger)
	ledgerBefore, stateBefore := data(t, ledger), data(t, f.path)
	statusBefore := git(t, f.root, "status", "--porcelain")

	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	r, err := Open(f.root, Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	h, err := r.Handoff(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Handoff(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(h.PlannerBacklog) != 2 {
		t.Fatalf("backlog rows: %+v", h.PlannerBacklog)
	}
	if h.PlannerBacklog[0].Integration != "NOT_VERIFIED" {
		t.Fatalf("done row without integration evidence: %+v", h.PlannerBacklog[0])
	}
	if h.PlannerBacklog[1].DerivedState != "BLOCKED" {
		t.Fatalf("dependent row should stay blocked: %+v", h.PlannerBacklog[1])
	}
	if !hasReview(h.ReviewItems, "DONE_ROW_WITHOUT_INTEGRATION") {
		t.Fatalf("missing review item: %+v", h.ReviewItems)
	}
	if len(h.Sessions) != 1 || !h.Sessions[0].HasClaim || h.Sessions[0].Status != "WORKING" {
		t.Fatalf("sessions: %+v", h.Sessions)
	}
	if h.Sources.PlannerBacklog != "PRESENT" || h.Sources.Operational != "PRESENT" || h.Sources.Git != "PRESENT" {
		t.Fatalf("sources: %+v", h.Sources)
	}
	encoded, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "tok-secret-value") {
		t.Fatal("handoff exposed claim material")
	}

	if got := data(t, ledger); string(got) != string(ledgerBefore) {
		t.Fatal("handoff changed the ledger")
	}
	if got := data(t, f.path); string(got) != string(stateBefore) {
		t.Fatal("handoff changed structured state")
	}
	if got := git(t, f.root, "status", "--porcelain"); got != statusBefore {
		t.Fatalf("handoff changed Git state: %q -> %q", statusBefore, got)
	}
}

func TestHandoffAbsentAndMalformedInputs(t *testing.T) {
	f := setup(t)
	r, err := Open(f.root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	h, err := r.Handoff(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if h.Sources.PlannerBacklog != "ABSENT" || h.Sources.Operational != "ABSENT" || len(h.PlannerBacklog) != 0 {
		t.Fatalf("absent ledger: %+v", h.Sources)
	}

	writeLedger(t, f.root, "# Agent Meeting\n\n## Feature Backlog\n| # | Feature | Status |\n|---|---|---|\n| 1 | no-status | Unclaimed |\n| | broken row | Unclaimed |\n")
	h, err = r.Handoff(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if h.Sources.PlannerBacklog != "PRESENT" || len(h.PlannerBacklog) != 1 || len(h.Diagnostics) == 0 {
		t.Fatalf("malformed backlog should be diagnosed, not fatal: rows=%+v diagnostics=%v", h.PlannerBacklog, h.Diagnostics)
	}
}

func TestHandoffWorkingSessionWithoutClaim(t *testing.T) {
	f := setup(t)
	writeLedger(t, f.root, "# Agent Meeting\n\n## Active Agents\n\n| Agent/session ID | Role | Status | Heartbeat UTC | Feature | Branch/worktree | Claim reference |\n| --- | --- | --- | --- | --- | --- | --- |\n| sess-9 | backend | WORKING | now | feature | - | - |\n")
	r, err := Open(f.root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	h, err := r.Handoff(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !hasReview(h.ReviewItems, "SESSION_WITHOUT_CLAIM") {
		t.Fatalf("review items: %+v", h.ReviewItems)
	}
}

func TestHandoffRedactsPrivatePathsAndTokens(t *testing.T) {
	f := setup(t)
	// Seed structured state with an assigned task that has an absolute worktree
	// path and a fictional validation marker in its progress detail.
	fictionalToken := "FICTIONAL_TOKEN_MARKER_12345"
	absolutePath := "/home/eeyung/Projects/private-worktree/auth"
	claimToken := "claim-" + strings.Repeat("a", 32)
	if err := f.store.Update("test", "seed-task", func(s *state.Snapshot) error {
		s.Objectives["o"] = state.Objective{ID: "o", Status: "ACTIVE", AuthorizedBy: "human"}
		now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
		s.AgentRegistry = &state.AgentRegistryState{
			StaleAfterNS:        time.Minute,
			ObservedAt:          now,
			LastGeneration:      1,
			WorkerDispatchCount: 1,
			Sessions: map[agentprotocol.SessionID]state.AgentSession{
				"registry-sess-1": {
					Identity: agentprotocol.Identity{
						ProtocolVersion: agentprotocol.Version4,
						AgentID:         "agent-1",
						SessionID:       "registry-sess-1",
						Metadata:        agentprotocol.Metadata{Provider: "test-provider"},
						Capabilities:    []agentprotocol.Capability{"coding"},
						SupportedRoles:  []agentprotocol.Role{agentprotocol.RoleWorker},
					},
					Generation:        1,
					AssignedRole:      agentprotocol.RoleWorker,
					RoleDecision:      "human",
					Status:            state.AgentBusy,
					EnrolledAt:        now,
					LastSeenAt:        now,
					StateChangedAt:    now,
					AdmissionDecision: "test admission",
					StateReason:       "assigned",
				},
			},
		}
		s.Tasks["o::t"] = state.Task{
			ID:                   "t",
			ObjectiveID:          "o",
			Feature:              "auth",
			Scope:                "internal/auth/",
			Status:               "ASSIGNED",
			Attempt:              1,
			AssignmentGeneration: 1,
			Token:                claimToken,
			SessionID:            "sess-1",
			Branch:               "agent/auth",
			Worktree:             absolutePath,
			Blocker:              "",
			ValidatedHead:        "",
			ValidationEvidence:   "",
			WorkerDispatch: &state.WorkerDispatch{
				AgentID:     "agent-1",
				SessionID:   "registry-sess-1",
				Incarnation: 1,
				Phase:       "ACCEPTED",
				Detail:      fictionalToken + " validation output with secret=sk-live-fake",
				Correlation: agentprotocol.WorkerCorrelation{
					ObjectiveID: "o",
					TaskID:      "t",
					Generation:  1,
					DispatchID:  "dispatch-1",
				},
			},
		}
		s.Claims[claimToken] = state.Claim{
			Token:      claimToken,
			SessionID:  "sess-1",
			Feature:    "auth",
			Scope:      "internal/auth/",
			Generation: 1,
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Seed the Markdown backlog with a fictional token in the Validation
	// column (the audit fixture) and an absolute path in Acceptance.
	ledgerWithMarker := mixedLedger
	if !strings.Contains(ledgerWithMarker, "FICTIONAL_MARKER") {
		ledgerWithMarker += "\n| M | marker | m/ | Blocked | - | None | EY only | token=FICTIONAL_MARKER\n"
	}
	writeLedger(t, f.root, ledgerWithMarker)
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	rh, err := Open(f.root, Options{Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	h, err := rh.Handoff(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// JSON output must not contain the absolute path or fictional token.
	encoded, err := json.Marshal(h)
	if err != nil {
		t.Fatal(err)
	}
	jsonOut := string(encoded)
	if strings.Contains(jsonOut, absolutePath) {
		t.Fatalf("JSON exposed absolute worktree path: %s", jsonOut)
	}
	if strings.Contains(jsonOut, fictionalToken) {
		t.Fatalf("JSON exposed fictional token marker: %s", jsonOut)
	}
	if strings.Contains(jsonOut, "sk-live-fake") {
		t.Fatalf("JSON exposed fictional secret: %s", jsonOut)
	}
	if strings.Contains(jsonOut, "FICTIONAL_MARKER") {
		t.Fatalf("JSON exposed Markdown backlog validation marker: %s", jsonOut)
	}
	if strings.Contains(jsonOut, claimToken) {
		t.Fatalf("JSON exposed claim token: %s", jsonOut)
	}
	// Human output must also be redacted.
	var buf strings.Builder
	if err := WriteHumanHandoff(&buf, h); err != nil {
		t.Fatal(err)
	}
	humanOut := buf.String()
	if strings.Contains(humanOut, absolutePath) {
		t.Fatalf("human output exposed absolute worktree path: %s", humanOut)
	}
	if strings.Contains(humanOut, fictionalToken) {
		t.Fatalf("human output exposed fictional token marker: %s", humanOut)
	}
	if strings.Contains(humanOut, "sk-live-fake") {
		t.Fatalf("human output exposed fictional secret: %s", humanOut)
	}
	if strings.Contains(humanOut, "FICTIONAL_MARKER") {
		t.Fatalf("human output exposed Markdown backlog validation marker: %s", humanOut)
	}
	// Worktree should show as redacted but not empty (assigned state preserved).
	foundTask := false
	for _, task := range h.StructuredTasks {
		if task.Assignment.TaskID == "t" {
			foundTask = true
			if task.Worktree == absolutePath {
				t.Fatal("worktree not redacted")
			}
		}
	}
	if !foundTask {
		t.Fatal("task not found in handoff output")
	}
}

func TestHandoffFindsSessionsAppendedAfterAtomicClaims(t *testing.T) {
	f := setup(t)
	ledger := `# Agent Meeting

## Active Agents

| Agent/session ID | Role | Status | Heartbeat UTC | Feature | Branch/worktree | Claim reference |
| --- | --- | --- | --- | --- | --- | --- |
| sess-2 | backend | WORKING | now | auth | - | tok-1 |

## Atomic Claims

| Token | Agent/session ID | Feature | Scope | Claimed UTC |
| --- | --- | --- | --- | --- |
| tok-1 | sess-2 | auth | internal/auth/ | now |
| sess-3 | backend | WORKING | now | metrics | agent/metrics @ .agent-worktrees/metrics | - |
`

	writeLedger(t, f.root, ledger)
	r, err := Open(f.root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	h, err := r.Handoff(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// The session row appended directly under Atomic Claims is recovered.
	if len(h.Sessions) != 2 {
		t.Fatalf("expected 2 sessions (sess-2 in Active Agents and sess-3 under Atomic Claims), got %d: %+v", len(h.Sessions), h.Sessions)
	}
	byID := map[string]OperationalSession{}
	for _, s := range h.Sessions {
		byID[s.SessionID] = s
	}
	sess2, ok := byID["sess-2"]
	if !ok {
		t.Fatalf("expected sess-2 to be preserved: %+v", h.Sessions)
	}
	if !sess2.HasClaim {
		t.Fatalf("expected claim row tok-1 for sess-2 to be preserved: %+v", sess2)
	}
	sess3, ok := byID["sess-3"]
	if !ok {
		t.Fatalf("expected sess-3 to be recovered: %+v", h.Sessions)
	}
	if sess3.HasClaim {
		t.Fatalf("sess-3 should not inherit another session's claim: %+v", sess3)
	}
	// A legacy placement is diagnosed, not silently dropped.
	foundDiag := false
	for _, d := range h.Diagnostics {
		if strings.Contains(d, "Atomic Claims") {
			foundDiag = true
		}
	}
	if !foundDiag {
		t.Fatalf("expected a diagnostic about the legacy session placement: %v", h.Diagnostics)
	}
}

func TestHandoffBlockedTaskWithoutStructuredMatch(t *testing.T) {
	f := setup(t)
	ledger := `# Agent Meeting

## Active Agents

| Agent/session ID | Role | Status | Heartbeat UTC | Feature | Branch/worktree | Claim reference |
| --- | --- | --- | --- | --- | --- | --- |

## Atomic Claims

| Token | Agent/session ID | Feature | Scope | Claimed UTC |
| --- | --- | --- | --- | --- |

## Feature Backlog

| # | Feature | Scope | Status | Claimed By | Depends On | Acceptance Criteria | Validation |
|---|---|---|---|---|---|---|---|
| 1 | blocked-task | internal/blocked/ | BLOCKED | sess-1 | - | owner input required | go test |
`

	writeLedger(t, f.root, ledger)
	r, err := Open(f.root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	h, err := r.Handoff(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(h.PlannerBacklog) != 1 {
		t.Fatalf("expected 1 backlog row, got %d", len(h.PlannerBacklog))
	}
	if h.PlannerBacklog[0].DerivedState != "BLOCKED" {
		t.Fatalf("blocked task without structured match should derive BLOCKED, got %s", h.PlannerBacklog[0].DerivedState)
	}
}

func TestHandoffNormalizesBacktickDependencies(t *testing.T) {
	f := setup(t)
	bt := "`"
	var b strings.Builder
	b.WriteString("# Agent Meeting\n\n")
	b.WriteString("## Active Agents\n\n")
	b.WriteString("| Agent/session ID | Role | Status | Heartbeat UTC | Feature | Branch/worktree | Claim reference |\n")
	b.WriteString("| --- | --- | --- | --- | --- | --- | --- |\n\n")
	b.WriteString("## Atomic Claims\n\n")
	b.WriteString("| Token | Agent/session ID | Feature | Scope | Claimed UTC |\n")
	b.WriteString("| --- | --- | --- | --- | --- |\n\n")
	b.WriteString("## Feature Backlog\n\n")
	b.WriteString("| # | Feature | Scope | Status | Claimed By | Depends On | Acceptance Criteria | Validation |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|\n")
	b.WriteString("| 1 | auth | internal/auth/ | Unclaimed | - | - | works | go test |\n")
	b.WriteString("| 2 | metrics | internal/metrics/ | Unclaimed | - | ")
	b.WriteString(bt)
	b.WriteString("1")
	b.WriteString(bt)
	b.WriteString(" | works | go test |\n")
	writeLedger(t, f.root, b.String())
	r, err := Open(f.root, Options{})
	if err != nil {
		t.Fatal(err)
	}
	h, err := r.Handoff(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(h.PlannerBacklog) != 2 {
		t.Fatalf("expected 2 backlog rows, got %d", len(h.PlannerBacklog))
	}
	if len(h.PlannerBacklog[1].DependsOn) != 1 || h.PlannerBacklog[1].DependsOn[0] != "1" {
		t.Fatalf("dependency should have backticks stripped, got %v", h.PlannerBacklog[1].DependsOn)
	}
}
