package strictjson

import "testing"

func TestStructAmbiguityAndCaseSensitiveMapKeys(t *testing.T) {
	type record struct {
		Generation uint64 `json:"session_generation"`
	}
	type snapshot struct {
		Sessions map[string]record `json:"sessions"`
	}
	var got snapshot
	if err := Decode([]byte(`{"sessions":{"Run":{"session_generation":1},"run":{"session_generation":2}}}`), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Sessions) != 2 || got.Sessions["Run"].Generation != 1 || got.Sessions["run"].Generation != 2 {
		t.Fatal("map identities were folded")
	}
	for _, input := range []string{
		`{"sessions":{},"SESSIONS":{}}`,
		`{"sessions":{"run":{"session_generation":1,"SESSION_GENERATION":2}}}`,
		`{"sessions":{"run":{"session_generation":1},"run":{"session_generation":2}}}`,
		`{"sessions":{"run":{"session_generation":1,"authority":true}}}`,
	} {
		if err := Decode([]byte(input), &got); err == nil {
			t.Fatal("accepted ambiguous/unknown state fields")
		}
	}
}

func TestStructCaseInsensitiveDuplicateRejected(t *testing.T) {
	type record struct {
		Name string `json:"name"`
	}
	// Two JSON keys that differ only in case must be rejected when they map
	// to the same struct field via EqualFold.
	if err := Decode([]byte(`{"name":1,"Name":2}`), &record{}); err == nil {
		t.Fatal("case-insensitive duplicate field accepted")
	}
	// Exact duplicates must still be rejected.
	if err := Decode([]byte(`{"name":1,"name":2}`), &record{}); err == nil {
		t.Fatal("exact duplicate field accepted")
	}
	// Distinct fields must still be accepted.
	type twoFields struct {
		Name  string `json:"name"`
		Title string `json:"title"`
	}
	var got twoFields
	if err := Decode([]byte(`{"name":"a","title":"b"}`), &got); err != nil {
		t.Fatal(err)
	}
	if got.Name != "a" || got.Title != "b" {
		t.Fatalf("distinct fields not decoded: %+v", got)
	}
}
