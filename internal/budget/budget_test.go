package budget

import "testing"

func TestEstimateUsesHighPercentileAndColdStart(t *testing.T) {
	if _, ok := Estimate(nil, 0.9); ok {
		t.Fatal("cold start must report no estimate")
	}
	samples := []int{100, 200, 300, 400, 500, 0, -5}
	if got, ok := Estimate(samples, 0.9); !ok || got != 500 {
		t.Fatalf("p90 = %d ok=%t", got, ok)
	}
	if got, _ := Estimate(samples, 0.5); got != 300 {
		t.Fatalf("p50 = %d", got)
	}
}

func TestDecideThresholds(t *testing.T) {
	cases := []struct {
		spent, limit int
		want         Decision
	}{
		{0, 100, Proceed}, {69, 100, Proceed}, {70, 100, Warn},
		{90, 100, Checkpoint}, {100, 100, Stop}, {120, 100, Stop}, {10, 0, Stop},
	}
	for _, c := range cases {
		if got := (Lease{Spent: c.spent, Limit: c.limit}).Decide(); got != c.want {
			t.Fatalf("spent=%d limit=%d: got %s want %s", c.spent, c.limit, got, c.want)
		}
	}
}

func TestExtensionIsBounded(t *testing.T) {
	l := Lease{Limit: 100, MaxExtensions: 2}
	if l.Extend(50, 40) {
		t.Fatal("extension exceeded the objective pool")
	}
	if !l.Extend(50, 1000) || l.Limit != 150 || l.Extensions != 1 {
		t.Fatalf("first extension: %+v", l)
	}
	if !l.Extend(10, 1000) || l.Extensions != 2 {
		t.Fatalf("second extension: %+v", l)
	}
	if l.Extend(10, 1000) {
		t.Fatal("extension count is not enforced")
	}
	if l.Extend(0, 1000) || l.Extend(-5, 1000) {
		t.Fatal("non-positive extension accepted")
	}
}

func TestRemainingNeverNegative(t *testing.T) {
	if got := (Lease{Spent: 120, Limit: 100}).Remaining(); got != 0 {
		t.Fatalf("remaining = %d", got)
	}
}
