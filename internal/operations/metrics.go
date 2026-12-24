package operations

import (
	"context"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/eeyung1/multi-agent-orchestrator/internal/agentprotocol"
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

// ObjectiveMetrics aggregates one objective. Usage and Cost stay null when no
// result reported them; a reported zero is kept distinct from unknown.
type ObjectiveMetrics struct {
	ObjectiveID       string              `json:"objective_id"`
	Status            string              `json:"authoritative_status"`
	ReviewStatus      string              `json:"review_status"`
	Tasks             int                 `json:"tasks"`
	Attempts          uint64              `json:"attempts_total"`
	MaxGeneration     uint64              `json:"max_assignment_generation"`
	TasksByStatus     map[string]int      `json:"tasks_by_status"`
	ValidationByState map[string]int      `json:"validation_by_status"`
	ReviewByState     map[string]int      `json:"review_by_status"`
	Results           ResultMetrics       `json:"results"`
	Reliability       ReliabilityMetrics  `json:"reliability"`
	Quality           QualityMetrics      `json:"quality"`
	Throughput        ThroughputMetrics   `json:"throughput"`
	Calibration       EstimateCalibration `json:"estimate_calibration"`
	Latency           LatencyMetrics      `json:"latency"`
	Usage             *UsageMetrics       `json:"usage"`
	Cost              *CostMetrics        `json:"cost"`
}

// ReliabilityMetrics counts recorded retries and ownership churn. A zero is a
// count, not an unknown value.
type ReliabilityMetrics struct {
	Retries          uint64 `json:"retries"`
	Reassignments    int    `json:"reassignments"`
	FailedDispatches int    `json:"failed_dispatches"`
	BlockedTasks     int    `json:"blocked_tasks"`
}

// QualityMetrics keeps completion separate from independent review. The rate is
// nil until at least one task was accepted.
type QualityMetrics struct {
	Accepted          int      `json:"accepted_tasks"`
	FirstPassAccepted int      `json:"first_pass_accepted"`
	FirstPassRate     *float64 `json:"first_pass_rate"`
	ReviewOutcome     string   `json:"review_outcome"`
}

// ThroughputMetrics divides accepted tasks by the recorded result span only.
type ThroughputMetrics struct {
	AcceptedTasks int      `json:"accepted_tasks"`
	SpanHours     float64  `json:"recorded_span_hours"`
	TasksPerHour  *float64 `json:"tasks_per_hour"`
}

// EstimateCalibration compares Planner ranges with recorded elapsed time. It is
// evidence for tuning, never a deadline or an acceptance input.
type EstimateCalibration struct {
	Samples               int      `json:"samples"`
	MedianAbsErrorMinutes *float64 `json:"median_abs_error_minutes"`
	WithinP90Share        *float64 `json:"within_p90_share"`
}

// StageLatency summarizes only intervals whose endpoints were both recorded.
// Samples is zero when the stage is unmeasurable; no value is invented.
type StageLatency struct {
	MedianSeconds *float64 `json:"median_seconds"`
	MaxSeconds    *float64 `json:"max_seconds"`
	Samples       int      `json:"samples"`
}

// LatencyMetrics separates recorded stage intervals. Execution is elapsed time
// between acceptance and the terminal report and therefore includes pauses; it
// is not measured CPU/agent work.
type LatencyMetrics struct {
	QueueWait          StageLatency `json:"queue_wait"`
	Setup              StageLatency `json:"worktree_setup"`
	Dispatch           StageLatency `json:"dispatch"`
	Execution          StageLatency `json:"execution"`
	Validation         StageLatency `json:"validation"`
	Collection         StageLatency `json:"collection"`
	ReviewWait         StageLatency `json:"review_wait"`
	ValidationMeasured StageLatency `json:"validation_measured"`
}

// ResultMetrics counts collected results and their recorded span.
type ResultMetrics struct {
	Collected        int    `json:"collected"`
	EvidencePresent  int    `json:"validation_evidence_present"`
	FirstRecordedUTC string `json:"first_recorded_utc,omitempty"`
	LastRecordedUTC  string `json:"last_recorded_utc,omitempty"`
}

// UsageMetrics sums only reported token metrics. A nil field is unknown, not
// zero. Source lists the provenance values that contributed, sorted.
type UsageMetrics struct {
	InputTokens     *int64 `json:"input_tokens"`
	OutputTokens    *int64 `json:"output_tokens"`
	CachedTokens    *int64 `json:"cached_tokens,omitempty"`
	ReasoningTokens *int64 `json:"reasoning_tokens,omitempty"`
	Source          string `json:"source"`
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
			"Stage timestamps cover the enrolled dispatch chain and Go validation; provider-side execution and explicit pause boundaries are not separately recorded.",
			"Audit events carry no objective ID, so per-objective attribution relies on task and result records.",
			"Provider worker CLIs emit text without usage fields; token usage is known only when an attached agent reports it. Unreported values are null, never inferred from wall time.",
			"Safety/authority denials and human interventions are not persisted, so they are not counted.",
			"Execution intervals are elapsed time and include explicit pauses; Go-measured process time is reported separately only where Go ran the process.",
			"Retry counts use authoritative attempt counters, not audit events, so replaying a handoff cannot double count.",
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
	usage := map[string]*usageTotals{}
	getUsage := func(id string) *usageTotals {
		if u, ok := usage[id]; ok {
			return u
		}
		u := &usageTotals{}
		usage[id] = u
		return u
	}
	collected, withTokens, withCost := 0, 0, 0
	costKeys := map[string]bool{}
	estimateErrors := map[string][]float64{}
	estimateWithin := map[string]int{}
	latency := map[string]map[string][]float64{}
	addSample := func(id, stage string, seconds float64) {
		if latency[id] == nil {
			latency[id] = map[string][]float64{}
		}
		latency[id][stage] = append(latency[id][stage], seconds)
	}
	addLatency := func(id, stage, from, to string) {
		if from == "" || to == "" {
			return
		}
		start, err1 := time.Parse(time.RFC3339, from)
		end, err2 := time.Parse(time.RFC3339, to)
		if err1 != nil || err2 != nil || end.Before(start) {
			return
		}
		addSample(id, stage, end.Sub(start).Seconds())
	}
	reviewDecided := map[string]string{}
	for _, o := range snap.Objectives {
		entry := get(o.ID)
		entry.Status, entry.ReviewStatus = o.Status, o.ReviewStatus
		entry.Quality.ReviewOutcome = o.ReviewStatus
		if o.ReviewDecidedAt != "" {
			reviewDecided[o.ID] = o.ReviewDecidedAt
		}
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
		if task.Attempt > 1 {
			entry.Reliability.Retries += task.Attempt - 1
		}
		entry.Reliability.Reassignments += len(task.History)
		if task.DispatchPhase == "FAILED" {
			entry.Reliability.FailedDispatches++
		}
		if task.Status == "BLOCKED" {
			entry.Reliability.BlockedTasks++
		}
		if task.Status == "COMPLETE" && task.ReviewStatus == "APPROVED" {
			entry.Quality.Accepted++
			if task.Attempt == 1 {
				entry.Quality.FirstPassAccepted++
			}
		}
		addLatency(entry.ObjectiveID, "queue_wait", task.Timing.ReservedAt, task.Timing.SentAt)
		addLatency(entry.ObjectiveID, "setup", task.Timing.ReservedAt, task.Timing.PreparedAt)
		addLatency(entry.ObjectiveID, "dispatch", task.Timing.PreparedAt, task.Timing.SentAt)
		addLatency(entry.ObjectiveID, "execution", task.Timing.AcceptedAt, task.Timing.ReportedAt)
		addLatency(entry.ObjectiveID, "validation", task.Timing.ReportedAt, task.Timing.ValidatedAt)
		addLatency(entry.ObjectiveID, "collection", task.Timing.ValidatedAt, task.Timing.FinishedAt)
		if task.ValidationMeasuredMS > 0 {
			addSample(entry.ObjectiveID, "validation_measured", float64(task.ValidationMeasuredMS)/1000)
		}
		if task.Estimate != nil && task.Timing.ReservedAt != "" && task.Timing.FinishedAt != "" {
			start, err1 := time.Parse(time.RFC3339, task.Timing.ReservedAt)
			end, err2 := time.Parse(time.RFC3339, task.Timing.FinishedAt)
			if err1 == nil && err2 == nil && !end.Before(start) {
				actual := end.Sub(start).Minutes()
				estimateErrors[entry.ObjectiveID] = append(estimateErrors[entry.ObjectiveID], math.Abs(actual-float64(task.Estimate.P50Minutes)))
				if actual <= float64(task.Estimate.P90Minutes) {
					estimateWithin[entry.ObjectiveID]++
				}
			}
		}
		if task.Result != nil {
			entry.Results.Collected++
			collected++
			if task.Result.EvidencePresent {
				entry.Results.EvidencePresent++
			}
			if u := task.Result.Usage; u != nil {
				if u.InputTokens != nil || u.OutputTokens != nil {
					withTokens++
				}
				if u.Cost != nil {
					withCost++
					costKeys[u.Cost.Currency+"|"+u.Cost.Basis+"|"+u.Cost.AsOf] = true
				}
				getUsage(task.Assignment.ObjectiveID).add(*u)
			}
			if entry.Results.FirstRecordedUTC == "" || task.Result.RecordedAt < entry.Results.FirstRecordedUTC {
				entry.Results.FirstRecordedUTC = task.Result.RecordedAt
			}
			if task.Result.RecordedAt > entry.Results.LastRecordedUTC {
				entry.Results.LastRecordedUTC = task.Result.RecordedAt
			}
		}
	}
	for id, entry := range byObjective {
		if u := usage[id]; u != nil {
			entry.Usage = u.usage()
			entry.Cost = u.cost()
		}
		if decided := reviewDecided[id]; decided != "" {
			addLatency(id, "review_wait", entry.Results.LastRecordedUTC, decided)
		}
		entry.Latency = LatencyMetrics{
			QueueWait:          stageLatency(latency[id]["queue_wait"]),
			Setup:              stageLatency(latency[id]["setup"]),
			Dispatch:           stageLatency(latency[id]["dispatch"]),
			Execution:          stageLatency(latency[id]["execution"]),
			Validation:         stageLatency(latency[id]["validation"]),
			Collection:         stageLatency(latency[id]["collection"]),
			ReviewWait:         stageLatency(latency[id]["review_wait"]),
			ValidationMeasured: stageLatency(latency[id]["validation_measured"]),
		}
		if q := &entry.Quality; q.Accepted > 0 {
			rate := rounded(float64(q.FirstPassAccepted) / float64(q.Accepted))
			q.FirstPassRate = &rate
		}
		if errs := estimateErrors[id]; len(errs) > 0 {
			sort.Float64s(errs)
			median := errs[len(errs)/2]
			if len(errs)%2 == 0 {
				median = (errs[len(errs)/2-1] + errs[len(errs)/2]) / 2
			}
			median, share := rounded(median), rounded(float64(estimateWithin[id])/float64(len(errs)))
			entry.Calibration = EstimateCalibration{Samples: len(errs), MedianAbsErrorMinutes: &median, WithinP90Share: &share}
		}
		entry.Throughput.AcceptedTasks = entry.Quality.Accepted
		if entry.Results.FirstRecordedUTC != "" && entry.Results.LastRecordedUTC != "" {
			first, err1 := time.Parse(time.RFC3339, entry.Results.FirstRecordedUTC)
			last, err2 := time.Parse(time.RFC3339, entry.Results.LastRecordedUTC)
			if err1 == nil && err2 == nil && last.After(first) {
				hours := last.Sub(first).Hours()
				entry.Throughput.SpanHours = rounded(hours)
				rate := rounded(float64(entry.Quality.Accepted) / hours)
				entry.Throughput.TasksPerHour = &rate
			}
		}
	}
	m.Coverage.TokenUsage = coverageCount(withTokens, collected)
	m.Coverage.Cost = coverageCount(withCost, collected)
	if len(costKeys) > 1 {
		// Mixed pricing bases or currencies are not summed into one number.
		m.Coverage.Cost = Partial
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

// usageTotals sums only reported values. A field stays unknown unless at least
// one result reported it, so a sum of zeros never stands in for "no data".
type usageTotals struct {
	input, output, cached, reasoning             int64
	hasInput, hasOutput, hasCached, hasReasoning bool
	sources                                      map[string]bool
	costs                                        map[string]costTotal
}

type costTotal struct {
	amount                float64
	currency, basis, asOf string
}

func (u *usageTotals) add(v agentprotocol.Usage) {
	if u.sources == nil {
		u.sources, u.costs = map[string]bool{}, map[string]costTotal{}
	}
	if v.InputTokens != nil {
		u.input, u.hasInput = u.input+*v.InputTokens, true
	}
	if v.OutputTokens != nil {
		u.output, u.hasOutput = u.output+*v.OutputTokens, true
	}
	if v.CachedTokens != nil {
		u.cached, u.hasCached = u.cached+*v.CachedTokens, true
	}
	if v.ReasoningTokens != nil {
		u.reasoning, u.hasReasoning = u.reasoning+*v.ReasoningTokens, true
	}
	if v.Source != "" {
		u.sources[v.Source] = true
	}
	if v.Cost != nil {
		k := v.Cost.Currency + "|" + v.Cost.Basis + "|" + v.Cost.AsOf
		c := u.costs[k]
		c.amount += v.Cost.Amount
		c.currency, c.basis, c.asOf = v.Cost.Currency, v.Cost.Basis, v.Cost.AsOf
		u.costs[k] = c
	}
}

func (u *usageTotals) usage() *UsageMetrics {
	if !u.hasInput && !u.hasOutput && !u.hasCached && !u.hasReasoning {
		return nil
	}
	sources := make([]string, 0, len(u.sources))
	for s := range u.sources {
		sources = append(sources, s)
	}
	sort.Strings(sources)
	m := &UsageMetrics{Source: strings.Join(sources, ",")}
	if u.hasInput {
		n := u.input
		m.InputTokens = &n
	}
	if u.hasOutput {
		n := u.output
		m.OutputTokens = &n
	}
	if u.hasCached {
		n := u.cached
		m.CachedTokens = &n
	}
	if u.hasReasoning {
		n := u.reasoning
		m.ReasoningTokens = &n
	}
	return m
}

// cost returns one estimate only when every reported cost shares a currency,
// basis and date. Otherwise the caller gets nil rather than a meaningless sum.
func (u *usageTotals) cost() *CostMetrics {
	if len(u.costs) != 1 {
		return nil
	}
	for _, c := range u.costs {
		return &CostMetrics{Amount: c.amount, Currency: c.currency, Basis: c.basis, AsOf: c.asOf}
	}
	return nil
}

func coverageCount(present, total int) string {
	switch {
	case present == 0:
		return Unavailable
	case present == total:
		return Available
	default:
		return Partial
	}
}

// stageLatency reports a median and tail over recorded intervals only.
func stageLatency(samples []float64) StageLatency {
	if len(samples) == 0 {
		return StageLatency{}
	}
	sort.Float64s(samples)
	median := samples[len(samples)/2]
	if len(samples)%2 == 0 {
		median = (samples[len(samples)/2-1] + samples[len(samples)/2]) / 2
	}
	round := func(v float64) *float64 {
		v = math.Round(v*1000) / 1000
		return &v
	}
	return StageLatency{MedianSeconds: round(median), MaxSeconds: round(samples[len(samples)-1]), Samples: len(samples)}
}

func rounded(v float64) float64 { return math.Round(v*1000) / 1000 }

// tokenCell keeps an unreported metric visibly unknown instead of printing 0.
func tokenCell(v *int64) string {
	if v == nil {
		return "-"
	}
	return strconv.FormatInt(*v, 10)
}

func costCell(c *CostMetrics) string {
	if c == nil {
		return "-"
	}
	return fmt.Sprintf("%.2f %s", c.Amount, c.Currency)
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
	fmt.Fprintln(w, "\nOBJECTIVE\tSTATUS\tREVIEW\tTASKS\tATTEMPTS\tMAX GEN\tRESULTS\tEVIDENCE\tIN TOK\tOUT TOK\tCOST\t1ST PASS\tTASKS/H")
	for _, o := range m.Objectives {
		var in, out *int64
		if o.Usage != nil {
			in, out = o.Usage.InputTokens, o.Usage.OutputTokens
		}
		firstPass, perHour := "-", "-"
		if o.Quality.FirstPassRate != nil {
			firstPass = fmt.Sprintf("%d/%d %.2f", o.Quality.FirstPassAccepted, o.Quality.Accepted, *o.Quality.FirstPassRate)
		}
		if o.Throughput.TasksPerHour != nil {
			perHour = fmt.Sprintf("%.2f", *o.Throughput.TasksPerHour)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%d\t%d\t%d\t%d\t%s\t%s\t%s\t%s\t%s\n", o.ObjectiveID, o.Status, o.ReviewStatus, o.Tasks, o.Attempts, o.MaxGeneration, o.Results.Collected, o.Results.EvidencePresent, tokenCell(in), tokenCell(out), costCell(o.Cost), firstPass, perHour)
	}
	fmt.Fprintf(w, "\nAudit events: %d  first=%s  last=%s\n", m.System.AuditEvents, m.System.FirstEventUTC, m.System.LastEventUTC)
	fmt.Fprintln(w, "LIMITATIONS")
	for _, l := range m.Limitations {
		fmt.Fprintln(w, "- "+l)
	}
	return w.Flush()
}
