package operations

import (
	"testing"

	"github.com/eeyung1/multi-agent-orchestrator/internal/state"
)

func TestStatusETARangeAndOpenWaits(t *testing.T) {
	f := setup(t)
	err := f.store.Update("test", "seed-estimates", func(s *state.Snapshot) error {
		s.Objectives["o"] = state.Objective{ID: "o", Status: "ACTIVE", AuthorizedBy: "human"}
		s.Tasks["o::a"] = state.Task{ID: "a", ObjectiveID: "o", Status: "PENDING",
			EstimateP50Minutes: 10, EstimateP90Minutes: 20, EstimateBasis: "two files", EstimateConfidence: "LOW"}
		s.Tasks["o::b"] = state.Task{ID: "b", ObjectiveID: "o", Status: "PENDING", DependsOn: []string{"a"},
			EstimateP50Minutes: 5, EstimateP90Minutes: 10, EstimateBasis: "one test", EstimateConfidence: "MEDIUM"}
		// Unestimated work is counted and shown, never silently treated as free.
		s.Tasks["o::c"] = state.Task{ID: "c", ObjectiveID: "o", Status: "PENDING"}
		// A blocked task is an open wait, not permission to keep going.
		s.Tasks["o::d"] = state.Task{ID: "d", ObjectiveID: "o", Status: "BLOCKED", AssignmentGeneration: 1, Blocker: "owner input required",
			EstimateP50Minutes: 1, EstimateP90Minutes: 2, EstimateBasis: "tiny", EstimateConfidence: "LOW"}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	v := capture(t, f.root, fixedOptions())
	if len(v.Objectives) != 1 || v.Objectives[0].ETA == nil {
		t.Fatalf("missing ETA: %+v", v.Objectives)
	}
	eta := v.Objectives[0].ETA
	// Critical path b depends on a: 10+5 / 20+10.
	if eta.P50Minutes != 15 || eta.P90Minutes != 30 || eta.Unestimated != 1 {
		t.Fatalf("ETA range: %+v", eta)
	}
	if len(eta.OpenWaits) != 1 || eta.OpenWaits[0] != "task d is BLOCKED: owner input required" {
		t.Fatalf("open waits: %+v", eta.OpenWaits)
	}
	var task Task
	for _, candidate := range v.Tasks {
		if candidate.Assignment.TaskID == "a" {
			task = candidate
		}
	}
	if task.Estimate == nil || task.Estimate.P90Minutes != 20 || task.Estimate.Basis != "two files" {
		t.Fatalf("task estimate not projected: %+v", task.Estimate)
	}
}

func TestStatusETAExcludesCompletedDependencies(t *testing.T) {
	f := setup(t)
	err := f.store.Update("test", "seed-complete-dep", func(s *state.Snapshot) error {
		s.Objectives["o"] = state.Objective{ID: "o", Status: "ACTIVE", AuthorizedBy: "human"}
		// Completed dependency should NOT contribute to remaining ETA.
		s.Tasks["o::a"] = state.Task{ID: "a", ObjectiveID: "o", Status: "COMPLETE",
			EstimateP50Minutes: 10, EstimateP90Minutes: 20, EstimateBasis: "done", EstimateConfidence: "HIGH"}
		// Pending task depends on the completed one — ETA should be just its own estimate.
		s.Tasks["o::b"] = state.Task{ID: "b", ObjectiveID: "o", Status: "PENDING", DependsOn: []string{"a"},
			EstimateP50Minutes: 5, EstimateP90Minutes: 10, EstimateBasis: "pending", EstimateConfidence: "MEDIUM"}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	v := capture(t, f.root, fixedOptions())
	if len(v.Objectives) != 1 || v.Objectives[0].ETA == nil {
		t.Fatalf("missing ETA: %+v", v.Objectives)
	}
	eta := v.Objectives[0].ETA
	// Completed dep a excluded: ETA is just b's estimate 5/10, not 15/30.
	if eta.P50Minutes != 5 || eta.P90Minutes != 10 {
		t.Fatalf("completed dependency should not contribute to ETA: %+v", eta)
	}
}
