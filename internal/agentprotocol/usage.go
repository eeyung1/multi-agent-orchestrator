package agentprotocol

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

// Usage is provider-reported token accounting attached to a worker report.
// Every metric is optional: nil means the provider did not report it, which is
// deliberately different from a reported zero. Cost is an estimate only when an
// explicit pricing basis is stated; it is never derived from elapsed time.
type Usage struct {
	InputTokens     *int64 `json:"input_tokens"`
	OutputTokens    *int64 `json:"output_tokens"`
	CachedTokens    *int64 `json:"cached_tokens,omitempty"`
	ReasoningTokens *int64 `json:"reasoning_tokens,omitempty"`
	Source          string `json:"source"`
	Cost            *Cost  `json:"cost,omitempty"`
}

// Cost is an estimated monetary cost with the basis that produced it. AsOf
// dates the pricing, so a later reader can tell how stale the estimate is.
type Cost struct {
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
	Basis    string  `json:"pricing_basis"`
	AsOf     string  `json:"as_of"`
}

// Reported reports whether any token metric or cost was supplied. A Usage with
// no values is rejected rather than stored as an empty, misleading record.
func (u Usage) Reported() bool {
	return u.InputTokens != nil || u.OutputTokens != nil || u.CachedTokens != nil ||
		u.ReasoningTokens != nil || u.Cost != nil
}

func (u Usage) Validate() error {
	if err := text("usage.source", u.Source, 128); err != nil {
		return err
	}
	for _, f := range []struct {
		name  string
		value *int64
	}{
		{"input_tokens", u.InputTokens},
		{"output_tokens", u.OutputTokens},
		{"cached_tokens", u.CachedTokens},
		{"reasoning_tokens", u.ReasoningTokens},
	} {
		if f.value != nil && *f.value < 0 {
			return fmt.Errorf("usage.%s must not be negative", f.name)
		}
	}
	if !u.Reported() {
		return errors.New("usage reports no values")
	}
	if u.Cost != nil {
		if err := u.Cost.Validate(); err != nil {
			return err
		}
	}
	return nil
}

func (c Cost) Validate() error {
	if math.IsNaN(c.Amount) || math.IsInf(c.Amount, 0) || c.Amount < 0 {
		return errors.New("cost.amount must be a finite non-negative number")
	}
	if len(c.Currency) != 3 || strings.ToUpper(c.Currency) != c.Currency {
		return errors.New("cost.currency must be an uppercase ISO-4217 code")
	}
	for _, r := range c.Currency {
		if r < 'A' || r > 'Z' {
			return errors.New("cost.currency must be an uppercase ISO-4217 code")
		}
	}
	if err := text("cost.pricing_basis", c.Basis, 256); err != nil {
		return err
	}
	if _, err := time.Parse("2006-01-02", c.AsOf); err != nil {
		if _, err := time.Parse(time.RFC3339, c.AsOf); err != nil {
			return errors.New("cost.as_of must be a date or RFC3339 timestamp")
		}
	}
	return nil
}
