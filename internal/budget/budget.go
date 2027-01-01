// Package budget decides token-budget leases from recorded history. A budget
// bounds waste; it never decides whether a task succeeded. Acceptance stays
// with validation and human review.
package budget

import "sort"

// Decision is the action for the current spend against a lease.
type Decision string

const (
	Proceed    Decision = "PROCEED"
	Warn       Decision = "WARN"
	Checkpoint Decision = "CHECKPOINT"
	Stop       Decision = "STOP"
)

// Lease is one task's bounded token allowance.
type Lease struct {
	TaskID        string
	Estimate      int // calibrated p75-p90 estimate
	Limit         int // hard cap for this task
	Spent         int
	Extensions    int
	MaxExtensions int
}

// Remaining is never negative.
func (l Lease) Remaining() int {
	if l.Spent >= l.Limit {
		return 0
	}
	return l.Limit - l.Spent
}

// Decide applies soft thresholds. Stop means pause safely and report BLOCKED
// with evidence, never mark the task complete or kill an in-flight edit.
func (l Lease) Decide() Decision {
	if l.Limit <= 0 {
		return Stop
	}
	ratio := float64(l.Spent) / float64(l.Limit)
	switch {
	case ratio >= 1:
		return Stop
	case ratio >= 0.9:
		return Checkpoint
	case ratio >= 0.7:
		return Warn
	default:
		return Proceed
	}
}

// Extend grants extra tokens only within the objective's remaining pool and the
// task's extension count. It reports whether the lease changed.
func (l *Lease) Extend(extra, objectiveRemaining int) bool {
	if extra <= 0 || objectiveRemaining < extra || l.Extensions >= l.MaxExtensions {
		return false
	}
	l.Limit += extra
	l.Extensions++
	return true
}

// Estimate returns the percentile (0-1) of historical token samples, rounded
// up. ok is false with no history, so callers can start uncapped instead of
// inventing a number.
func Estimate(samples []int, percentile float64) (int, bool) {
	values := make([]int, 0, len(samples))
	for _, s := range samples {
		if s > 0 {
			values = append(values, s)
		}
	}
	if len(values) == 0 {
		return 0, false
	}
	if percentile <= 0 {
		percentile = 0.5
	}
	if percentile > 1 {
		percentile = 1
	}
	sort.Ints(values)
	index := int(float64(len(values))*percentile+0.999) - 1 // nearest rank, rounded up
	if index < 0 {
		index = 0
	}
	if index >= len(values) {
		index = len(values) - 1
	}
	return values[index], true
}
