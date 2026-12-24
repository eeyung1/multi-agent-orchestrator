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

func TestPublishSessionRejectsUnregisteredSession(t *testing.T) {
	root := t.TempDir()
	initGit(t, root)
	if err := PublishSession(root, "repo:test", "sess-never-registered", "backend"); err == nil {
		t.Fatal("expected unregistered session to be rejected")
	}
	_, err := os.ReadFile(filepath.Join(root, coordinationDir, "agentmeeting.md"))
	if err == nil || !os.IsNotExist(err) {
		t.Fatalf("meeting file should not be created for unregistered session, got: %v", err)
	}
}
