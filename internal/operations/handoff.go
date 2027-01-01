package operations

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"
	"time"
)

// HandoffVersion is the versioned contract of the opt-in reconciliation report.
// It is a read-only projection: nothing here writes state, ledgers or Git.
const HandoffVersion = "orchestrator-handoff/v1"

// Handoff combines the separate sources an incoming planner must reconcile:
// Go structured state, the operational Markdown ledger, the planner backlog and
// local Git evidence. Absent, unreadable and empty inputs stay distinguishable.
type Handoff struct {
	Version         string               `json:"version"`
	ObservedAt      time.Time            `json:"observed_at"`
	Workspace       string               `json:"workspace"`
	StateRevision   uint64               `json:"state_revision"`
	Sources         HandoffSources       `json:"sources"`
	PlannerBacklog  []BacklogRow         `json:"planner_backlog"`
	StructuredTasks []Task               `json:"structured_tasks"`
	Sessions        []OperationalSession `json:"operational_sessions"`
	LiveClaims      []LiveClaim          `json:"live_claims"`
	GitEvidence     []GitEvidence        `json:"git_evidence"`
	ReviewItems     []HandoffReview      `json:"review_items"`
	Diagnostics     []string             `json:"diagnostics"`
	Limitations     []string             `json:"limitations"`
}

// HandoffSources records per-input availability: PRESENT, EMPTY, ABSENT or UNREADABLE.
type HandoffSources struct {
	Structured     string `json:"structured"`
	Operational    string `json:"operational"`
	PlannerBacklog string `json:"planner_backlog"`
	Git            string `json:"git"`
}

// BacklogRow is one row of the Markdown "Feature Backlog" table.
type BacklogRow struct {
	Line               int      `json:"line"`
	TaskID             string   `json:"task_id"`
	Feature            string   `json:"feature"`
	Scope              string   `json:"scope"`
	Status             string   `json:"status"`
	ClaimedBy          string   `json:"claimed_by,omitempty"`
	DependsOn          []string `json:"depends_on"`
	AcceptanceCriteria string   `json:"acceptance_criteria,omitempty"`
	Validation         string   `json:"validation,omitempty"`
	StructuredMatch    bool     `json:"structured_match"`
	DerivedState       string   `json:"derived_state"`
	Integration        string   `json:"integration"`
}

// OperationalSession is one row of the Markdown active-agent table without the
// claim reference (never published).
type OperationalSession struct {
	SessionID            string `json:"session_id"`
	Role                 string `json:"role,omitempty"`
	Status               string `json:"status"`
	Feature              string `json:"feature,omitempty"`
	BranchWorktree       string `json:"branch_worktree,omitempty"`
	HasClaim             bool   `json:"has_claim"`
	StructuredAssignment bool   `json:"structured_assignment"`
}

// LiveClaim is a Go-authoritative claim. Claim material is never included.
type LiveClaim struct {
	TaskID     string `json:"task_id"`
	Objective  string `json:"objective_id"`
	SessionID  string `json:"session_id,omitempty"`
	Generation uint64 `json:"assignment_generation"`
	Branch     string `json:"branch,omitempty"`
	Worktree   string `json:"worktree,omitempty"`
}

// GitEvidence is read-only local evidence about a branch or managed worktree.
type GitEvidence struct {
	Ref     string `json:"ref"`
	Kind    string `json:"kind"` // BRANCH or WORKTREE
	Present bool   `json:"present"`
	Head    string `json:"head,omitempty"`
	Base    string `json:"base,omitempty"`
	Merged  bool   `json:"merged_into_base"`
	Detail  string `json:"detail,omitempty"`
}

// HandoffReview is an inconsistency observed during the read. It never repairs.
type HandoffReview struct {
	Code   string `json:"code"`
	Source string `json:"source"` // STRUCTURED, OPERATIONAL, BACKLOG, GIT
	TaskID string `json:"task_id,omitempty"`
	Detail string `json:"detail"`
}

// Handoff builds the opt-in reconciliation report. It performs bounded local
// reads only and never acquires ownership, repairs or writes.
func (r *Reader) Handoff(ctx context.Context) (Handoff, error) {
	snap, err := r.Capture(ctx)
	if err != nil {
		return Handoff{}, err
	}
	h := Handoff{
		Version: HandoffVersion, ObservedAt: snap.ObservedAt, Workspace: snap.Workspace,
		StateRevision: snap.Revision, PlannerBacklog: []BacklogRow{}, StructuredTasks: snap.Tasks,
		Sessions: []OperationalSession{}, LiveClaims: []LiveClaim{}, GitEvidence: []GitEvidence{},
		ReviewItems: []HandoffReview{}, Diagnostics: []string{},
		Limitations: []string{
			"Read-only reconciliation: it never authorizes, repairs, reclaims or merges.",
			"Operational liveness is not established; a stale heartbeat alone grants no permission.",
			"Git evidence is local branch ancestry, not remote publication or CI status.",
		},
	}
	if !snap.Initialized {
		h.Sources.Structured = "ABSENT"
	} else if len(snap.Tasks) == 0 {
		h.Sources.Structured = "EMPTY"
	} else {
		h.Sources.Structured = "PRESENT"
	}

	ledgerPath := filepath.Join(r.primary, "multi-agent-orchestrator", "agentmeeting.md")
	data, availability, err := readBoundedRegular(ledgerPath, 16<<20)
	if err != nil {
		h.Sources.Operational, h.Sources.PlannerBacklog = "UNREADABLE", "UNREADABLE"
		h.Diagnostics = append(h.Diagnostics, "operational ledger unreadable: "+err.Error())
	} else if availability == "ABSENT" {
		h.Sources.Operational, h.Sources.PlannerBacklog = "ABSENT", "ABSENT"
	} else {
		sessions, hasSessions, diagnostics := parseOperationalSessions(data, snap.Tasks)
		h.Sessions = sessions
		h.Diagnostics = append(h.Diagnostics, diagnostics...)
		if hasSessions {
			h.Sources.Operational = "PRESENT"
		} else {
			h.Sources.Operational = "EMPTY"
		}
		rows, backlogPresent, diagnostics := parseBacklog(data)
		h.PlannerBacklog = rows
		h.Diagnostics = append(h.Diagnostics, diagnostics...)
		if backlogPresent {
			h.Sources.PlannerBacklog = "PRESENT"
		} else {
			h.Sources.PlannerBacklog = "ABSENT"
		}
	}

	for _, t := range snap.Tasks {
		if t.Claim == "HELD" {
			claim := LiveClaim{TaskID: t.Assignment.TaskID, Objective: t.Assignment.ObjectiveID, Generation: t.Assignment.Generation, Branch: t.Branch, Worktree: t.Worktree}
			if t.Owner != nil {
				claim.SessionID = t.Owner.OperationalSession
			}
			h.LiveClaims = append(h.LiveClaims, claim)
		}
		if t.Claim == "HELD" && t.Status != "ASSIGNED" && t.Status != "ACCEPTED" {
			h.ReviewItems = append(h.ReviewItems, HandoffReview{Code: "CLAIM_WITHOUT_ASSIGNMENT", Source: "STRUCTURED", TaskID: t.Assignment.TaskID, Detail: fmt.Sprintf("claim held while task status is %s", t.Status)})
		}
		if (t.Status == "BLOCKED" || t.OperationalStatus == "HANDOFF") && t.ValidatedHead == "" {
			h.ReviewItems = append(h.ReviewItems, HandoffReview{Code: "HANDOFF_WITHOUT_VALIDATION", Source: "STRUCTURED", TaskID: t.Assignment.TaskID, Detail: "handoff/blocked without a validated head"})
		}
	}

	for _, s := range h.Sessions {
		if s.Status == "WORKING" && !s.HasClaim {
			h.ReviewItems = append(h.ReviewItems, HandoffReview{Code: "SESSION_WITHOUT_CLAIM", Source: "OPERATIONAL", Detail: fmt.Sprintf("session %s is WORKING without a claim row", s.SessionID)})
		}
	}

	base, gitOK := r.gitBase()
	if !gitOK {
		h.Sources.Git = "UNREADABLE"
		h.Diagnostics = append(h.Diagnostics, "local Git evidence unavailable")
	} else {
		h.Sources.Git = "PRESENT"
		refs := map[string][]string{} // ref -> reasons
		for _, t := range snap.Tasks {
			if t.Branch != "" {
				refs[t.Branch] = append(refs[t.Branch], "structured task "+t.Assignment.TaskID)
			}
		}
		for _, row := range h.PlannerBacklog {
			if b := backlogBranch(row.Feature); b != "" {
				refs[b] = append(refs[b], "backlog row "+row.TaskID)
			}
		}
		names := make([]string, 0, len(refs))
		for name := range refs {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			h.GitEvidence = append(h.GitEvidence, gitBranchEvidence(r.primary, name, base, refs[name]))
		}
	}

	integration := map[string]GitEvidence{}
	for _, g := range h.GitEvidence {
		integration[g.Ref] = g
	}
	for i := range h.PlannerBacklog {
		row := &h.PlannerBacklog[i]
		derived, match := deriveBacklogRow(*row, snap.Tasks)
		row.StructuredMatch = match
		row.DerivedState = derived
		if b := backlogBranch(row.Feature); b != "" {
			if g, ok := integration[b]; ok {
				switch {
				case g.Merged:
					row.Integration = "VERIFIED"
				case g.Present:
					row.Integration = "NOT_VERIFIED"
				default:
					row.Integration = "UNKNOWN"
				}
			}
		} else {
			row.Integration = "UNKNOWN"
		}
		if isDoneStatus(row.Status) && row.Integration != "VERIFIED" {
			h.ReviewItems = append(h.ReviewItems, HandoffReview{Code: "DONE_ROW_WITHOUT_INTEGRATION", Source: "BACKLOG", TaskID: row.TaskID, Detail: "backlog row is done but no merged branch was verified"})
		}
		if !match && (isDoneStatus(row.Status) || isActiveStatus(row.Status)) {
			h.ReviewItems = append(h.ReviewItems, HandoffReview{Code: "BACKLOG_ROW_WITHOUT_STRUCTURED_TASK", Source: "BACKLOG", TaskID: row.TaskID, Detail: "backlog row is active or done but has no structured assignment"})
		}
	}
	// Dependencies are derived after every row's own state is known.
	byID := map[string]BacklogRow{}
	for _, row := range h.PlannerBacklog {
		byID[row.TaskID] = row
	}
	for i := range h.PlannerBacklog {
		row := &h.PlannerBacklog[i]
		blockedBy := []string{}
		for _, dep := range row.DependsOn {
			d, ok := byID[dep]
			if !ok || (d.DerivedState != "DONE" && d.Integration != "VERIFIED") {
				blockedBy = append(blockedBy, dep)
			}
		}
		if len(blockedBy) > 0 && row.DerivedState != "DONE" {
			row.DerivedState = "BLOCKED"
		}
	}
	sort.SliceStable(h.ReviewItems, func(i, j int) bool { return h.ReviewItems[i].Code < h.ReviewItems[j].Code })
	return redactHandoff(h), nil
}

// redactHandoff strips sensitive information from the read-only reconciliation
// report before it is rendered as JSON or human text. Worktree paths, agent
// report summaries and diagnostics can contain credentials, tokens or private
// locations that must not appear in public output.
func redactHandoff(h Handoff) Handoff {
	secrets := map[string]bool{}
	addSecret := func(v string) {
		if v != "" && v != "-" && v != "structured-state" {
			secrets[v] = true
		}
	}
	for _, t := range h.StructuredTasks {
		addSecret(t.Worktree)
		addSecret(t.Branch)
		addSecret(t.Progress)
		addSecret(t.Blocker)
		addSecret(t.ValidatedHead)
	}
	for _, c := range h.LiveClaims {
		addSecret(c.Branch)
		addSecret(c.Worktree)
		addSecret(c.SessionID)
	}
	for _, s := range h.Sessions {
		addSecret(s.BranchWorktree)
	}
	// Markdown backlog fields (acceptance criteria, validation, scope,
	// feature, status, claimant, dependencies) are free-text from the
	// planner ledger and are not safe to display publicly. Sanitize every
	// displayed backlog cell with the credential/claim/authorization
	// redactors.
	for i := range h.PlannerBacklog {
		row := &h.PlannerBacklog[i]
		row.AcceptanceCriteria = RedactText(row.AcceptanceCriteria)
		row.Validation = RedactText(row.Validation)
		row.Scope = RedactText(row.Scope)
		row.Feature = RedactText(row.Feature)
		row.ClaimedBy = RedactText(row.ClaimedBy)
		row.DependsOn = redactList(row.DependsOn)
	}
	keys := make([]string, 0, len(secrets))
	for k := range secrets {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) == len(keys[j]) {
			return keys[i] < keys[j]
		}
		return len(keys[i]) > len(keys[j])
	})
	replace := strings.NewReplacer(flattenPairs(keys)...)

	redactString := func(s string) string {
		s = replace.Replace(s)
		return RedactText(s)
	}

	for i := range h.StructuredTasks {
		t := &h.StructuredTasks[i]
		t.Worktree = redactString(t.Worktree)
		t.Branch = redactString(t.Branch)
		t.Progress = redactString(t.Progress)
		t.Blocker = redactString(t.Blocker)
		t.ValidatedHead = redactString(t.ValidatedHead)
		if t.Result != nil {
			t.Result.Head = redactString(t.Result.Head)
			for j := range t.Result.Artifacts {
				t.Result.Artifacts[j] = redactString(t.Result.Artifacts[j])
			}
		}
		if t.Owner != nil {
			t.Owner.OperationalSession = redactString(t.Owner.OperationalSession)
		}
		for j := range t.History {
			h := &t.History[j]
			h.Branch = redactString(h.Branch)
			h.Worktree = redactString(h.Worktree)
			h.Blocker = redactString(h.Blocker)
		}
	}
	for i := range h.LiveClaims {
		c := &h.LiveClaims[i]
		c.Branch = redactString(c.Branch)
		c.Worktree = redactString(c.Worktree)
		c.SessionID = redactString(c.SessionID)
	}
	for i := range h.Sessions {
		s := &h.Sessions[i]
		s.BranchWorktree = redactString(s.BranchWorktree)
	}
	for i := range h.Diagnostics {
		h.Diagnostics[i] = redactString(h.Diagnostics[i])
	}
	for i := range h.ReviewItems {
		h.ReviewItems[i].Detail = redactString(h.ReviewItems[i].Detail)
	}
	for i := range h.GitEvidence {
		g := &h.GitEvidence[i]
		g.Head = redactString(g.Head)
		g.Base = redactString(g.Base)
		g.Detail = redactString(g.Detail)
	}
	return h
}

func flattenPairs(keys []string) []string {
	pairs := make([]string, 0, len(keys)*2)
	for _, k := range keys {
		pairs = append(pairs, k, "[REDACTED]")
	}
	return pairs
}

// redactList applies RedactText to each element of a string slice.
func redactList(items []string) []string {
	out := make([]string, len(items))
	for i, v := range items {
		out[i] = RedactText(v)
	}
	return out
}

func readBoundedRegular(path string, limit int64) ([]byte, string, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, "ABSENT", nil
	}
	if err != nil {
		return nil, "UNREADABLE", err
	}
	if !info.Mode().IsRegular() {
		return nil, "UNREADABLE", errors.New("not a regular file")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, "UNREADABLE", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, "UNREADABLE", err
	}
	if int64(len(data)) > limit {
		return nil, "UNREADABLE", errors.New("input exceeds bound")
	}
	return data, "PRESENT", nil
}

// splitTableCells splits a Markdown table row on unescaped pipes and removes
// optional outer pipes. Escaped \| stays inside the cell.
func splitTableCells(line string) []string {
	line = strings.TrimSpace(line)
	cells := []string{}
	var b strings.Builder
	escaped := false
	for _, c := range line {
		switch {
		case escaped:
			if c != '|' {
				b.WriteRune('\\')
			}
			b.WriteRune(c)
			escaped = false
		case c == '\\':
			escaped = true
		case c == '|':
			cells = append(cells, strings.TrimSpace(b.String()))
			b.Reset()
		default:
			b.WriteRune(c)
		}
	}
	if escaped {
		b.WriteRune('\\')
	}
	cells = append(cells, strings.TrimSpace(b.String()))
	if len(cells) > 0 && cells[0] == "" {
		cells = cells[1:]
	}
	if len(cells) > 0 && cells[len(cells)-1] == "" {
		cells = cells[:len(cells)-1]
	}
	return cells
}

func isSeparatorRow(cells []string) bool {
	if len(cells) == 0 {
		return false
	}
	for _, c := range cells {
		if strings.Trim(c, "-: ") != "" {
			return false
		}
	}
	return true
}

func normalizeHeader(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.NewReplacer("#", "id", " ", "", "_", "", "-", "").Replace(s)
	return s
}

func parseBacklog(data []byte) ([]BacklogRow, bool, []string) {
	rows := []BacklogRow{}
	diagnostics := []string{}
	lines := strings.Split(string(data), "\n")
	start := -1
	for i, line := range lines {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "## feature backlog") {
			start = i
			break
		}
	}
	if start < 0 {
		return rows, false, diagnostics
	}
	header := map[string]int{}
	for i := start + 1; i < len(lines); i++ {
		line := lines[i]
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "## ") || strings.HasPrefix(trim, "# ") {
			break
		}
		if !strings.Contains(line, "|") {
			continue
		}
		cells := splitTableCells(line)
		if len(header) == 0 {
			if isSeparatorRow(cells) {
				continue
			}
			for j, c := range cells {
				header[normalizeHeader(c)] = j
			}
			if _, ok := header["id"]; !ok {
				if _, ok := header["taskid"]; !ok {
					diagnostics = append(diagnostics, fmt.Sprintf("feature backlog header at line %d has no task ID column", i+1))
					return rows, true, diagnostics
				}
			}
			continue
		}
		if isSeparatorRow(cells) {
			continue
		}
		get := func(names ...string) string {
			for _, n := range names {
				if j, ok := header[n]; ok && j < len(cells) {
					return cells[j]
				}
			}
			return ""
		}
		id := get("id", "taskid")
		if id == "" {
			diagnostics = append(diagnostics, fmt.Sprintf("feature backlog row at line %d has no task ID", i+1))
			continue
		}
		row := BacklogRow{
			Line: i + 1, TaskID: id, Feature: get("feature"), Scope: get("scope"),
			Status: get("status"), ClaimedBy: get("claimedby"),
			AcceptanceCriteria: get("acceptancecriteria"), Validation: get("validation"),
			DependsOn: splitDependencies(get("dependson")),
		}
		if row.Status == "" {
			diagnostics = append(diagnostics, fmt.Sprintf("feature backlog row %s at line %d has no status", id, i+1))
		}
		rows = append(rows, row)
	}
	return rows, true, diagnostics
}

func splitDependencies(s string) []string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "`", "")
	if s == "" || s == "-" || strings.EqualFold(s, "none") {
		return []string{}
	}
	fields := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ';' || r == ' ' })
	out := []string{}
	for _, f := range fields {
		f = strings.TrimSpace(f)
		if f != "" && f != "-" {
			out = append(out, f)
		}
	}
	return out
}

func parseOperationalSessions(data []byte, tasks []Task) ([]OperationalSession, bool, []string) {
	sessions := []OperationalSession{}
	diagnostics := []string{}
	claims := map[string]bool{}
	assigned := map[string]bool{}
	for _, t := range tasks {
		if t.Owner != nil {
			assigned[t.Owner.OperationalSession] = true
		}
	}
	inClaims := false
	section := ""
	for i, line := range strings.Split(string(data), "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "## ") {
			section = strings.ToLower(trim)
			inClaims = strings.Contains(section, "claim")
			continue
		}
		if !strings.Contains(line, "|") {
			continue
		}
		cells := splitTableCells(line)
		if len(cells) < 5 || isSeparatorRow(cells) {
			continue
		}
		// In the claims section, rows with fewer than 7 cells are claim rows;
		// 7-cell rows are legacy session rows placed directly under the
		// "Atomic Claims" heading. Both are handled below.
		if inClaims {
			if strings.EqualFold(cells[0], "Token") {
				continue
			}
			// 7-cell session-shaped rows directly under Atomic Claims are
			// legacy operational session rows (activation may have appended
			// them there). They are recovered as sessions, not as claims.
			if len(cells) == 7 && !strings.EqualFold(cells[0], "Agent/session ID") {
				status := cells[2]
				switch status {
				case "ACTIVE", "WORKING", "BLOCKED", "HANDOFF", "COMPLETE":
					diagnostics = append(diagnostics, fmt.Sprintf("legacy session row at line %d found directly under Atomic Claims", i+1))
					sessions = append(sessions, OperationalSession{
						SessionID: cells[0], Role: cells[1], Status: status, Feature: cells[4],
						BranchWorktree: cells[5], HasClaim: claims[cells[0]], StructuredAssignment: assigned[cells[0]],
					})
					continue
				default:
					diagnostics = append(diagnostics, fmt.Sprintf("claims row at line %d is not session-shaped; kept as a claim", i+1))
					if cells[1] != "" {
						claims[cells[1]] = true
					}
					continue
				}
			}
			if len(cells) >= 2 && cells[1] != "" {
				claims[cells[1]] = true
			}
			continue
		}
		// Session rows outside the claims section: recovered when they land in
		// the Active Agents table, or diagnosed (not dropped) when misplaced.
		if len(cells) != 7 || strings.EqualFold(cells[0], "Agent/session ID") || strings.EqualFold(cells[0], "Token") {
			continue
		}
		status := cells[2]
		switch status {
		case "ACTIVE", "WORKING", "BLOCKED", "HANDOFF", "COMPLETE":
		default:
			diagnostics = append(diagnostics, fmt.Sprintf("operational session at line %d has unknown status", i+1))
			continue
		}
		if !strings.Contains(section, "active agent") {
			diagnostics = append(diagnostics, fmt.Sprintf("session row at line %d appears outside the Active Agents section", i+1))
		}
		sessions = append(sessions, OperationalSession{
			SessionID: cells[0], Role: cells[1], Status: status, Feature: cells[4],
			BranchWorktree: cells[5], HasClaim: claims[cells[0]], StructuredAssignment: assigned[cells[0]],
		})
	}
	// Claims are parsed after sessions, so bind them in a second pass.
	for i := range sessions {
		sessions[i].HasClaim = claims[sessions[i].SessionID]
	}
	return sessions, len(sessions) > 0, diagnostics
}

func backlogBranch(feature string) string {
	name := strings.Trim(sanitizeFeature(feature), "-")
	if name == "" {
		return ""
	}
	return "agent/" + name
}

func sanitizeFeature(feature string) string {
	var b strings.Builder
	for _, c := range feature {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '_', c == '-':
			b.WriteRune(c)
		default:
			b.WriteRune('-')
		}
	}
	return b.String()
}

func (r *Reader) gitBase() (string, bool) {
	if out, err := gitOutput(r.primary, "rev-parse", "--verify", "--quiet", "refs/heads/main"); err == nil && out != "" {
		return "main", true
	}
	out, err := gitOutput(r.primary, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil || out == "" || out == "HEAD" {
		return "", false
	}
	return out, true
}

func gitOutput(primary string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", primary}, args...)...)
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func gitBranchEvidence(primary, branch, base string, reasons []string) GitEvidence {
	ev := GitEvidence{Ref: branch, Kind: "BRANCH", Base: base, Detail: strings.Join(reasons, "; ")}
	head, err := gitOutput(primary, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	if err != nil || head == "" {
		return ev
	}
	ev.Present, ev.Head = true, head
	if base != "" {
		if _, err := gitOutput(primary, "merge-base", "--is-ancestor", head, "refs/heads/"+base); err == nil {
			ev.Merged = true
		}
	}
	return ev
}

func isDoneStatus(s string) bool {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "DONE", "COMPLETE", "COMPLETED", "INTEGRATED", "MERGED":
		return true
	}
	return false
}

func isActiveStatus(s string) bool {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "CLAIMED", "IN PROGRESS", "IN_PROGRESS", "WORKING", "HANDOFF", "REVIEW", "BLOCKED":
		return true
	}
	return false
}

func deriveBacklogRow(row BacklogRow, tasks []Task) (string, bool) {
	for _, t := range tasks {
		if t.Assignment.TaskID != row.TaskID {
			continue
		}
		switch {
		case t.Status == "BLOCKED":
			return "BLOCKED", true
		case t.Status == "COMPLETE" && t.ReviewStatus == "APPROVED":
			return "DONE", true
		case t.Status == "COMPLETE":
			return "REVIEW", true
		case t.Status == "ASSIGNED" || t.Status == "ACCEPTED":
			return "IN_PROGRESS", true
		}
	}
	switch {
	case isDoneStatus(row.Status):
		return "UNVERIFIED_DONE", false
	case strings.EqualFold(row.Status, "Blocked"):
		return "BLOCKED", false
	case isActiveStatus(row.Status):
		return "IN_PROGRESS", false
	case strings.EqualFold(row.Status, "Unclaimed") || row.Status == "":
		return "READY", false
	}
	return "UNKNOWN", false
}

// WriteHumanHandoff renders the reconciliation report without claim material.
func WriteHumanHandoff(out io.Writer, h Handoff) error {
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintf(w, "HANDOFF RECONCILIATION (read-only)\nWorkspace: %q  State revision: %d  Observed: %s\nSources: structured=%s operational=%s planner_backlog=%s git=%s\n",
		h.Workspace, h.StateRevision, h.ObservedAt.Format(time.RFC3339), h.Sources.Structured, h.Sources.Operational, h.Sources.PlannerBacklog, h.Sources.Git)

	fmt.Fprintln(w, "\nPLANNER BACKLOG\nTASK\tFEATURE\tSTATUS\tCLAIMED BY\tDEPENDS ON\tDERIVED\tINTEGRATION\tSTRUCTURED")
	for _, r := range h.PlannerBacklog {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%t\n", r.TaskID, r.Feature, r.Status, r.ClaimedBy, strings.Join(r.DependsOn, ","), r.DerivedState, r.Integration, r.StructuredMatch)
	}

	fmt.Fprintln(w, "\nOPERATIONAL SESSIONS\nSESSION\tROLE\tSTATUS\tCLAIM\tSTRUCTURED\tFEATURE")
	for _, s := range h.Sessions {
		fmt.Fprintf(w, "%s\t%s\t%s\t%t\t%t\t%s\n", s.SessionID, s.Role, s.Status, s.HasClaim, s.StructuredAssignment, s.Feature)
	}

	fmt.Fprintln(w, "\nLIVE CLAIMS (Go authority; no claim material)\nTASK\tOBJECTIVE\tGENERATION\tSESSION\tBRANCH")
	for _, c := range h.LiveClaims {
		fmt.Fprintf(w, "%s\t%s\t%d\t%s\t%s\n", c.TaskID, c.Objective, c.Generation, c.SessionID, c.Branch)
	}

	fmt.Fprintln(w, "\nGIT EVIDENCE\nREF\tPRESENT\tHEAD\tBASE\tMERGED\tDETAIL")
	for _, g := range h.GitEvidence {
		fmt.Fprintf(w, "%s\t%t\t%s\t%s\t%t\t%s\n", g.Ref, g.Present, short(g.Head), g.Base, g.Merged, g.Detail)
	}

	fmt.Fprintln(w, "\nREVIEW ITEMS")
	for _, item := range h.ReviewItems {
		fmt.Fprintf(w, "[%s] %s task=%q: %s\n", item.Source, item.Code, item.TaskID, item.Detail)
	}
	if len(h.ReviewItems) == 0 {
		fmt.Fprintln(w, "No derived inconsistencies.")
	}

	fmt.Fprintln(w, "\nDIAGNOSTICS")
	for _, d := range h.Diagnostics {
		fmt.Fprintln(w, d)
	}
	if len(h.Diagnostics) == 0 {
		fmt.Fprintln(w, "None.")
	}
	return w.Flush()
}

func short(s string) string {
	if len(s) > 12 {
		return s[:12]
	}
	return s
}
