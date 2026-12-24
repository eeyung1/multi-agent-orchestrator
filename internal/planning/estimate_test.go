package planning

import "testing"

func TestEffortEstimateValidation(t *testing.T) {
	valid := EffortEstimate{P50Minutes: 10, P90Minutes: 20, Basis: "two files and one test", Confidence: "MEDIUM"}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []EffortEstimate{
		{P50Minutes: -1, P90Minutes: 20, Basis: "b", Confidence: "LOW"},
		{P50Minutes: 30, P90Minutes: 20, Basis: "b", Confidence: "LOW"},
		{P50Minutes: 0, P90Minutes: 0, Basis: "b", Confidence: "LOW"},
		{P50Minutes: 1, P90Minutes: 20, Confidence: "LOW"},
		{P50Minutes: 1, P90Minutes: 20, Basis: "b"},
		{P50Minutes: 1, P90Minutes: 20, Basis: "b", Confidence: "CERTAIN"},
		{P50Minutes: 1, P90Minutes: 60 * 24 * 31, Basis: "b", Confidence: "LOW"},
		{P50Minutes: 1, P90Minutes: 20, Basis: " padded ", Confidence: "LOW"},
	} {
		if err := bad.Validate(); err == nil {
			t.Fatalf("invalid estimate accepted: %+v", bad)
		}
	}
}

func TestProposalRejectsInvalidEstimate(t *testing.T) {
	p := Proposal{Plan: Plan{Objective: "o", Tasks: []Task{{ID: "t", Feature: "f", Scope: "s",
		Estimate: &EffortEstimate{P50Minutes: 5, P90Minutes: 1, Basis: "b", Confidence: "LOW"}}}}}
	if err := p.Validate(); err == nil {
		t.Fatal("invalid estimate accepted in a Planner proposal")
	}
	p.Plan.Tasks[0].Estimate = &EffortEstimate{P50Minutes: 5, P90Minutes: 10, Basis: "b", Confidence: "LOW"}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
}
