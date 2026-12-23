package planning

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Validate checks wire shape only. Repository scope, dependencies, configured
// capabilities/checks, recon and human authorization are checked by Go admission.
func (p Proposal) Validate() error {
	if len(p.Questions) > 32 {
		return errors.New("too many Planner questions")
	}
	for _, q := range p.Questions {
		if strings.TrimSpace(q) == "" || len(q) > 4096 {
			return errors.New("invalid Planner question")
		}
	}
	if len(p.Questions) > 0 {
		return nil
	}
	if strings.TrimSpace(p.Plan.Objective) == "" || len(p.Plan.Tasks) == 0 || len(p.Plan.Tasks) > 512 {
		return errors.New("invalid Planner proposal")
	}
	seen := map[string]bool{}
	for _, t := range p.Plan.Tasks {
		if strings.TrimSpace(t.ID) == "" || strings.TrimSpace(t.Feature) == "" || strings.TrimSpace(t.Scope) == "" || seen[t.ID] {
			return errors.New("invalid Planner task")
		}
		if t.Estimate != nil {
			if err := t.Estimate.Validate(); err != nil {
				return fmt.Errorf("task %s estimate: %w", t.ID, err)
			}
		}
		seen[t.ID] = true
	}
	return nil
}

// Validate bounds an advisory estimate. A zero p90 is not an estimate.
func (e EffortEstimate) Validate() error {
	if e.P90Minutes <= 0 || e.P50Minutes < 0 || e.P50Minutes > e.P90Minutes {
		return errors.New("effort estimate requires 0 <= p50 <= p90 and a positive p90")
	}
	if e.P90Minutes > 60*24*30 {
		return errors.New("effort estimate exceeds 30 days")
	}
	if len(e.Basis) == 0 || len(e.Basis) > 512 || strings.TrimSpace(e.Basis) != e.Basis {
		return errors.New("effort estimate basis must be 1-512 bytes of canonical text")
	}
	if e.Confidence != "LOW" && e.Confidence != "MEDIUM" && e.Confidence != "HIGH" {
		return errors.New("effort estimate confidence must be LOW, MEDIUM or HIGH")
	}
	return nil
}

// PlanDigest omits only the model-suggested objective ID, which Go replaces.
// The complete task plan and exact objective are bound to the response evidence.
func PlanDigest(p Plan) string {
	p.ID = ""
	b, _ := json.Marshal(p)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
