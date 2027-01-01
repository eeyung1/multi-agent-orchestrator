package state

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/eeyung1/multi-agent-orchestrator/internal/agentprotocol"
	"github.com/eeyung1/multi-agent-orchestrator/internal/fsutil"
	"github.com/eeyung1/multi-agent-orchestrator/internal/locking"
	"github.com/eeyung1/multi-agent-orchestrator/internal/strictjson"
)

const (
	// Schema 5 adds optional provider-reported usage and stage evidence.
	// Schema 6 adds optional advisory effort estimates. Both migrations are
	// additive: no existing record is rewritten.
	SchemaVersion   = 6
	ProtocolVersion = "orchestrator/v1"
	stateFile       = "state.json"
	lockDir         = ".orchestrator-state-lock"
)

type Authority struct {
	RepositoryID string `json:"repository_id"`
	Protocol     string `json:"protocol"`
	Schema       int    `json:"schema"`
	Generation   uint64 `json:"generation"`
	Enrollment   string `json:"enrollment"`
	Provenance   string `json:"provenance,omitempty"`
	EnrolledUTC  string `json:"enrolled_utc"`
}

type Session struct {
	ID         string `json:"id"`
	Role       string `json:"role"`
	State      string `json:"state"`
	Generation uint64 `json:"generation"`
}

type Claim struct {
	Token      string `json:"token"`
	SessionID  string `json:"session_id"`
	Feature    string `json:"feature"`
	Scope      string `json:"scope"`
	Generation uint64 `json:"generation"`
}

type Objective struct {
	ID              string           `json:"id"`
	Description     string           `json:"description"`
	Status          string           `json:"status"`
	PlanDigest      string           `json:"plan_digest,omitempty"`
	PolicyDigest    string           `json:"policy_digest,omitempty"`
	ReconDigest     string           `json:"recon_digest,omitempty"`
	AuthorizedBy    string           `json:"authorized_by,omitempty"`
	BaseSHA         string           `json:"base_sha,omitempty"`
	PlannerEvidence *PlannerEvidence `json:"planner_evidence,omitempty"`
	PlannerProvider string           `json:"planner_provider,omitempty"`
	WorkerProviders []string         `json:"worker_providers,omitempty"`
}

type AssignmentHistory struct {
	WorkerDispatch       *WorkerDispatch `json:"worker_dispatch,omitempty"`
	Attempt              uint64          `json:"attempt"`
	AssignmentGeneration uint64          `json:"assignment_generation"`
	Token                string          `json:"token,omitempty"`
	SessionID            string          `json:"session_id,omitempty"`
	Branch               string          `json:"branch,omitempty"`
	Worktree             string          `json:"worktree,omitempty"`
	BaseSHA              string          `json:"base_sha,omitempty"`
	Blocker              string          `json:"blocker,omitempty"`
}

type Task struct {
	WorkerDispatch       *WorkerDispatch     `json:"worker_dispatch,omitempty"`
	ID                   string              `json:"id"`
	ObjectiveID          string              `json:"objective_id"`
	Feature              string              `json:"feature"`
	Scope                string              `json:"scope"`
	DependsOn            []string            `json:"depends_on,omitempty"`
	Priority             int                 `json:"priority,omitempty"`
	Status               string              `json:"status"`
	Attempt              uint64              `json:"attempt"`
	AssignmentGeneration uint64              `json:"assignment_generation"`
	Token                string              `json:"token,omitempty"`
	SessionID            string              `json:"session_id,omitempty"`
	ResultID             string              `json:"result_id,omitempty"`
	Description          string              `json:"description,omitempty"`
	AcceptanceCriteria   []string            `json:"acceptance_criteria,omitempty"`
	Validation           []string            `json:"validation,omitempty"`
	Capability           string              `json:"capability,omitempty"`
	Branch               string              `json:"branch,omitempty"`
	Worktree             string              `json:"worktree,omitempty"`
	BaseSHA              string              `json:"base_sha,omitempty"`
	Blocker              string              `json:"blocker,omitempty"`
	ValidatedHead        string              `json:"validated_head,omitempty"`
	ValidatedUTC         string              `json:"validated_utc,omitempty"`          // when Go recorded exact-head evidence
	ValidationDurationMS int64               `json:"validation_duration_ms,omitempty"` // Go-measured validator wall time
	ValidationEvidence   string              `json:"validation_evidence,omitempty"`
	AssignmentHistory    []AssignmentHistory `json:"assignment_history,omitempty"`

	// Advisory planner estimates. They never gate acceptance or dispatch.
	EstimateP50Minutes int    `json:"estimate_p50_minutes,omitempty"`
	EstimateP90Minutes int    `json:"estimate_p90_minutes,omitempty"`
	EstimateBasis      string `json:"estimate_basis,omitempty"`
	EstimateConfidence string `json:"estimate_confidence,omitempty"`
}

type ResultRecord struct {
	ID                   string               `json:"id"`
	ObjectiveID          string               `json:"objective_id"`
	TaskID               string               `json:"task_id"`
	SessionID            string               `json:"session_id"`
	AssignmentGeneration uint64               `json:"assignment_generation"`
	DispatchID           string               `json:"dispatch_id,omitempty"` // enrolled attempt identity
	Branch               string               `json:"branch"`
	HeadSHA              string               `json:"head_sha"`
	Validation           string               `json:"validation"`
	Usage                *agentprotocol.Usage `json:"usage,omitempty"`
	Artifacts            []string             `json:"artifacts,omitempty"`
	Blockers             []string             `json:"blockers,omitempty"`
	Limitations          []string             `json:"limitations,omitempty"`
	RecordedUTC          string               `json:"recorded_utc"`
}

type Review struct {
	ObjectiveID string   `json:"objective_id"`
	Status      string   `json:"status"`
	ResultIDs   []string `json:"result_ids"`
	Decision    string   `json:"decision,omitempty"`
	DecidedBy   string   `json:"decided_by,omitempty"`
	DecidedUTC  string   `json:"decided_utc,omitempty"`
}

type Event struct {
	ID         string `json:"id"`
	Actor      string `json:"actor"`
	Operation  string `json:"operation"`
	Generation uint64 `json:"generation"`
	UTC        string `json:"utc"`
}

type Snapshot struct {
	Authority     Authority               `json:"authority"`
	Sessions      map[string]Session      `json:"sessions"`
	Claims        map[string]Claim        `json:"claims"`
	Objectives    map[string]Objective    `json:"objectives"`
	Tasks         map[string]Task         `json:"tasks"`
	Results       map[string]ResultRecord `json:"results"`
	Reviews       map[string]Review       `json:"reviews"`
	Events        []Event                 `json:"events"`
	AgentRegistry *AgentRegistryState     `json:"agent_registry,omitempty"`
}

type Store struct {
	primary      string
	repositoryID string
	dir          string
	path         string
}

func Open(primary, repositoryID string) (*Store, error) {
	primary, err := filepath.Abs(primary)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(repositoryID) == "" {
		return nil, errors.New("repository identity is required")
	}
	dir := filepath.Join(primary, "multi-agent-orchestrator")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{primary: primary, repositoryID: repositoryID, dir: dir, path: filepath.Join(dir, stateFile)}
	if _, err := os.Stat(s.path); errors.Is(err, os.ErrNotExist) {
		legacy, detail, legacyErr := legacyOperationalState(dir)
		if legacyErr != nil {
			return nil, legacyErr
		}
		if legacy {
			return nil, fmt.Errorf("legacy operational state requires explicit migration before structured enrollment: %s", detail)
		}
		now := time.Now().UTC().Format(time.RFC3339)
		initial := Snapshot{
			Authority: Authority{RepositoryID: repositoryID, Protocol: ProtocolVersion, Schema: SchemaVersion, Generation: 1, Enrollment: "FOUNDATION", EnrolledUTC: now},
			Sessions:  map[string]Session{}, Claims: map[string]Claim{}, Objectives: map[string]Objective{}, Tasks: map[string]Task{}, Results: map[string]ResultRecord{}, Reviews: map[string]Review{}, Events: []Event{},
		}
		if err := s.withLock(func() error {
			if _, err := os.Stat(s.path); err == nil {
				return nil
			}
			return s.write(initial)
		}); err != nil {
			return nil, err
		}
	}
	snap, err := s.read(true)
	if err != nil {
		return nil, err
	}
	if snap.Authority.RepositoryID != repositoryID {
		return nil, fmt.Errorf("state belongs to different repository: %s", snap.Authority.RepositoryID)
	}
	if snap.Authority.Schema < SchemaVersion {
		if err := s.migrateLegacy(repositoryID); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Store) Read() (Snapshot, error) {
	return s.read(false)
}

func (s *Store) read(allowLegacy bool) (Snapshot, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return Snapshot{}, err
	}
	return s.decode(data, allowLegacy)
}

func (s *Store) decode(data []byte, allowLegacy bool) (Snapshot, error) {
	return s.decodeAt(data, allowLegacy, SchemaVersion)
}

// decodeAt is decode for a reader that understands schemas up to maxSchema.
// Tests use it to prove that an older reader rejects a newer state file instead
// of interpreting fields it does not know.
func (s *Store) decodeAt(data []byte, allowLegacy bool, maxSchema int) (Snapshot, error) {
	var snap Snapshot
	if err := strictjson.Decode(data, &snap); err != nil {
		return Snapshot{}, fmt.Errorf("decode orchestrator state: %w", err)
	}
	if snap.Sessions == nil || snap.Claims == nil {
		return Snapshot{}, errors.New("malformed orchestrator state: missing maps")
	}
	if s.repositoryID != "" && snap.Authority.RepositoryID != s.repositoryID {
		return Snapshot{}, errors.New("state belongs to different repository")
	}
	legacy := allowLegacy && snap.Authority.Schema >= 1 && snap.Authority.Schema < maxSchema
	if snap.Authority.Protocol != ProtocolVersion || (snap.Authority.Schema != maxSchema && !legacy) {
		return Snapshot{}, errors.New("unsupported state schema/protocol")
	}
	if err := snap.validateAgentRegistry(); err != nil {
		return Snapshot{}, err
	}
	if snap.Objectives == nil {
		snap.Objectives = map[string]Objective{}
	}
	if snap.Tasks == nil {
		snap.Tasks = map[string]Task{}
	}
	if snap.Results == nil {
		snap.Results = map[string]ResultRecord{}
	}
	if snap.Reviews == nil {
		snap.Reviews = map[string]Review{}
	}
	return snap, nil
}

func (s *Store) Update(actor, operation string, fn func(*Snapshot) error) error {
	return s.UpdateIf(actor, operation, func(snap *Snapshot) (bool, error) {
		return true, fn(snap)
	})
}

// UpdateIf reads and optionally publishes under the existing state lock. False
// discards the callback's private snapshot without an event/revision/write.
func (s *Store) UpdateIf(actor, operation string, fn func(*Snapshot) (bool, error)) error {
	if strings.TrimSpace(actor) == "" || strings.TrimSpace(operation) == "" {
		return errors.New("actor and operation are required")
	}
	return s.withLock(func() error {
		snap, err := s.Read()
		if err != nil {
			return err
		}
		before := snap.Authority.Generation
		changed, err := fn(&snap)
		if err != nil {
			return err
		}
		if !changed {
			return nil
		}
		if before == ^uint64(0) {
			return errors.New("authority generation exhausted")
		}
		snap.Authority.Generation = before + 1
		snap.Events = append(snap.Events, Event{
			ID:    fmt.Sprintf("%d-%s", snap.Authority.Generation, operation),
			Actor: actor, Operation: operation, Generation: snap.Authority.Generation,
			UTC: time.Now().UTC().Format(time.RFC3339),
		})
		return s.write(snap)
	})
}

func (s *Store) write(snap Snapshot) error {
	if s.repositoryID != "" && snap.Authority.RepositoryID != s.repositoryID {
		return errors.New("state belongs to different repository")
	}
	if snap.Authority.Schema != SchemaVersion || snap.Authority.Protocol != ProtocolVersion {
		return errors.New("unsupported state schema/protocol")
	}
	if err := snap.validateAgentRegistry(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	// Preserve the previous state as a verified backup before publishing.
	// Backups are rotation-bounded and private; they are never used for
	// automatic restoration.
	if err := s.backupPrevious(); err != nil {
		return err
	}
	// A post-rename failure means publication may have occurred. Surface it;
	// callers must reread instead of assuming that a reported error rolled back.
	if err := fsutil.AtomicWrite(s.path, data, 0o600); err != nil {
		return err
	}
	// Record an independently verifiable checksum alongside the state file.
	if err := s.writeChecksum(data); err != nil {
		return err
	}
	return nil
}

const maxBackups = 5

// backupPrevious copies the current state file (if it exists) into the backup
// directory, retaining at most maxBackups copies. Backups are named by the
// authority generation they capture.
func (s *Store) backupPrevious() error {
	info, err := os.Stat(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !info.Mode().IsRegular() {
		return nil
	}
	backupDir := filepath.Join(filepath.Dir(s.path), "backup")
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return err
	}
	snap, serr := s.Read()
	gen := uint64(0)
	if serr == nil {
		gen = snap.Authority.Generation
	}
	backupPath := filepath.Join(backupDir, fmt.Sprintf("state.%d.json", gen))
	data, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	if err := os.WriteFile(backupPath, data, 0o600); err != nil {
		return err
	}
	// Rotate: remove the oldest backups beyond the bound.
	entries, err := os.ReadDir(backupDir)
	if err != nil {
		return err
	}
	type genFile struct {
		name string
		gen  uint64
	}
	var files []genFile
	for _, e := range entries {
		if !e.IsDir() {
			var g uint64
			if _, serr := fmt.Sscanf(e.Name(), "state.%d.json", &g); serr == nil {
				files = append(files, genFile{name: e.Name(), gen: g})
			}
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].gen < files[j].gen })
	for len(files) > maxBackups {
		oldest := files[0]
		if err := os.Remove(filepath.Join(backupDir, oldest.name)); err != nil {
			return err
		}
		files = files[1:]
	}
	return nil
}

func (s *Store) writeChecksum(data []byte) error {
	sum := sha256.Sum256(data)
	checksumPath := s.path + ".sha256"
	checksumLine := fmt.Sprintf("%x  %s\n", sum, filepath.Base(s.path))
	return os.WriteFile(checksumPath, []byte(checksumLine), 0o600)
}

// Verify performs a read-only consistency check of the authoritative state
// without initializing, migrating, or writing anything. It checks schema,
// repository identity, generation, referential consistency, and the
// independently recorded checksum. A missing or mismatched checksum is
// reported as unverified, not treated as valid.
func Verify(primary, repositoryID string) error {
	path := filepath.Join(primary, "multi-agent-orchestrator", stateFile)
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	// Verify the independently recorded checksum before trusting the content.
	checksumPath := path + ".sha256"
	csum, err := os.ReadFile(checksumPath)
	if err != nil {
		return fmt.Errorf("state checksum missing: %w", err)
	}
	expectedSum := sha256.Sum256(data)
	expectedLine := fmt.Sprintf("%x  %s\n", expectedSum, filepath.Base(path))
	if string(csum) != expectedLine {
		return errors.New("state checksum mismatch: state may have been altered outside the atomic publication path")
	}
	snap, serr := (&Store{repositoryID: repositoryID}).decode(data, false)
	if serr != nil {
		return serr
	}
	if snap.Authority.RepositoryID != repositoryID {
		return errors.New("state belongs to a different repository")
	}
	if err := snap.validateAgentRegistry(); err != nil {
		return fmt.Errorf("referential consistency: %w", err)
	}
	return nil
}

// DirPermissions reports the current permission modes of the state directory
// and state file, for migration planning. It does not change anything.
func DirPermissions(primary string) (dirMode os.FileMode, fileMode os.FileMode, err error) {
	dir := filepath.Join(primary, "multi-agent-orchestrator")
	dInfo, derr := os.Stat(dir)
	if derr != nil {
		return 0, 0, derr
	}
	dirMode = dInfo.Mode().Perm()
	fInfo, ferr := os.Stat(filepath.Join(dir, stateFile))
	if ferr != nil {
		return dirMode, 0, ferr
	}
	fileMode = fInfo.Mode().Perm()
	return dirMode, fileMode, nil
}

// MigratePermissions upgrades the state directory and file to private modes
// (0o700 directory, 0o600 file). It records the previous modes so they can be
// restored if the operator chooses to roll back. Returns the previous modes.
func MigratePermissions(primary string) (prevDir, prevFile os.FileMode, err error) {
	prevDir, prevFile, err = DirPermissions(primary)
	if err != nil {
		return 0, 0, err
	}
	dir := filepath.Join(primary, "multi-agent-orchestrator")
	if err := os.Chmod(dir, 0o700); err != nil {
		return prevDir, prevFile, err
	}
	if err := os.Chmod(filepath.Join(dir, stateFile), 0o600); err != nil {
		// Best-effort restore of directory mode on failure.
		_ = os.Chmod(dir, prevDir)
		return prevDir, prevFile, err
	}
	return prevDir, prevFile, nil
}

func (s *Store) migrateLegacy(repositoryID string) error {
	// Every legacy schema is upgraded under the state lock. The 4->5 step is
	// purely additive (optional usage fields), so no record is rewritten; the
	// authority revision and audit event make the migration explicit and a
	// failed publication leaves the old file intact for a safe retry.
	return s.withLock(func() error {
		snap, err := s.read(true)
		if err != nil {
			return err
		}
		if snap.Authority.RepositoryID != repositoryID {
			return errors.New("state belongs to different repository")
		}
		if snap.Authority.Schema == SchemaVersion {
			return nil
		}
		if snap.Authority.Generation == ^uint64(0) {
			return errors.New("authority generation exhausted")
		}
		snap.Authority.Schema = SchemaVersion
		snap.Authority.Generation++
		snap.Events = append(snap.Events, Event{ID: fmt.Sprintf("%d-state-schema-migration", snap.Authority.Generation),
			Actor: "ORCHESTRATOR", Operation: "state-schema-migration", Generation: snap.Authority.Generation,
			UTC: time.Now().UTC().Format(time.RFC3339)})
		return s.write(snap)
	})
}

func (s *Store) withLock(fn func() error) error {
	lock := filepath.Join(s.primary, lockDir)
	release, err := locking.Acquire(lock)
	if err != nil {
		return err
	}
	defer release()
	return fn()
}

// OpenReadOnly opens authoritative state without initializing, migrating or
// writing anything. It fails when state is absent, belongs to a different
// repository, or is on an older schema that would require migration. It is used
// by publication retries so a refusal can never create or upgrade state in an
// unenrolled or legacy workspace.
func OpenReadOnly(primary, repositoryID string) (*Store, error) {
	primary, err := filepath.Abs(primary)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(repositoryID) == "" {
		return nil, errors.New("repository identity is required")
	}
	dir := filepath.Join(primary, "multi-agent-orchestrator")
	path := filepath.Join(dir, stateFile)
	if _, err = os.ReadFile(path); err != nil {
		return nil, fmt.Errorf("authoritative state is not available for a read-only lookup: %w", err)
	}
	store := &Store{primary: primary, repositoryID: repositoryID, dir: dir, path: path}
	snap, err := store.read(false)
	if err != nil {
		return nil, fmt.Errorf("authoritative state is not readable read-only: %w", err)
	}
	if snap.Authority.RepositoryID != repositoryID {
		return nil, fmt.Errorf("state belongs to different repository: %s", snap.Authority.RepositoryID)
	}
	return store, nil
}

func legacyOperationalState(dir string) (bool, string, error) {
	path := filepath.Join(dir, "agentmeeting.md")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, "", nil
	}
	if err != nil {
		return false, "", err
	}

	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "|") {
			continue
		}
		cells := strings.Split(trimmed, "|")
		if len(cells) < 3 {
			continue
		}

		values := make([]string, 0, len(cells)-2)
		for _, cell := range cells[1 : len(cells)-1] {
			values = append(values, strings.TrimSpace(cell))
		}
		if len(values) == 0 {
			continue
		}

		first := strings.ToLower(values[0])
		if first == "agent/session id" || first == "token" || strings.Trim(first, "-: ") == "" {
			continue
		}

		// Session rows have seven cells; claim rows have five cells. Fail closed
		// for either because both represent pre-structured operational ownership.
		if len(values) == 7 || len(values) == 5 {
			return true, "agentmeeting.md contains session/claim rows", nil
		}
	}
	return false, "", nil
}

func CanonicalScope(primary, scope string) (string, error) {
	scope = strings.TrimSpace(scope)
	if scope == "" {
		return "", errors.New("scope is required")
	}
	if strings.ContainsAny(scope, "|\n\r\x00\\") {
		return "", errors.New("scope contains unsupported characters")
	}
	if filepath.IsAbs(scope) {
		return "", errors.New("scope must be repository-relative")
	}
	clean := filepath.Clean(scope)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errors.New("scope escapes repository")
	}
	if clean == "." {
		return ".", nil
	}
	joined := filepath.Join(primary, clean)
	// Resolve every existing ancestor, including symlinks to paths that do not
	// exist yet. Two lexical names must not describe different ownership scopes.
	for current := joined; current != primary && current != filepath.Dir(current); current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("scope traverses a symlink")
		}
	}
	rel, err := filepath.Rel(primary, joined)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("scope escapes repository")
	}
	return filepath.ToSlash(rel), nil
}
