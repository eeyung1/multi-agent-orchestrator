package agentprotocol

import (
	"strings"
	"testing"
)

func tokens(n int64) *int64 { return &n }

func TestUsageDistinguishesUnknownFromZero(t *testing.T) {
	zero := tokens(0)
	u := Usage{InputTokens: zero, Source: "worker-envelope"}
	if err := u.Validate(); err != nil {
		t.Fatal(err)
	}
	if !u.Reported() || u.OutputTokens != nil {
		t.Fatal("a reported zero must be preserved while an absent metric stays nil")
	}
	if err := (Usage{Source: "worker-envelope"}).Validate(); err == nil {
		t.Fatal("empty usage accepted")
	}
	if err := (Usage{InputTokens: tokens(-1), Source: "worker-envelope"}).Validate(); err == nil {
		t.Fatal("negative tokens accepted")
	}
	if err := (Usage{InputTokens: zero}).Validate(); err == nil {
		t.Fatal("usage without provenance accepted")
	}
}

func TestCostRequiresBasisCurrencyAndDate(t *testing.T) {
	valid := Cost{Amount: 1.25, Currency: "USD", Basis: "provider list price", AsOf: "2026-12-23"}
	if err := valid.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []Cost{
		{Amount: -1, Currency: "USD", Basis: "b", AsOf: "2026-12-23"},
		{Amount: 1, Currency: "usd", Basis: "b", AsOf: "2026-12-23"},
		{Amount: 1, Currency: "USD", Basis: "", AsOf: "2026-12-23"},
		{Amount: 1, Currency: "USD", Basis: "b", AsOf: "yesterday"},
	} {
		if err := bad.Validate(); err == nil {
			t.Fatalf("invalid cost accepted: %+v", bad)
		}
	}
}

func TestUsageOnlyOnV4WorkerReports(t *testing.T) {
	correlation := WorkerCorrelation{ObjectiveID: "o", TaskID: "t", Generation: 1, DispatchID: "d"}
	base := Envelope{ProtocolVersion: Version4, Type: WorkerResult, AgentID: "agent", SessionID: "session",
		Work:  &WorkerMessage{Correlation: correlation, Detail: "done"},
		Usage: &Usage{InputTokens: tokens(10), OutputTokens: tokens(5), Source: "worker-envelope"}}
	if err := base.Validate(); err != nil {
		t.Fatal(err)
	}
	encoded, err := Encode(base)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := Decode(encoded, FromAgent)
	if err != nil {
		t.Fatal(err)
	}
	if decoded.Usage == nil || *decoded.Usage.InputTokens != 10 {
		t.Fatalf("usage did not round-trip: %+v", decoded.Usage)
	}

	notV4 := base
	notV4.ProtocolVersion = Version3
	notV4.Work = nil
	notV4.Type = Result
	notV4.Detail = "done"
	if err := notV4.Validate(); err == nil {
		t.Fatal("usage accepted on a non-v4 message")
	}

	acceptance := base
	acceptance.Type = WorkerAcceptance
	yes := true
	acceptance.Work = &WorkerMessage{Correlation: correlation, Accepted: &yes}
	acceptance.Detail = ""
	if err := acceptance.Validate(); err == nil {
		t.Fatal("usage accepted on worker acceptance")
	}

	// An older strict reader must reject the field rather than ignore it.
	legacy := `{"protocol_version":"orchestrator-agent/v3","type":"result","agent_id":"agent","session_id":"session","detail":"done","usage":{"input_tokens":10,"output_tokens":5,"source":"worker-envelope"}}`
	if _, err := Decode([]byte(legacy), FromAgent); err == nil || !strings.Contains(err.Error(), "usage requires v4") {
		t.Fatalf("usage on a downgraded envelope was not rejected: %v", err)
	}
}
