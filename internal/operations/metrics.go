package operations

import (
	"context"
	"fmt"
	"io"
	"sort"
	"text/tabwriter"
	"time"
)

// MetricsVersion is the versioned contract of the read-only metrics projection.
const MetricsVersion = "orchestrator-metrics/v1"

// Availability values. A metric is never zero-filled when unknown.
const (
	Available   = "AVAILABLE"
	Partial     = "PARTIAL"
	Unavailable = "UNAVAILABLE"
)

// Metrics is a read-only projection over authority that already exists. It
// records no new data and performs no writes.
type Metrics struct {
	Version       string             `json:"version"`
	ObservedAt    time.Time          `json:"observed_at"`
	Workspace     string             `json:"workspace"`
	StateRevision uint64             `json:"state_revision"`
	Objectives    []ObjectiveMetrics `json:"objectives"`
	System        SystemMetrics      `json:"system"`
	Coverage      Coverage           `json:"coverage"`
	Limitations   []string           `json:"limitations"`
}

// ObjectiveMetrics aggregates one objective. Usage and Cost are null until the
// orchestrator actually records provider-reported values.
type ObjectiveMetrics struct {
	ObjectiveID       string         `json:"objective_id"`
	Status            string         `json:"authoritative_status"`
	ReviewStatus      string         `json:"review_status"`
	Tasks             int            `json:"tasks"`
	Attempts          uint64         `json:"attempts_total"`
	MaxGeneration     uint64         `json:"max_assignment_generation"`
	TasksByStatus     map[string]int `json:"tasks_by_status"`
	ValidationByState map[string]int `json:"validation_by_status"`
	ReviewByState     map[string]int `json:"review_by_status"`
	Results           ResultMetrics  `json:"results"`
	Usage             *UsageMetrics  `json:"usage"`
	Cost              *CostMetrics   `json:"cost"`
}

// ResultMetrics counts collected results and their recorded span.
type ResultMetrics struct {
	Collected        int    `json:"collected"`
	EvidencePresent  int    `json:"validation_evidence_present"`
	FirstRecordedUTC string `json:"first_recorded_utc,omitempty"`
	LastRecordedUTC  string `json:"last_recorded_utc,omitempty"`
}

// UsageMetrics is populated only from provider-reported usage with provenance.
type UsageMetrics struct {
	InputTokens  int    `json:"input_tokens"`
	OutputTokens int    `json:"output_tokens"`
	Source       string `json:"source"`
}

// CostMetrics is an estimate with an explicit basis, never inferred from time.
type CostMetrics struct {
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
	Basis    string  `json:"pricing_basis"`
	AsOf     string  `json:"as_of"`
}

// SystemMetrics summarizes the persisted audit trail.
type SystemMetrics struct {
	AuditEvents       int              `json:"audit_events"`
	FirstEventUTC     string           `json:"first_event_utc,omitempty"`
	LastEventUTC      string           `json:"last_event_utc,omitempty"`
	EventsByOperation []OperationCount `json:"events_by_operation"`
	ActiveAssignments int              `json:"active_assignments"`
	BlockedTasks      int              `json:"blocked_tasks"`
	CompletedTasks    int              `json:"completed_tasks"`
}

// OperationCount is one audit operation and how often it was recorded.
type OperationCount struct {
	Operation string `json:"operation"`
	Count     int    `json:"count"`
}

// Coverage states which metric families are actually recorded.
type Coverage struct {
	StageTimestamps string `json:"stage_timestamps"`
	TokenUsage      string `json:"token_usage"`
	Cost            string `json:"cost"`
}

// Metrics projects the current status snapshot. It never guesses a missing
// value and never writes.
func (r *Reader) Metrics(ctx context.Context) (Metrics, error) {
	snap, err := r.Capture(ctx)
	if err != nil {
		return Metrics{}, err
	}
	return projectMetrics(snap), nil
}

// projectMetrics derives the projection from an already captured snapshot.
func projectMetrics(snap Snapshot) Metrics {
	m := Metrics{
		Version: MetricsVersion, ObservedAt: snap.ObservedAt, Workspace: snap.Workspace,
		StateRevision: snap.Revision, Objectives: []ObjectiveMetrics{},
		Coverage: Coverage{StageTimestamps: Partial, TokenUsage: Unavailable, Cost: Unavailable},
		Limitations: []string{
			"Worker stage timestamps (dispatch, claim, worktree, execution, validation, review) are not persisted; only audit events and result recording times exist.",
			"Audit events carry no objective ID, so per-objective stage timing cannot be attributed.",
			"Provider token usage and cost are not recorded; they are null, never inferred from wall time.",
			"Elapsed time between recorded events includes queue waits and explicit pauses.",
		},
	}
	byObjective := map[string]*ObjectiveMetrics{}
	get := func(id string) *ObjectiveMetrics {
		if o, ok := byObjective[id]; ok {
			return o
		}
		o := &ObjectiveMetrics{ObjectiveID: id, TasksByStatus: map[string]int{}, ValidationByState: map[string]int{}, ReviewByState: map[string]int{}}
		byObjective[id] = o
		return o
	}
	for _, o := range snap.Objectives {
		entry := get(o.ID)
		entry.Status, entry.ReviewStatus = o.Status, o.ReviewStatus
	}
	for _, task := range snap.Tasks {
		entry := get(task.Assignment.ObjectiveID)
		entry.Tasks++
		entry.Attempts += task.Attempt
		if task.Assignment.Generation > entry.MaxGeneration {
			entry.MaxGeneration = task.Assignment.Generation
		}
		entry.TasksByStatus[task.Status]++
		entry.ValidationByState[orUnknown(task.ValidationStatus)]++
		entry.ReviewByState[orUnknown(task.ReviewStatus)]++
		if task.Result != nil {
			entry.Results.Collected++
			if task.Result.EvidencePresent {
				entry.Results.EvidencePresent++
			}
			if entry.Results.FirstRecordedUTC == "" || task.Result.RecordedAt < entry.Results.FirstRecordedUTC {
				entry.Results.FirstRecordedUTC = task.Result.RecordedAt
			}
			if task.Result.RecordedAt > entry.Results.LastRecordedUTC {
				entry.Results.LastRecordedUTC = task.Result.RecordedAt
			}
		}
	}
	for _, entry := range byObjective {
		m.Objectives = append(m.Objectives, *entry)
	}
	sort.Slice(m.Objectives, func(i, j int) bool { return m.Objectives[i].ObjectiveID < m.Objectives[j].ObjectiveID })

	ops := map[string]int{}
	for _, event := range snap.Audit {
		ops[event.Operation]++
		if m.System.FirstEventUTC == "" || event.At < m.System.FirstEventUTC {
			m.System.FirstEventUTC = event.At
		}
		if event.At > m.System.LastEventUTC {
			m.System.LastEventUTC = event.At
		}
	}
	m.System.AuditEvents = len(snap.Audit)
	m.System.ActiveAssignments = snap.System.ActiveAssignments
	m.System.BlockedTasks = snap.System.BlockedTasks
	m.System.CompletedTasks = snap.System.CompletedTasks
	m.System.EventsByOperation = []OperationCount{}
	for op, count := range ops {
		m.System.EventsByOperation = append(m.System.EventsByOperation, OperationCount{Operation: op, Count: count})
	}
	sort.Slice(m.System.EventsByOperation, func(i, j int) bool {
		if m.System.EventsByOperation[i].Count == m.System.EventsByOperation[j].Count {
			return m.System.EventsByOperation[i].Operation < m.System.EventsByOperation[j].Operation
		}
		return m.System.EventsByOperation[i].Count > m.System.EventsByOperation[j].Count
	})
	return m
}

func orUnknown(s string) string {
	if s == "" {
		return "UNKNOWN"
	}
	return s
}

// WriteHumanMetrics renders the projection without claim material.
func WriteHumanMetrics(out io.Writer, m Metrics) error {
	w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	fmt.Fprintf(w, "METRICS (read-only)\nWorkspace: %q  Revision: %d  Observed: %s\nCoverage: stage_timestamps=%s token_usage=%s cost=%s\n",
		m.Workspace, m.StateRevision, m.ObservedAt.Format(time.RFC3339), m.Coverage.StageTimestamps, m.Coverage.TokenUsage, m.Coverage.Cost)
	fmt.Fprintln(w, "\nOBJECTIVE\tSTATUS\tREVIEW\tTASKS\tATTEMPTS\tMAX GEN\tRESULTS\tEVIDENCE")
	for _, o := range m.Objectives {
		fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%d\t%d\t%d\t%d\n", o.ObjectiveID, o.Status, o.ReviewStatus, o.Tasks, o.Attempts, o.MaxGeneration, o.Results.Collected, o.Results.EvidencePresent)
	}
	fmt.Fprintf(w, "\nAudit events: %d  first=%s  last=%s\n", m.System.AuditEvents, m.System.FirstEventUTC, m.System.LastEventUTC)
	fmt.Fprintln(w, "LIMITATIONS")
	for _, l := range m.Limitations {
		fmt.Fprintln(w, "- "+l)
	}
	return w.Flush()
}
