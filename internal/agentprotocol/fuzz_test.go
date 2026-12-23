package agentprotocol

import "testing"

func FuzzDecodeEnvelope(f *testing.F) {
	for _, seed := range []string{
		`{}`,
		`{"protocol_version":"orchestrator/v1"}`,
		`{"protocol_version":"orchestrator/v1","type":"heartbeat"}`,
		`{"protocol_version":"orchestrator/v1","type":"heartbeat","agent_id":"a","session_id":"s"}`,
		`[]`,
		`null`,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		e, err := Decode(data, FromAgent)
		if err != nil {
			return
		}
		if _, err := Encode(e); err != nil {
			t.Fatalf("decoded envelope must encode: %v", err)
		}
	})
}
