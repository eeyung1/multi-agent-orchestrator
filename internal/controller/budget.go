package controller

import (
	"fmt"

	"github.com/eeyung1/multi-agent-orchestrator/internal/agentprotocol"
	"github.com/eeyung1/multi-agent-orchestrator/internal/budget"
	"github.com/eeyung1/multi-agent-orchestrator/internal/state"
)

// BudgetAdvisory is informational context handed to a worker. It never gates
// dispatch, acceptance or validation; no estimate can kill a task, and a worker
// cannot raise its own limit. A budget stop is reported, not enforced, until
// usage and acceptance data are reliable.
type BudgetAdvisory struct {
	Estimate   *int   `json:"estimated_tokens,omitempty"`
	Limit      int    `json:"limit,omitempty"`
	Spent      int    `json:"spent"`
	Decision   string `json:"decision"`
	Extensions int    `json:"extensions,omitempty"`
	Samples    int    `json:"samples"`
	Basis      string `json:"basis"`
}

const budgetPercentile = 0.9

// advisoryLease derives a p90 token lease for one task from recorded usage of
// results in the same objective and capability. Unreported usage is excluded,
// never counted as zero. With no history the lease is explicitly UNCAPPED so a
// cold start invents no limit.
func advisoryLease(s state.Snapshot, t state.Task) *BudgetAdvisory {
	var samples []int
	for _, r := range s.Results {
		if r.ObjectiveID != t.ObjectiveID || r.Usage == nil {
			continue
		}
		owner, ok := s.Tasks[t.ObjectiveID+"::"+r.TaskID]
		if !ok || owner.Capability != t.Capability {
			continue
		}
		if n, ok := usageTokens(*r.Usage); ok {
			samples = append(samples, n)
		}
	}
	a := &BudgetAdvisory{Spent: spentTokens(t), Samples: len(samples)}
	estimate, ok := budget.Estimate(samples, budgetPercentile)
	if !ok {
		a.Decision = "UNCAPPED"
		a.Basis = "no recorded token usage for this objective and capability; budget is advisory and uncapped"
		return a
	}
	a.Estimate, a.Limit = &estimate, estimate
	a.Decision = string(budget.Lease{Estimate: estimate, Limit: estimate, Spent: a.Spent}.Decide())
	a.Basis = fmt.Sprintf("p90 of %d recorded results (objective %s, capability %s); advisory only", len(samples), t.ObjectiveID, t.Capability)
	return a
}

// usageTokens sums only reported token fields. Cost alone is not a token count,
// and a missing field is unknown rather than zero.
func usageTokens(u agentprotocol.Usage) (int, bool) {
	if u.InputTokens == nil && u.OutputTokens == nil {
		return 0, false
	}
	n := 0
	if u.InputTokens != nil {
		n += int(*u.InputTokens)
	}
	if u.OutputTokens != nil {
		n += int(*u.OutputTokens)
	}
	return n, true
}

// spentTokens counts only usage already recorded for this task's attempts.
func spentTokens(t state.Task) int {
	total := 0
	for _, h := range t.AssignmentHistory {
		if h.WorkerDispatch != nil && h.WorkerDispatch.Usage != nil {
			if n, ok := usageTokens(*h.WorkerDispatch.Usage); ok {
				total += n
			}
		}
	}
	if d := t.WorkerDispatch; d != nil && d.Usage != nil {
		if n, ok := usageTokens(*d.Usage); ok {
			total += n
		}
	}
	return total
}
