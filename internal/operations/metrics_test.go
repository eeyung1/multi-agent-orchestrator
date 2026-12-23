package operations

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/eeyung1/multi-agent-orchestrator/internal/agentprotocol"
	"github.com/eeyung1/multi-agent-orchestrator/internal/state"
)

func fixedOptions() Options {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	return Options{Now: func() time.Time { return now }}
}

func TestMetricsProjectionIsReadOnlyAndExplicit(t *testing.T) {
	f := setup(t)
	before := data(t, f.path)
	r, err := Open(f.root, fixedOptions())
	if err != nil {
		t.Fatal(err)
	}
	m, err := r.Metrics(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if m.Version != MetricsVersion || m.Coverage.TokenUsage != Unavailable || m.Coverage.Cost != Unavailable || m.Coverage.StageTimestamps != Partial {
		t.Fatalf("coverage must be explicit: %+v", m.Coverage)
	}
	if len(m.Objectives) != 0 || len(m.Limitations) == 0 {
		t.Fatalf("empty projection: %+v", m)
	}
	if after := data(t, f.path); string(before) != string(after) {
		t.Fatal("metrics mutated structured state")
	}
}

func TestMetricsReportRecordedUsageAndCoverage(t *testing.T) {
	f := setup(t)
	in, out := int64(10), int64(4)
	cost := &agentprotocol.Cost{Amount: 0.5, Currency: "USD", Basis: "list price", AsOf: "2026-12-23"}
	err := f.store.Update("test", "seed-result-usage", func(s *state.Snapshot) error {
		s.Objectives["o"] = state.Objective{ID: "o", Status: "ACTIVE"}
		s.Tasks["o::t"] = state.Task{ID: "t", ObjectiveID: "o", Status: "COMPLETE", AssignmentGeneration: 1, SessionID: "managed-session", ResultID: "o::t::1"}
		s.Results["o::t::1"] = state.ResultRecord{ID: "o::t::1", ObjectiveID: "o", TaskID: "t", SessionID: "managed-session", AssignmentGeneration: 1, Branch: "b", HeadSHA: "head", Validation: "pass", RecordedUTC: "2026-12-23T10:00:00Z", Usage: &agentprotocol.Usage{InputTokens: &in, OutputTokens: &out, Source: "test", Cost: cost}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	r, err := Open(f.root, fixedOptions())
	if err != nil {
		t.Fatal(err)
	}
	m, err := r.Metrics(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Objectives) != 1 {
		t.Fatalf("objectives: %+v", m.Objectives)
	}
	o := m.Objectives[0]
	if o.Usage == nil || o.Usage.InputTokens == nil || *o.Usage.InputTokens != 10 || o.Usage.OutputTokens == nil || *o.Usage.OutputTokens != 4 || o.Usage.CachedTokens != nil {
		t.Fatalf("token aggregation invented or dropped values: %+v", o.Usage)
	}
	if o.Cost == nil || o.Cost.Amount != 0.5 || o.Cost.Currency != "USD" {
		t.Fatalf("cost aggregation: %+v", o.Cost)
	}
	if m.Coverage.TokenUsage != Available || m.Coverage.Cost != Available {
		t.Fatalf("coverage with a fully reporting result: %+v", m.Coverage)
	}
}

func TestMetricsLatencyUsesOnlyRecordedIntervals(t *testing.T) {
	m := projectMetrics(Snapshot{
		ObservedAt: time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC),
		Objectives: []Objective{{ID: "o", ReviewStatus: "APPROVED", ReviewDecidedAt: "2026-12-23T10:10:00Z"}},
		Tasks: []Task{
			{Assignment: Assignment{ObjectiveID: "o", TaskID: "t1"}, Result: &Result{RecordedAt: "2026-12-23T10:05:00Z"}, ValidationMeasuredMS: 4000,
				Timing: StageTiming{ReservedAt: "2026-12-23T10:00:00Z", PreparedAt: "2026-12-23T10:00:05Z", SentAt: "2026-12-23T10:00:10Z", AcceptedAt: "2026-12-23T10:00:20Z", ReportedAt: "2026-12-23T10:02:20Z", ValidatedAt: "2026-12-23T10:02:25Z", FinishedAt: "2026-12-23T10:02:30Z"}},
			// Only the queue interval is recorded for this one.
			{Assignment: Assignment{ObjectiveID: "o", TaskID: "t2"}, Timing: StageTiming{ReservedAt: "2026-12-23T10:00:00Z", PreparedAt: "2026-12-23T10:00:20Z", SentAt: "2026-12-23T10:00:30Z"}},
		},
	})
	o := m.Objectives[0]
	check := func(name string, got StageLatency, median, max float64, samples int) {
		t.Helper()
		if got.Samples != samples || got.MedianSeconds == nil || *got.MedianSeconds != median || got.MaxSeconds == nil || *got.MaxSeconds != max {
			t.Fatalf("%s latency: %+v", name, got)
		}
	}
	check("queue", o.Latency.QueueWait, 20, 30, 2)
	check("setup", o.Latency.Setup, 12.5, 20, 2)
	check("dispatch", o.Latency.Dispatch, 7.5, 10, 2)
	check("execution", o.Latency.Execution, 120, 120, 1)
	check("validation", o.Latency.Validation, 5, 5, 1)
	check("collection", o.Latency.Collection, 5, 5, 1)
	check("validation measured", o.Latency.ValidationMeasured, 4, 4, 1)
	check("review", o.Latency.ReviewWait, 300, 300, 1)
}

func TestMetricsReliabilityQualityAndThroughput(t *testing.T) {
	f := setup(t)
	err := f.store.Update("test", "seed-history", func(s *state.Snapshot) error {
		s.Objectives["o"] = state.Objective{ID: "o", Status: "ACTIVE"}
		s.Reviews["o"] = state.Review{ObjectiveID: "o", Status: "APPROVED", DecidedUTC: "2026-12-23T12:00:00Z"}
		s.Tasks["o::t1"] = state.Task{ID: "t1", ObjectiveID: "o", Status: "COMPLETE", Attempt: 1, AssignmentGeneration: 1, SessionID: "s1", ResultID: "o::t1::1"}
		s.Tasks["o::t2"] = state.Task{ID: "t2", ObjectiveID: "o", Status: "COMPLETE", Attempt: 2, AssignmentGeneration: 2, SessionID: "s2", ResultID: "o::t2::2",
			AssignmentHistory: []state.AssignmentHistory{{Attempt: 1, AssignmentGeneration: 1, SessionID: "s2"}}}
		s.Tasks["o::t3"] = state.Task{ID: "t3", ObjectiveID: "o", Status: "BLOCKED", Attempt: 3, AssignmentGeneration: 3, Blocker: "waiting"}
		s.Results["o::t1::1"] = state.ResultRecord{ID: "o::t1::1", ObjectiveID: "o", TaskID: "t1", SessionID: "s1", AssignmentGeneration: 1, Branch: "b1", HeadSHA: "h1", Validation: "pass", RecordedUTC: "2026-12-23T10:00:00Z"}
		s.Results["o::t2::2"] = state.ResultRecord{ID: "o::t2::2", ObjectiveID: "o", TaskID: "t2", SessionID: "s2", AssignmentGeneration: 2, Branch: "b2", HeadSHA: "h2", Validation: "pass", RecordedUTC: "2026-12-23T11:00:00Z"}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	r, err := Open(f.root, fixedOptions())
	if err != nil {
		t.Fatal(err)
	}
	m, err := r.Metrics(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	o := m.Objectives[0]
	if o.Reliability.Retries != 3 || o.Reliability.Reassignments != 1 || o.Reliability.BlockedTasks != 1 || o.Reliability.FailedDispatches != 0 {
		t.Fatalf("reliability: %+v", o.Reliability)
	}
	if o.Quality.Accepted != 2 || o.Quality.FirstPassAccepted != 1 || o.Quality.FirstPassRate == nil || *o.Quality.FirstPassRate != 0.5 || o.Quality.ReviewOutcome != "APPROVED" {
		t.Fatalf("quality: %+v", o.Quality)
	}
	if o.Throughput.AcceptedTasks != 2 || o.Throughput.SpanHours != 1 || o.Throughput.TasksPerHour == nil || *o.Throughput.TasksPerHour != 2 {
		t.Fatalf("throughput: %+v", o.Throughput)
	}
}

func TestMetricsDistinguishZeroFromUnknown(t *testing.T) {
	zero := int64(0)
	m := projectMetrics(Snapshot{
		ObservedAt: time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC),
		Objectives: []Objective{{ID: "o"}},
		Tasks: []Task{
			// A prompt/managed-style task with no report: unknown, not zero.
			{Assignment: Assignment{ObjectiveID: "o", TaskID: "unknown"}, Result: &Result{RecordedAt: "2026-12-23T10:05:00Z"}},
			// An attached report that explicitly said zero.
			{Assignment: Assignment{ObjectiveID: "o", TaskID: "reported"}, Result: &Result{RecordedAt: "2026-12-23T10:00:00Z", Usage: &agentprotocol.Usage{InputTokens: &zero, OutputTokens: &zero, Source: "attached-envelope"}}},
		},
	})
	o := m.Objectives[0]
	if o.Usage == nil || o.Usage.InputTokens == nil || *o.Usage.InputTokens != 0 || o.Usage.OutputTokens == nil || *o.Usage.OutputTokens != 0 {
		t.Fatalf("a reported zero must survive as zero: %+v", o.Usage)
	}
	if m.Coverage.TokenUsage != Partial {
		t.Fatalf("one of two results reported usage, so coverage is PARTIAL: %+v", m.Coverage)
	}
}

func TestMetricsReplayIsStable(t *testing.T) {
	snap := Snapshot{
		ObservedAt: time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC),
		Objectives: []Objective{{ID: "o", Status: "APPROVED", ReviewStatus: "APPROVED", ReviewDecidedAt: "2026-12-23T12:00:00Z"}},
		Tasks: []Task{
			{Assignment: Assignment{ObjectiveID: "o", TaskID: "t1"}, Attempt: 2, Status: "COMPLETE", History: []History{{Assignment: Assignment{ObjectiveID: "o", TaskID: "t1"}}},
				Result: &Result{RecordedAt: "2026-12-23T10:00:00Z"}, Timing: StageTiming{ReservedAt: "2026-12-23T09:00:00Z", SentAt: "2026-12-23T09:01:00Z", AcceptedAt: "2026-12-23T09:02:00Z", ReportedAt: "2026-12-23T09:30:00Z", ValidatedAt: "2026-12-23T09:31:00Z", FinishedAt: "2026-12-23T09:32:00Z"}},
		},
		Audit: []Audit{{Actor: "ORCHESTRATOR", Operation: "collect-result", Revision: 3, At: "2026-12-23T09:32:00Z"}},
	}
	first := projectMetrics(snap)
	second := projectMetrics(snap)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("replaying the same handoff changed totals:\n%+v\n%+v", first, second)
	}
}

func TestMetricsReportPausedElapsedSeparatelyFromMeasuredWork(t *testing.T) {
	m := projectMetrics(Snapshot{
		ObservedAt: time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC),
		Objectives: []Objective{{ID: "o"}},
		Tasks: []Task{{Assignment: Assignment{ObjectiveID: "o", TaskID: "t"}, ValidationMeasuredMS: 4000,
			// Two hours elapsed (a pause dominates); Go measured four seconds.
			Timing: StageTiming{AcceptedAt: "2026-12-23T10:00:00Z", ReportedAt: "2026-12-23T12:00:00Z", ValidatedAt: "2026-12-23T12:00:04Z", FinishedAt: "2026-12-23T12:00:05Z"}}},
	})
	o := m.Objectives[0]
	if o.Latency.Execution.Samples != 1 || *o.Latency.Execution.MedianSeconds != 7200 {
		t.Fatalf("elapsed execution: %+v", o.Latency.Execution)
	}
	if o.Latency.ValidationMeasured.Samples != 1 || *o.Latency.ValidationMeasured.MedianSeconds != 4 {
		t.Fatalf("measured work: %+v", o.Latency.ValidationMeasured)
	}
	if o.Latency.Validation.Samples != 1 || *o.Latency.Validation.MedianSeconds != 4 {
		t.Fatalf("validation interval: %+v", o.Latency.Validation)
	}
}

func TestMetricsEstimateCalibration(t *testing.T) {
	m := projectMetrics(Snapshot{
		ObservedAt: time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC),
		Objectives: []Objective{{ID: "o"}},
		Tasks: []Task{
			// Actual 30m against 20/40: error 10, within p90.
			{Assignment: Assignment{ObjectiveID: "o", TaskID: "t1"}, Estimate: &Effort{P50Minutes: 20, P90Minutes: 40},
				Timing: StageTiming{ReservedAt: "2026-12-23T10:00:00Z", FinishedAt: "2026-12-23T10:30:00Z"}},
			// Actual 100m against 20/40: error 80, outside p90.
			{Assignment: Assignment{ObjectiveID: "o", TaskID: "t2"}, Estimate: &Effort{P50Minutes: 20, P90Minutes: 40},
				Timing: StageTiming{ReservedAt: "2026-12-23T10:00:00Z", FinishedAt: "2026-12-23T11:40:00Z"}},
			// No estimate or no timing: excluded, not counted as zero error.
			{Assignment: Assignment{ObjectiveID: "o", TaskID: "t3"}, Timing: StageTiming{ReservedAt: "2026-12-23T10:00:00Z", FinishedAt: "2026-12-23T10:05:00Z"}},
			{Assignment: Assignment{ObjectiveID: "o", TaskID: "t4"}, Estimate: &Effort{P50Minutes: 1, P90Minutes: 2}},
		},
	})
	c := m.Objectives[0].Calibration
	if c.Samples != 2 || c.MedianAbsErrorMinutes == nil || *c.MedianAbsErrorMinutes != 45 || c.WithinP90Share == nil || *c.WithinP90Share != 0.5 {
		t.Fatalf("calibration: %+v", c)
	}
}

func TestMetricsAggregatesAssignment(t *testing.T) {
	f := setup(t)
	ref := f.agent(t, "future-a", "session-a", agentprotocol.RoleWorker)
	f.acquire(t, ref)
	r, err := Open(f.root, fixedOptions())
	if err != nil {
		t.Fatal(err)
	}
	m, err := r.Metrics(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Objectives) != 1 {
		t.Fatalf("objectives: %+v", m.Objectives)
	}
	o := m.Objectives[0]
	if o.ObjectiveID != "objective" || o.Tasks != 1 || o.Attempts == 0 || o.MaxGeneration == 0 || o.TasksByStatus["ASSIGNED"] != 1 {
		t.Fatalf("objective metrics: %+v", o)
	}
	if o.Usage != nil || o.Cost != nil {
		t.Fatal("usage and cost must stay null until recorded")
	}
	if m.System.ActiveAssignments != 1 || m.System.AuditEvents == 0 || len(m.System.EventsByOperation) == 0 {
		t.Fatalf("system metrics: %+v", m.System)
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"usage":null`) || !strings.Contains(string(b), `"cost":null`) {
		t.Fatalf("null metrics must serialize as null: %s", b)
	}
}
