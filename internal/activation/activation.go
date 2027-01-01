package activation

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/eeyung1/multi-agent-orchestrator/internal/locking"
	"github.com/eeyung1/multi-agent-orchestrator/internal/repository"
	"github.com/eeyung1/multi-agent-orchestrator/internal/state"
)

const (
	coordinationDir = "multi-agent-orchestrator"
	lockDir         = ".agent-coordination-lock"
)

type Result struct {
	SessionID       string
	State           string
	CoordinationDir string
}

// ErrPublicationPending means the session is registered in structured state but
// its operational ledger row was not published. Retry with PublishSession.
var ErrPublicationPending = errors.New("session registered; operational publication pending")

func Activate(workspace, agent, role string) (Result, error) {
	root, err := filepath.Abs(workspace)
	if err != nil {
		return Result{}, err
	}
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return Result{}, fmt.Errorf("workspace is not a directory: %s", root)
	}
	primary, err := repository.Primary(root)
	if err != nil {
		return Result{}, err
	}
	repositoryID, err := repository.Identity(root)
	if err != nil {
		return Result{}, err
	}
	store, err := state.Open(primary, repositoryID)
	if err != nil {
		return Result{}, err
	}

	session, err := sessionID(agent)
	if err != nil {
		return Result{}, err
	}

	if err := store.Update(session, "register-session", func(snap *state.Snapshot) error {
		if _, exists := snap.Sessions[session]; exists {
			return fmt.Errorf("session already exists: %s", session)
		}
		snap.Sessions[session] = state.Session{
			ID: session, Role: role, State: "ACTIVE",
			Generation: snap.Authority.Generation + 1,
		}
		return nil
	}); err != nil {
		return Result{}, err
	}

	coord := filepath.Join(primary, coordinationDir)
	// Publication happens after the structured registration, in the opposite
	// lock, and never while holding both. A failure is reported with the session
	// ID so it can be retried.
	if err := PublishSession(primary, repositoryID, session, role); err != nil {
		return Result{SessionID: session, State: "ACTIVE_PENDING_PUBLICATION", CoordinationDir: coord}, fmt.Errorf("%w: %s: %v", ErrPublicationPending, session, err)
	}

	return Result{SessionID: session, State: "ACTIVE", CoordinationDir: coord}, nil
}

// PublishSession appends the operational session row under the coordination
// lock. It is idempotent: an existing row for the session is left unchanged.
// The session must be registered in structured state with the requested role
// and an eligible lifecycle state before publication; mismatches are rejected
// without writes.
func PublishSession(primary, repositoryID, session, role string) error {
	store, err := openReadOnly(primary, repositoryID)
	if err != nil {
		return err
	}
	snap, err := store.Read()
	if err != nil {
		return err
	}
	reg, exists := snap.Sessions[session]
	if !exists {
		return fmt.Errorf("session %s is not registered in authoritative state", session)
	}
	if reg.Role != role {
		return fmt.Errorf("session %s is registered as role %q, not %q; publication refused", session, reg.Role, role)
	}
	if reg.State != "ACTIVE" && reg.State != "ACTIVE_PENDING_PUBLICATION" {
		return fmt.Errorf("session %s is in lifecycle state %q and is not eligible for operational publication", session, reg.State)
	}

	lock := filepath.Join(primary, lockDir)
	release, err := locking.Acquire(lock)
	if err != nil {
		return err
	}
	defer release()

	coord := filepath.Join(primary, coordinationDir)
	if err := os.MkdirAll(coord, 0o700); err != nil {
		return err
	}
	meeting := filepath.Join(coord, "agentmeeting.md")
	if err := ensureFile(meeting, agentMeetingTemplate); err != nil {
		return err
	}
	if err := ensureFile(filepath.Join(coord, "coordination.md"), coordinationTemplate); err != nil {
		return err
	}
	if err := ensureFile(filepath.Join(coord, "resolution.md"), resolutionTemplate); err != nil {
		return err
	}
	data, err := os.ReadFile(meeting)
	if err != nil {
		return err
	}
	lines := strings.Split(string(data), "\n")
	// Find the end of the table under the Active Agents section: the last
	// consecutive row/separator line before the next non-table content.
	activeAgentsEnd := len(lines)
	inActiveAgents := false
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "## ") {
			sec := strings.ToLower(trim)
			if sec == "## active agents" {
				inActiveAgents = true
				continue
			}
			if inActiveAgents {
				inActiveAgents = false
			}
		}
		if inActiveAgents {
			if strings.HasPrefix(trim, "|") || trim == "" {
				activeAgentsEnd = i + 1
			} else {
				break
			}
		}
	}
	hasRow := func(role string) bool {
		for _, line := range lines {
			parts := strings.Split(strings.TrimSpace(line), "|")
			// A 7-column session row splits into 9 pipe-delimited cells; the
			// agent/session ID is the first cell, the role the second.
			if len(parts) == 9 && strings.TrimSpace(parts[1]) == session &&
				(role == "" || strings.TrimSpace(parts[2]) == role) {
				return true
			}
		}
		return false
	}
	// Idempotency: an existing row for this session is left unchanged.
	if hasRow(role) {
		return nil
	}
	// Reject a stale row for the same session under a different role without
	// writing a second one.
	if hasRow("") {
		return fmt.Errorf("session %s already has an operational row under a different role; manual reconciliation required", session)
	}
	line := fmt.Sprintf("| %s | %s | ACTIVE | %s | activation | - | structured-state |", session, role, time.Now().UTC().Format(time.RFC3339))
	// Insert at the end of the Active Agents table so the row stays inside
	// the section; fall back to appending when the file has no such table.
	newLines := make([]string, 0, len(lines)+1)
	newLines = append(newLines, lines[:activeAgentsEnd]...)
	newLines = append(newLines, line)
	newLines = append(newLines, lines[activeAgentsEnd:]...)
	return os.WriteFile(meeting, []byte(strings.Join(newLines, "\n")), 0o600)
}

// openReadOnly opens authoritative state without initializing, migrating or
// writing anything. It is used by publication retries so a refusal can never
// create or upgrade state in an unenrolled or legacy workspace.
func openReadOnly(primary, repositoryID string) (*state.Store, error) {
	return state.OpenReadOnly(primary, repositoryID)
}

func sessionID(agent string) (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	clean := strings.NewReplacer(" ", "-", "|", "-", "/", "-").Replace(strings.TrimSpace(agent))
	if clean == "" {
		return "", errors.New("agent identity is empty")
	}
	return fmt.Sprintf("%s-%s-%s", clean, time.Now().UTC().Format("20060102"), hex.EncodeToString(b[:])), nil
}

func ensureFile(path, content string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(content)
	return err
}

func appendFile(path, content string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(content)
	return err
}

const agentMeetingTemplate = `# Agent Meeting

## Active Agents

| Agent/session ID | Role | Status | Heartbeat UTC | Feature | Branch/worktree | Claim reference |
| --- | --- | --- | --- | --- | --- | --- |
`

const coordinationTemplate = `# Coordination

## Project Context

## Standing Permissions

## Owner Decisions

## Blockers and Proposed Decisions

## Automated Actions
`

const resolutionTemplate = `# Resolution

Append-only completed-work evidence.
`
