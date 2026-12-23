package controller

import (
	"reflect"
	"testing"

	"github.com/eeyung1/multi-agent-orchestrator/internal/agentprotocol"
	"github.com/eeyung1/multi-agent-orchestrator/internal/state"
)

func tokenInt(n int64) *int64 { return &n }

func usageOf(in, out int64) *agentprotocol.Usage {
	return &agentprotocol.Usage{InputTokens: tokenInt(in), OutputTokens: tokenInt(out), Source: "test"}
}

func TestAdvisoryLeaseIsUncappedWithoutHistory(t *testing.T) {
	s := state.Snapshot{Tasks: map[string]state.Task{"o::t": {ID: "t", ObjectiveID: "o", Capability: "coding"}}, Results: map[string]state.ResultRecord{}}
	a := advisoryLease(s, s.Tasks["o::t"])
	if a.Decision != "UNCAPPED" || a.Estimate != nil || a.Limit != 0 || a.Samples != 0 {
		t.Fatalf("cold start invented a budget: %+v", a)
	}
}

func TestAdvisoryLeaseUsesReportedSamplesOnly(t *testing.T) {
	s := state.Snapshot{
		Tasks: map[string]state.Task{
			"o::t":    {ID: "t", ObjectiveID: "o", Capability: "coding"},
			"o::a":    {ID: "a", ObjectiveID: "o", Capability: "coding"},
			"o::b":    {ID: "b", ObjectiveID: "o", Capability: "coding"},
			"o::docs": {ID: "docs", ObjectiveID: "o", Capability: "writing"},
			"p::x":    {ID: "x", ObjectiveID: "p", Capability: "coding"},
		},
		Results: map[string]state.ResultRecord{
			"o::a::1":    {ID: "o::a::1", ObjectiveID: "o", TaskID: "a", Usage: usageOf(100, 20)},
			"o::b::1":    {ID: "o::b::1", ObjectiveID: "o", TaskID: "b", Usage: usageOf(200, 40)},
			"o::docs::1": {ID: "o::docs::1", ObjectiveID: "o", TaskID: "docs", Usage: usageOf(900, 900)},
			"p::x::1":    {ID: "p::x::1", ObjectiveID: "p", TaskID: "x", Usage: usageOf(900, 900)},
			"o::a::2":    {ID: "o::a::2", ObjectiveID: "o", TaskID: "a"}, // unreported, not zero
		},
	}
	a := advisoryLease(s, s.Tasks["o::t"])
	if a.Samples != 2 || a.Estimate == nil || *a.Estimate != 240 || a.Limit != 240 {
		t.Fatalf("samples/estimate: %+v", a)
	}
	if a.Decision != "PROCEED" || a.Spent != 0 {
		t.Fatalf("fresh attempt decision: %+v", a)
	}
}

func TestAdvisoryLeaseDecisionAndSpend(t *testing.T) {
	current := &state.WorkerDispatch{Usage: usageOf(60, 0)}
	s := state.Snapshot{
		Tasks: map[string]state.Task{
			"o::t": {ID: "t", ObjectiveID: "o", Capability: "coding", WorkerDispatch: current,
				AssignmentHistory: []state.AssignmentHistory{{WorkerDispatch: &state.WorkerDispatch{Usage: usageOf(200, 40)}}}},
			"o::a": {ID: "a", ObjectiveID: "o", Capability: "coding"},
		},
		Results: map[string]state.ResultRecord{
			"o::a::1": {ID: "o::a::1", ObjectiveID: "o", TaskID: "a", Usage: usageOf(200, 40)},
		},
	}
	a := advisoryLease(s, s.Tasks["o::t"])
	if a.Spent != 300 {
		t.Fatalf("spent = %d, want 300", a.Spent)
	}
	if a.Decision != "STOP" {
		t.Fatalf("spent at the p90 limit must report STOP: %+v", a)
	}
	// Advisory means pure: the authoritative task is unchanged.
	if !reflect.DeepEqual(s.Tasks["o::t"], state.Task{ID: "t", ObjectiveID: "o", Capability: "coding", WorkerDispatch: current,
		AssignmentHistory: []state.AssignmentHistory{{WorkerDispatch: &state.WorkerDispatch{Usage: usageOf(200, 40)}}}}) {
		t.Fatal("advisoryLease mutated authoritative state")
	}
}

func TestAdvisoryLeaseWarnsBeforeStopping(t *testing.T) {
	s := state.Snapshot{
		Tasks: map[string]state.Task{
			"o::t": {ID: "t", ObjectiveID: "o", Capability: "coding", WorkerDispatch: &state.WorkerDispatch{Usage: usageOf(180, 0)}},
			"o::a": {ID: "a", ObjectiveID: "o", Capability: "coding"},
		},
		Results: map[string]state.ResultRecord{
			"o::a::1": {ID: "o::a::1", ObjectiveID: "o", TaskID: "a", Usage: usageOf(200, 0)},
		},
	}
	if a := advisoryLease(s, s.Tasks["o::t"]); a.Decision != "CHECKPOINT" {
		t.Fatalf("90%% of the estimate must request a checkpoint: %+v", a)
	}
}
