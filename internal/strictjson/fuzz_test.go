package strictjson

import "testing"

type fuzzRecord struct {
	Name  string     `json:"name"`
	Items []fuzzItem `json:"items"`
	Count int        `json:"count"`
}

type fuzzItem struct {
	ID    string  `json:"id"`
	Value float64 `json:"value"`
}

func FuzzDecode(f *testing.F) {
	for _, seed := range []string{
		`{}`,
		`{"name":"a","items":[{"id":"x","value":1}],"count":2}`,
		`{"name":"a","name":"b"}`,
		`{"unknown":1}`,
		`{"items":[`,
		`[]`,
		`"text"`,
		`null`,
		`{"name":"\ud800"}`,
	} {
		f.Add([]byte(seed))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var record fuzzRecord
		_ = Decode(data, &record)
		var generic map[string]any
		_ = Decode(data, &generic)
	})
}

func BenchmarkDecode(b *testing.B) {
	payload := []byte(`{"name":"week-29","count":3,"items":[{"id":"a","value":1.5},{"id":"b","value":2.5},{"id":"c","value":3.5}]}`)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		var record fuzzRecord
		if err := Decode(payload, &record); err != nil {
			b.Fatal(err)
		}
	}
}
