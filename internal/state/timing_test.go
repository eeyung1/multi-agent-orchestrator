package state

import "testing"

func TestWorkerStageTimingValidation(t *testing.T) {
	complete := WorkerDispatch{
		ReservedUTC: "2026-12-23T10:00:00Z",
		PreparedUTC: "2026-12-23T10:00:01Z",
		SentUTC:     "2026-12-23T10:00:02Z",
		AcceptedUTC: "2026-12-23T10:00:03Z",
		ReportedUTC: "2026-12-23T10:00:04Z",
		FinishedUTC: "2026-12-23T10:00:05Z",
	}
	if err := complete.validateTiming(5); err != nil {
		t.Fatal(err)
	}
	if err := complete.validateTiming(4); err == nil {
		t.Fatal("schema 4 accepted stage timestamps")
	}
	backwards := complete
	backwards.SentUTC = "2026-12-23T09:59:59Z"
	if err := backwards.validateTiming(5); err == nil {
		t.Fatal("out-of-order stage accepted")
	}
	gap := WorkerDispatch{ReservedUTC: complete.ReservedUTC, AcceptedUTC: complete.AcceptedUTC}
	if err := gap.validateTiming(5); err == nil {
		t.Fatal("non-contiguous stage prefix accepted")
	}
	invalid := complete
	invalid.SentUTC = "yesterday"
	if err := invalid.validateTiming(5); err == nil {
		t.Fatal("malformed timestamp accepted")
	}
	if err := (WorkerDispatch{}).validateTiming(5); err != nil {
		t.Fatal("absent timing must stay valid for legacy records")
	}
}

func TestStageIdentityRequiresSchema5(t *testing.T) {
	store, err := Open(t.TempDir(), "repo:test")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Update("test", "record-stage", func(s *Snapshot) error {
		s.Results["r"] = ResultRecord{ID: "r", DispatchID: "dispatch-1"}
		s.Tasks["o::t"] = Task{ID: "t", ObjectiveID: "o", ValidatedHead: "head", ValidationEvidence: "pass", ValidatedUTC: "2026-12-23T10:00:00Z", ValidationDurationMS: 250}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s, err := store.Read()
	if err != nil {
		t.Fatal(err)
	}
	if s.Results["r"].DispatchID != "dispatch-1" || s.Tasks["o::t"].ValidatedUTC == "" || s.Tasks["o::t"].ValidationDurationMS != 250 {
		t.Fatal("stage identity was not persisted")
	}
	s.Authority.Schema = 4
	writeFixture(t, store.path, s)
	if _, err := Open(store.primary, "repo:test"); err == nil {
		t.Fatal("stage identity was accepted under schema 4")
	}
}
