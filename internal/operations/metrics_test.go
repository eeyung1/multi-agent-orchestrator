package operations

import (
	"context"
	"encoding/json"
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
