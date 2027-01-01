package activation

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eeyung1/multi-agent-orchestrator/internal/repository"
)

func TestActivateBootstrapsAndRegisters(t *testing.T) {
	root := t.TempDir()
	initGit(t, root)

	result, err := Activate(root, "Codex", "backend")
	if err != nil {
		t.Fatal(err)
	}
	if result.State != "ACTIVE" {
		t.Fatalf("state = %q, want ACTIVE", result.State)
	}
	if !strings.HasPrefix(result.SessionID, "Codex-") {
		t.Fatalf("session id = %q", result.SessionID)
	}

	meeting, err := os.ReadFile(filepath.Join(root, coordinationDir, "agentmeeting.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(meeting), result.SessionID) || !strings.Contains(string(meeting), "| backend | ACTIVE |") {
		t.Fatalf("agent registration missing: %s", meeting)
	}
	for _, name := range []string{"coordination.md", "resolution.md", "state.json"} {
		if _, err := os.Stat(filepath.Join(root, coordinationDir, name)); err != nil {
			t.Fatalf("%s not created: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, lockDir)); !os.IsNotExist(err) {
		t.Fatalf("bootstrap lock was not released")
	}
}

func TestActivatePreservesExistingLogs(t *testing.T) {
	root := t.TempDir()
	initGit(t, root)
	coord := filepath.Join(root, coordinationDir)
	if err := os.MkdirAll(coord, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(coord, "resolution.md")
	const history = "# Resolution\n\nexisting history\n"
	if err := os.WriteFile(path, []byte(history), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Activate(root, "Claude", "reviewer"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != history {
		t.Fatalf("existing resolution log changed: %q", got)
	}
}

func TestActivateRefusesExistingBootstrapLock(t *testing.T) {
	root := t.TempDir()
	initGit(t, root)
	if err := os.Mkdir(filepath.Join(root, lockDir), 0o700); err != nil {
		t.Fatal(err)
	}

	if _, err := Activate(root, "Codex", "backend"); err == nil {
		t.Fatal("expected activation to fail while bootstrap lock exists")
	}
}

func initGit(t *testing.T, root string) {
	t.Helper()
	cmd := exec.Command("git", "init", "-b", "main")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
}

func TestActivateRefusesLegacyOperationalStateWithoutStructuredMigration(t *testing.T) {
	root := t.TempDir()
	initGit(t, root)
	coord := filepath.Join(root, coordinationDir)
	if err := os.MkdirAll(coord, 0o755); err != nil {
		t.Fatal(err)
	}
	legacy := "# Agent Meeting\n\n| legacy-session | coding-agent | WORKING | now | feature | branch | token |\n"
	if err := os.WriteFile(filepath.Join(coord, "agentmeeting.md"), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Activate(root, "Codex", "backend"); err == nil {
		t.Fatal("expected activation to fail closed on unmigrated operational state")
	}
}

func TestActivationPendingPublicationIsRetryable(t *testing.T) {
	root := t.TempDir()
	initGit(t, root)
	coord := filepath.Join(root, coordinationDir)
	if err := os.MkdirAll(coord, 0o700); err != nil {
		t.Fatal(err)
	}
	meeting := filepath.Join(coord, "agentmeeting.md")
	// Create the meeting file with a placeholder row and make it read-only so
	// PublishSession cannot append. This blocks publication without holding a
	// lock (which would invert lock order).
	if err := os.WriteFile(meeting, []byte("# Agent Meeting\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	result, err := Activate(root, "Codex", "backend")
	if !errors.Is(err, ErrPublicationPending) || result.SessionID == "" || result.State != "ACTIVE_PENDING_PUBLICATION" {
		t.Fatalf("expected pending publication, got %+v %v", result, err)
	}
	// Restore write permission and retry publication.
	if err := os.Chmod(meeting, 0o600); err != nil {
		t.Fatal(err)
	}
	repositoryID, err := repository.Identity(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := PublishSession(root, repositoryID, result.SessionID, "backend"); err != nil {
		t.Fatal(err)
	}
	meetingData, err := os.ReadFile(meeting)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(meetingData), result.SessionID) != 1 {
		t.Fatalf("publication retry: %s", meetingData)
	}
	if err := PublishSession(root, repositoryID, result.SessionID, "backend"); err != nil {
		t.Fatal(err)
	}
	meetingData, _ = os.ReadFile(meeting)
	if strings.Count(string(meetingData), result.SessionID) != 1 {
		t.Fatal("duplicate session row on idempotent retry")
	}
}

// CR-03: publication retry must reject a registered session whose recorded
// role differs from the requested role, without writing.
func TestPublishSessionRejectsUnregisteredSession(t *testing.T) {
	root := t.TempDir()
	initGit(t, root)
	result, err := Activate(root, "Codex", "worker")
	if err != nil {
		t.Fatal(err)
	}
	repositoryID, err := repository.Identity(root)
	if err != nil {
		t.Fatal(err)
	}
	// Simulate the pending-publication state: the session is registered but
	// its ledger row has not been written. Remove the row so a retry must
	// be performed; the role recorded in state remains "worker".
	meetingPath := filepath.Join(root, coordinationDir, "agentmeeting.md")
	data, err := os.ReadFile(meetingPath)
	if err != nil {
		t.Fatal(err)
	}
	kept := []string{}
	for _, l := range strings.Split(string(data), "\n") {
		if !strings.Contains(l, result.SessionID) {
			kept = append(kept, l)
		}
	}
	if err := os.WriteFile(meetingPath, []byte(strings.Join(kept, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}

	// Refused: unknown session.
	if err := PublishSession(root, repositoryID, "sess-never-registered", "worker"); err == nil {
		t.Fatal("expected unregistered session to be rejected")
	}
	// Refused: mismatched role for a registered session.
	if err := PublishSession(root, repositoryID, result.SessionID, "planner"); err == nil {
		t.Fatal("expected mismatched role to be rejected")
	}
	// No writes occurred for either refusal.
	meeting, err := os.ReadFile(meetingPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(meeting), result.SessionID) {
		t.Fatalf("refused retry wrote a ledger row:\n%s", meeting)
	}
	// Authorized retry with the correct role succeeds.
	if err := PublishSession(root, repositoryID, result.SessionID, "worker"); err != nil {
		t.Fatal(err)
	}
	meeting, _ = os.ReadFile(meetingPath)
	if !strings.Contains(string(meeting), result.SessionID) {
		t.Fatalf("authorized retry did not publish the session row:\n%s", meeting)
	}
}

// CR-03b: a rejected publication retry in a fresh (unenrolled) workspace must
// not initialize, migrate or create authoritative state.
func TestPublishSessionRefusalLeavesUnenrolledWorkspaceUnchanged(t *testing.T) {
	root := t.TempDir()
	initGit(t, root)
	if err := PublishSession(root, "repo:unknown", "sess-x", "worker"); err == nil {
		t.Fatal("expected unregistered session to be rejected")
	}
	if _, err := os.Stat(filepath.Join(root, coordinationDir)); !os.IsNotExist(err) {
		t.Fatalf("coordination dir created by refused retry: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, coordinationDir, "state.json")); !os.IsNotExist(err) {
		t.Fatal("authoritative state created by refused retry")
	}
}

// CR-03a: publication must validate the registered role and lifecycle
// eligibility, and reject a role mismatch without writing.
func TestPublishSessionRejectsMismatchedRole(t *testing.T) {
	root := t.TempDir()
	initGit(t, root)
	result, err := Activate(root, "Codex", "backend")
	if err != nil {
		t.Fatal(err)
	}
	repositoryID, err := repository.Identity(root)
	if err != nil {
		t.Fatal(err)
	}
	// The session is registered as role "backend"; publishing it as "planner"
	// must be refused and must not write a row.
	if err := PublishSession(root, repositoryID, result.SessionID, "planner"); err == nil {
		t.Fatal("expected role mismatch to be rejected")
	}
	meeting, err := os.ReadFile(filepath.Join(root, coordinationDir, "agentmeeting.md"))
	if err != nil {
		t.Fatal(err)
	}
	// The single row written during activation is under role "backend".
	if !strings.Contains(string(meeting), "| backend |") {
		t.Fatalf("expected a row with role backend:\n%s", meeting)
	}
	if strings.Contains(string(meeting), "| planner |") {
		t.Fatalf("a planner row was written despite the role refusal:\n%s", meeting)
	}
	// Idempotent retry with the correct role adds no second row.
	if err := PublishSession(root, repositoryID, result.SessionID, "backend"); err != nil {
		t.Fatal(err)
	}
	meeting, _ = os.ReadFile(filepath.Join(root, coordinationDir, "agentmeeting.md"))
	if strings.Count(string(meeting), result.SessionID) != 1 {
		t.Fatal("duplicate session row on idempotent retry")
	}
}

// CR-02: sessions published by activation must land inside the Active Agents
// section so the handoff parser finds them in order.
func TestPublishSessionWritesRowInsideActiveAgentsSection(t *testing.T) {
	root := t.TempDir()
	initGit(t, root)
	result, err := Activate(root, "Codex", "backend")
	if err != nil {
		t.Fatal(err)
	}
	meeting, err := os.ReadFile(filepath.Join(root, coordinationDir, "agentmeeting.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(meeting)
	lines := strings.Split(text, "\n")
	agentRowIdx, sectionStart := -1, -1
	for i, l := range lines {
		if strings.Contains(l, result.SessionID) && strings.HasPrefix(strings.TrimSpace(l), "|") {
			agentRowIdx = i
		}
		if strings.Contains(l, "Active Agents") {
			sectionStart = i
		}
	}
	if agentRowIdx == -1 || sectionStart == -1 {
		t.Fatalf("agent row or section heading missing:\n%s", text)
	}
	// The row must appear after the "## Active Agents" heading and before the
	// next "## " heading (or end of file).
	nextHeading := len(lines)
	for i := sectionStart + 1; i < len(lines); i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "## ") {
			nextHeading = i
			break
		}
	}
	if agentRowIdx > nextHeading {
		t.Fatalf("session row at line %d is outside the Active Agents section (next heading at %d):\n%s", agentRowIdx+1, nextHeading+1, text)
	}
}
