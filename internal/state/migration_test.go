package state

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/eeyung1/multi-agent-orchestrator/internal/agentprotocol"
)

func writeFixture(t *testing.T, path string, snapshot Snapshot) []byte {
	t.Helper()
	b, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestV1MigrationPreservesOwnershipAndDoesNotEnrollAgents(t *testing.T) {
	d := t.TempDir()
	store, err := Open(d, "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Read()
	if err != nil {
		t.Fatal(err)
	}
	s.Authority.Schema = 1
	s.Sessions["legacy-session"] = Session{ID: "legacy-session", Role: "coding", State: "ACTIVE", Generation: 7}
	s.Claims["claim"] = Claim{Token: "claim", SessionID: "legacy-session", Feature: "feature", Scope: "feature", Generation: 8}
	s.Tasks["objective::task"] = Task{ID: "task", ObjectiveID: "objective", Status: "ASSIGNED", AssignmentGeneration: 9, SessionID: "legacy-session", Token: "claim", Branch: "feature", Worktree: "preserved"}
	writeFixture(t, store.path, s)
	if _, err := store.Read(); err == nil {
		t.Fatal("already-open handle accepted a downgraded schema")
	}
	reopened, err := Open(d, "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	after, err := reopened.Read()
	if err != nil {
		t.Fatal(err)
	}
	if after.Authority.Schema != SchemaVersion || after.Authority.Protocol != s.Authority.Protocol || after.Authority.Generation != s.Authority.Generation+1 || after.AgentRegistry != nil {
		t.Fatal("incorrect migration/enrollment")
	}
	if !reflect.DeepEqual(s.Sessions, after.Sessions) || !reflect.DeepEqual(s.Claims, after.Claims) || !reflect.DeepEqual(s.Tasks, after.Tasks) {
		t.Fatal("migration changed ownership")
	}
	if len(after.Events) != len(s.Events)+1 || after.Events[len(after.Events)-1].Operation != "state-schema-migration" {
		t.Fatal("migration was not audited")
	}
	if _, err := Open(d, "repo:test"); err != nil {
		t.Fatal(err)
	}
	again, err := reopened.Read()
	if err != nil || !reflect.DeepEqual(after, again) {
		t.Fatal("migration repeated on reopen")
	}
	info, err := os.Stat(store.path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatal("state permissions are not private")
	}
}

func TestConcurrentV1MigrationRunsOnce(t *testing.T) {
	d := t.TempDir()
	store, err := Open(d, "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Read()
	if err != nil {
		t.Fatal(err)
	}
	s.Authority.Schema = 1
	writeFixture(t, store.path, s)
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	start := make(chan struct{})
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); <-start; _, err := Open(d, "repo:test"); errs <- err }()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	after, err := store.Read()
	if err != nil {
		t.Fatal(err)
	}
	if after.Authority.Generation != s.Authority.Generation+1 || len(after.Events) != len(s.Events)+1 {
		t.Fatal("concurrent migration advanced authority more than once")
	}
}

func TestV2MigrationPreservesRegistryAndAddsNoPlanner(t *testing.T) {
	store, err := Open(t.TempDir(), "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Read()
	if err != nil {
		t.Fatal(err)
	}
	s.Authority.Schema = 2
	// Empty, valid Phase 2 registry is preserved, never silently reconstructed.
	s.AgentRegistry = &AgentRegistryState{StaleAfterNS: time.Minute, ObservedAt: time.Now().UTC(), Sessions: map[agentprotocol.SessionID]AgentSession{}}
	writeFixture(t, store.path, s)
	reopened, err := Open(store.primary, "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	after, err := reopened.Read()
	if err != nil {
		t.Fatal(err)
	}
	if after.Authority.Schema != SchemaVersion || !reflect.DeepEqual(after.AgentRegistry, s.AgentRegistry) || len(after.AgentRegistry.Planners) != 0 {
		t.Fatal("migration changed enrollment or selected Planner")
	}
	if after.Authority.Generation != s.Authority.Generation+1 {
		t.Fatal("migration not audited once")
	}
}

func TestMigrationRejectsUnknownOrAmbiguousDataWithoutOverwrite(t *testing.T) {
	for _, change := range []func(*Snapshot){
		func(s *Snapshot) { s.Authority.Schema = 99 },
		func(s *Snapshot) { s.Authority.Schema = 1; s.Authority.Protocol = "unknown" },
		func(s *Snapshot) { s.Authority.Schema = 1; s.Authority.RepositoryID = "different" },
		func(s *Snapshot) { s.Authority.Schema = 1; s.AgentRegistry = &AgentRegistryState{} },
	} {
		d := t.TempDir()
		store, err := Open(d, "repo:test")
		if err != nil {
			t.Fatal(err)
		}
		s, err := store.Read()
		if err != nil {
			t.Fatal(err)
		}
		change(&s)
		before := writeFixture(t, store.path, s)
		if _, err := Open(d, "repo:test"); err == nil {
			t.Fatal("invalid schema/registry migrated")
		}
		after, err := os.ReadFile(store.path)
		if err != nil || !bytes.Equal(before, after) {
			t.Fatal("invalid state overwritten")
		}
	}
	d := t.TempDir()
	store, err := Open(d, "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Read()
	if err != nil {
		t.Fatal(err)
	}
	s.Authority.Schema = 1
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	data = append(data[:len(data)-1], []byte(`,"future_authority":true}`)...)
	if err := os.WriteFile(store.path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(d, "repo:test"); err == nil {
		t.Fatal("migration discarded unknown fields")
	}
}

func TestConditionalUpdateDoesNotWriteOrAdvanceAuthority(t *testing.T) {
	store, err := Open(t.TempDir(), "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateIf("test", "read-only", func(s *Snapshot) (bool, error) { s.Sessions["discarded"] = Session{ID: "discarded"}; return false, nil }); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(store.path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("conditional read changed durable authority")
	}
}

func TestPublicationFailureRetainsPriorState(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("requires directory write permission enforcement")
	}
	d := t.TempDir()
	store, err := Open(d, "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Dir(store.path), 0500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(filepath.Dir(store.path), 0755)
	err = store.Update("test", "write-fails", func(s *Snapshot) error { s.Sessions["unpublished"] = Session{ID: "unpublished"}; return nil })
	if err == nil {
		t.Fatal("publication failure reported success")
	}
	after, err := os.ReadFile(store.path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("publication failure changed state/generation")
	}
}

func TestV3MigrationPreservesPlannerAndTaskIdentity(t *testing.T) {
	store, err := Open(t.TempDir(), "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	before, err := store.Read()
	if err != nil {
		t.Fatal(err)
	}
	before.Authority.Schema = 3
	now := time.Now().UTC()
	digest := strings.Repeat("a", 64)
	identity := agentprotocol.Identity{ProtocolVersion: agentprotocol.Version3, AgentID: "planning-agent", SessionID: "planner-enrolled", Metadata: agentprotocol.Metadata{Provider: "unknown-runtime"}, Capabilities: []agentprotocol.Capability{"planning"}, SupportedRoles: []agentprotocol.Role{agentprotocol.RolePlanner}}
	binding := PlannerBinding{RunID: "run", BindingID: "binding", AgentID: identity.AgentID, SessionID: identity.SessionID, Generation: 1, Decision: "human selection", Reason: "selected", SelectedAt: now, RequestID: "request", RequestStatus: "COMPLETE", ProposalDigest: digest, AdoptedObjective: "o"}
	before.AgentRegistry = &AgentRegistryState{StaleAfterNS: time.Minute, ObservedAt: now, LastGeneration: 1, Sessions: map[agentprotocol.SessionID]AgentSession{identity.SessionID: {Identity: identity, Generation: 1, AssignedRole: agentprotocol.RolePlanner, RoleDecision: "human selection", Status: AgentReady, EnrolledAt: now, LastSeenAt: now, StateChangedAt: now, AdmissionDecision: "trusted admission", StateReason: "selected"}}, Planners: map[string]PlannerBinding{"run": binding}}
	before.Objectives["o"] = Objective{ID: "o", PlannerEvidence: &PlannerEvidence{Correlation: agentprotocol.PlannerCorrelation{RunID: "run", BindingID: "binding", RequestID: "request"}, ProposalDigest: digest}}
	before.Tasks["o::t"] = Task{ID: "t", ObjectiveID: "o", Status: "ASSIGNED", Attempt: 2, AssignmentGeneration: 17, Token: "private-claim", SessionID: "operational-session", Branch: "agent/t", Worktree: "preserved"}
	writeFixture(t, store.path, before)
	if _, err := store.Read(); err == nil {
		t.Fatal("old schema accepted without explicit Open migration")
	}
	reopened, err := Open(store.primary, "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	after, err := reopened.Read()
	if err != nil {
		t.Fatal(err)
	}
	if after.Authority.Schema != SchemaVersion || !reflect.DeepEqual(before.Tasks, after.Tasks) || !reflect.DeepEqual(before.AgentRegistry, after.AgentRegistry) || !reflect.DeepEqual(before.Objectives, after.Objectives) || after.Tasks["o::t"].WorkerDispatch != nil {
		t.Fatal("migration changed ownership or invented dispatch")
	}
}

func TestV4UsageMigrationIsAdditiveAndIdempotent(t *testing.T) {
	store, err := Open(t.TempDir(), "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	before, err := store.Read()
	if err != nil {
		t.Fatal(err)
	}
	before.Authority.Schema = 4
	before.Tasks["o::t"] = Task{ID: "t", ObjectiveID: "o", Status: "COMPLETE", AssignmentGeneration: 2, ResultID: "o::t::2", Branch: "agent/t", Worktree: "preserved"}
	before.Results["o::t::2"] = ResultRecord{ID: "o::t::2", ObjectiveID: "o", TaskID: "t", AssignmentGeneration: 2, Branch: "agent/t", HeadSHA: "head", Validation: "pass", RecordedUTC: "2026-12-23T10:00:00Z"}
	writeFixture(t, store.path, before)

	reopened, err := Open(store.primary, "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	after, err := reopened.Read()
	if err != nil {
		t.Fatal(err)
	}
	if after.Authority.Schema != SchemaVersion || after.Authority.Generation != before.Authority.Generation+1 {
		t.Fatalf("schema/generation after migration: %d/%d", after.Authority.Schema, after.Authority.Generation)
	}
	if !reflect.DeepEqual(before.Tasks, after.Tasks) || !reflect.DeepEqual(before.Results, after.Results) {
		t.Fatal("additive migration rewrote tasks or results")
	}
	if after.Tasks["o::t"].WorkerDispatch != nil || after.Results["o::t::2"].Usage != nil {
		t.Fatal("migration invented usage or dispatch")
	}
	if len(after.Events) != len(before.Events)+1 || after.Events[len(after.Events)-1].Operation != "state-schema-migration" {
		t.Fatal("migration was not audited once")
	}
	if _, err := Open(store.primary, "repo:test"); err != nil {
		t.Fatal(err)
	}
	again, err := reopened.Read()
	if err != nil || !reflect.DeepEqual(after, again) {
		t.Fatal("migration repeated on reopen")
	}
}

func TestInterruptedV4MigrationLeavesV4IntactAndRetries(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("requires directory write permission enforcement")
	}
	store, err := Open(t.TempDir(), "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	before, err := store.Read()
	if err != nil {
		t.Fatal(err)
	}
	before.Authority.Schema = 4
	writeFixture(t, store.path, before)
	original, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Dir(store.path), 0500); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(store.primary, "repo:test"); err == nil {
		t.Fatal("migration reported success without publishing")
	}
	if err := os.Chmod(filepath.Dir(store.path), 0700); err != nil {
		t.Fatal(err)
	}
	kept, err := os.ReadFile(store.path)
	if err != nil || !bytes.Equal(original, kept) {
		t.Fatal("interrupted migration changed the v4 file")
	}
	// Rollback policy: the untouched v4 file is still readable by a v4 reader.
	if _, err := store.decodeAt(kept, false, 4); err != nil {
		t.Fatalf("v4 reader cannot read the preserved file: %v", err)
	}
	reopened, err := Open(store.primary, "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	after, err := reopened.Read()
	if err != nil {
		t.Fatal(err)
	}
	if after.Authority.Schema != SchemaVersion || after.Authority.Generation != before.Authority.Generation+1 {
		t.Fatal("retry did not migrate exactly once")
	}
}

func TestOlderReaderRejectsNewerSchema(t *testing.T) {
	store, err := Open(t.TempDir(), "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	s, err := store.Read()
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.decodeAt(data, false, 4); err == nil {
		t.Fatal("a schema-4 reader accepted schema 5")
	}
	if _, err := store.decodeAt(data, false, SchemaVersion); err != nil {
		t.Fatal(err)
	}
}

func TestUsageRequiresSchema5AndPersists(t *testing.T) {
	store, err := Open(t.TempDir(), "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	in, out := int64(120), int64(30)
	if err := store.Update("test", "record-usage", func(s *Snapshot) error {
		s.Results["r"] = ResultRecord{ID: "r", ObjectiveID: "o", TaskID: "t", AssignmentGeneration: 1, Branch: "b", HeadSHA: "head", Validation: "pass", RecordedUTC: "2026-12-23T10:00:00Z", Usage: &agentprotocol.Usage{InputTokens: &in, OutputTokens: &out, Source: "worker-envelope"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	after, err := store.Read()
	if err != nil {
		t.Fatal(err)
	}
	u := after.Results["r"].Usage
	if u == nil || *u.InputTokens != 120 || *u.OutputTokens != 30 || u.Source != "worker-envelope" || u.CachedTokens != nil {
		t.Fatalf("usage not preserved exactly: %+v", u)
	}
	after.Authority.Schema = 4
	writeFixture(t, store.path, after)
	if _, err := Open(store.primary, "repo:test"); err == nil {
		t.Fatal("usage was accepted under schema 4")
	}
}

func TestVerifyPassesOnValidState(t *testing.T) {
	store, err := Open(t.TempDir(), "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update("test", "verify-test", func(s *Snapshot) error {
		s.Objectives["o"] = Objective{ID: "o", Status: "ACTIVE", AuthorizedBy: "human"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := Verify(store.primary, "repo:test"); err != nil {
		t.Fatalf("valid state failed verification: %v", err)
	}
}

func TestVerifyRejectsWrongRepository(t *testing.T) {
	store, err := Open(t.TempDir(), "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	if err := Verify(store.primary, "repo:other"); err == nil {
		t.Fatal("verify accepted wrong repository ID")
	}
}

func TestVerifyRejectsTamperedState(t *testing.T) {
	store, err := Open(t.TempDir(), "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update("test", "tamper-test", func(s *Snapshot) error {
		s.Objectives["o"] = Objective{ID: "o", Status: "ACTIVE", AuthorizedBy: "human"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Tamper with the state file directly (bypassing atomic write).
	data, err := os.ReadFile(store.path)
	if err != nil {
		t.Fatal(err)
	}
	tampered := strings.Replace(string(data), "\"ACTIVE\"", "\"TAMPERED\"", 1)
	if err := os.WriteFile(store.path, []byte(tampered), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Verify(store.primary, "repo:test"); err == nil {
		t.Fatal("verify accepted tampered state")
	}
}

func TestVerifyRejectsMissingChecksum(t *testing.T) {
	store, err := Open(t.TempDir(), "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update("test", "verify-test", func(s *Snapshot) error {
		s.Objectives["o"] = Objective{ID: "o", Status: "ACTIVE", AuthorizedBy: "human"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// Remove the checksum file.
	checksumPath := store.path + ".sha256"
	if err := os.Remove(checksumPath); err != nil {
		t.Fatal(err)
	}
	if err := Verify(store.primary, "repo:test"); err == nil {
		t.Fatal("verify accepted state without checksum")
	}
}

func TestBackupCreatedOnWrite(t *testing.T) {
	store, err := Open(t.TempDir(), "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	// First write creates a backup of the initial state created by Open.
	if err := store.Update("test", "first", func(s *Snapshot) error {
		s.Objectives["o"] = Objective{ID: "o", Status: "ACTIVE", AuthorizedBy: "human"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	backupDir := filepath.Join(filepath.Dir(store.path), "backup")
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 backup after first write, got %d", len(entries))
	}
	// Second write creates another backup.
	if err := store.Update("test", "second", func(s *Snapshot) error {
		s.Objectives["p"] = Objective{ID: "p", Status: "ACTIVE", AuthorizedBy: "human"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	entries, err = os.ReadDir(backupDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 backups after second write, got %d: %v", len(entries), entries)
	}
}

func TestBackupRotationBounded(t *testing.T) {
	store, err := Open(t.TempDir(), "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	// Write enough states to exceed maxBackups.
	for i := 0; i < maxBackups+3; i++ {
		if err := store.Update("test", fmt.Sprintf("write-%d", i), func(s *Snapshot) error {
			s.Objectives[fmt.Sprintf("o-%d", i)] = Objective{ID: fmt.Sprintf("o-%d", i), Status: "ACTIVE", AuthorizedBy: "human"}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	backupDir := filepath.Join(filepath.Dir(store.path), "backup")
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) > maxBackups {
		t.Fatalf("backup rotation exceeded bound: %d backups (max %d)", len(entries), maxBackups)
	}
}

func TestDirPermissionsReportsModes(t *testing.T) {
	store, err := Open(t.TempDir(), "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	dirMode, fileMode, err := DirPermissions(store.primary)
	if err != nil {
		t.Fatal(err)
	}
	if dirMode != 0o700 {
		t.Fatalf("expected dir mode 0o700, got %o", dirMode)
	}
	if fileMode != 0o600 {
		t.Fatalf("expected file mode 0o600, got %o", fileMode)
	}
}

func TestMigratePermissionsUpgradesAndRollsBack(t *testing.T) {
	root := t.TempDir()
	initGitForStateTest(root)
	dir := filepath.Join(root, "multi-agent-orchestrator")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, stateFile), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	prevDir, prevFile, err := DirPermissions(root)
	if err != nil {
		t.Fatal(err)
	}
	if prevDir != 0o755 || prevFile != 0o644 {
		t.Fatalf("expected legacy modes 0o755/0o644, got %o/%o", prevDir, prevFile)
	}
	newDir, newFile, err := MigratePermissions(root)
	if err != nil {
		t.Fatal(err)
	}
	if newDir != 0o755 || newFile != 0o644 {
		t.Fatalf("expected previous modes 0o755/0o644, got %o/%o", newDir, newFile)
	}
	dirMode, fileMode, err := DirPermissions(root)
	if err != nil {
		t.Fatal(err)
	}
	if dirMode != 0o700 || fileMode != 0o600 {
		t.Fatalf("expected migrated modes 0o700/0o600, got %o/%o", dirMode, fileMode)
	}
}

func initGitForStateTest(root string) {
	cmd := exec.Command("git", "init", "-b", "main")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		panic(fmt.Sprintf("git init: %v: %s", err, out))
	}
	cmd = exec.Command("git", "config", "user.email", "test@example.com")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		panic(fmt.Sprintf("git config: %v: %s", err, out))
	}
	cmd = exec.Command("git", "config", "user.name", "Test")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		panic(fmt.Sprintf("git config: %v: %s", err, out))
	}
	if err := os.WriteFile(filepath.Join(root, "seed"), []byte("seed\n"), 0o644); err != nil {
		panic(err)
	}
	cmd = exec.Command("git", "add", ".")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		panic(fmt.Sprintf("git add: %v: %s", err, out))
	}
	cmd = exec.Command("git", "commit", "-m", "seed")
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		panic(fmt.Sprintf("git commit: %v: %s", err, out))
	}
}
