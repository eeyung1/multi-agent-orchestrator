package locking

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAcquireInspectRelease(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	l, err := AcquireFor(path, "unit-test")
	if err != nil {
		t.Fatal(err)
	}
	h, known, err := Inspect(path)
	if err != nil || !known || h.AcquisitionID != l.Holder().AcquisitionID || h.Operation != "unit-test" || h.PID != os.Getpid() {
		t.Fatalf("inspect: %+v known=%t err=%v", h, known, err)
	}
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
	if err := l.Release(); err != nil {
		t.Fatalf("repeated release must be harmless: %v", err)
	}
	if _, known, _ := Inspect(path); known {
		t.Fatal("lock metadata survived release")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("lock directory survived release")
	}
}

func TestContentionNeverTakesOver(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	first, err := AcquireFor(path, "first")
	if err != nil {
		t.Fatal(err)
	}
	defer first.Release()
	start := time.Now()
	if _, err := AcquireFor(path, "second"); !errors.Is(err, ErrLocked) {
		t.Fatalf("expected ErrLocked, got %v", err)
	}
	if time.Since(start) < 500*time.Millisecond {
		t.Fatal("contention did not wait for its bounded deadline")
	}
	h, known, _ := Inspect(path)
	if !known || h.AcquisitionID != first.Holder().AcquisitionID {
		t.Fatal("contender took over the lock")
	}
}

func TestAcquireWaitsPastOneSecondContention(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	first, err := AcquireFor(path, "first")
	if err != nil {
		t.Fatal(err)
	}
	released := make(chan struct{})
	go func() {
		time.Sleep(1200 * time.Millisecond)
		_ = first.Release()
		close(released)
	}()

	second, err := AcquireFor(path, "second")
	if err != nil {
		t.Fatal(err)
	}
	<-released
	if err := second.Release(); err != nil {
		t.Fatal(err)
	}
}

func TestReleaseRejectsChangedOwnership(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	l, err := AcquireFor(path, "first")
	if err != nil {
		t.Fatal(err)
	}
	if err := writeHolder(path, Holder{AcquisitionID: "other", Host: "h", PID: 1, Operation: "intruder"}); err != nil {
		t.Fatal(err)
	}
	if err := l.Release(); !errors.Is(err, ErrOwnership) {
		t.Fatalf("expected ErrOwnership, got %v", err)
	}
	if h, known, _ := Inspect(path); !known || h.AcquisitionID != "other" {
		t.Fatal("release removed a lock it no longer owned")
	}
}

func TestLegacyLockIsAmbiguousAndNeverAgedOut(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, known, err := Inspect(path); known || err != nil {
		t.Fatalf("legacy lock should be unknown: known=%t err=%v", known, err)
	}
	if _, err := AcquireFor(path, "x"); !errors.Is(err, ErrLocked) {
		t.Fatalf("expected ErrLocked, got %v", err)
	}
	if _, err := Recover(path, "anything", true); !errors.Is(err, ErrUnsafeRecovery) {
		t.Fatalf("expected ErrUnsafeRecovery, got %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal("ambiguous lock was removed")
	}
}

func TestInterruptedMetadataPublication(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	l, err := AcquireFor(path, "interrupted")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(path, holderFile)); err != nil {
		t.Fatal(err)
	}
	if err := l.Release(); !errors.Is(err, ErrOwnership) {
		t.Fatalf("release without metadata must refuse, got %v", err)
	}
	if _, err := Recover(path, l.Holder().AcquisitionID, true); !errors.Is(err, ErrUnsafeRecovery) {
		t.Fatalf("recovery without metadata must refuse, got %v", err)
	}
}

func TestRecoverGuards(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lock")
	l, err := AcquireFor(path, "live")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Recover(path, l.Holder().AcquisitionID, false); !errors.Is(err, ErrUnsafeRecovery) {
		t.Fatalf("recovery without confirmation: %v", err)
	}
	if _, err := Recover(path, l.Holder().AcquisitionID, true); !errors.Is(err, ErrUnsafeRecovery) {
		t.Fatalf("recovery of a live holder must refuse: %v", err)
	}
	if _, err := Recover(path, "wrong", true); !errors.Is(err, ErrUnsafeRecovery) {
		t.Fatalf("recovery with wrong acquisition: %v", err)
	}
	_ = l.Release()

	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	remote := Holder{AcquisitionID: "remote", Host: "another-host", PID: 999999, Operation: "remote"}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeHolder(path, remote); err != nil {
		t.Fatal(err)
	}
	if _, err := Recover(path, "remote", true); !errors.Is(err, ErrUnsafeRecovery) {
		t.Fatalf("remote holder must refuse: %v", err)
	}

	dead := Holder{AcquisitionID: "dead", Host: host, PID: 999999, Operation: "dead"}
	if err := writeHolder(path, dead); err != nil {
		t.Fatal(err)
	}
	got, err := Recover(path, "dead", true)
	if err != nil || got.AcquisitionID != "dead" {
		t.Fatalf("dead local holder: %+v %v", got, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("recovered lock still exists")
	}
}

func TestLockOrderRejectsReversedAcquisition(t *testing.T) {
	// The tracker is process-global; clear any residue from earlier tests.
	lockOrder.mu.Lock()
	lockOrder.held = make(map[string]int)
	lockOrder.mu.Unlock()

	coordPath := filepath.Join(t.TempDir(), ".agent-coordination-lock")
	statePath := filepath.Join(t.TempDir(), ".orchestrator-state-lock")

	// Reversed order: coordination held, then attempt to acquire state.
	// Production AcquireFor does not block acquisitions; the exported
	// CheckOrder helper reports that acquiring state while holding
	// coordination would reverse the documented lock order.
	first, err := AcquireFor(coordPath, "coordination")
	if err != nil {
		t.Fatal(err)
	}
	defer first.Release()

	if err := CheckOrder(statePath); err == nil {
		t.Fatal("expected CheckOrder to flag reversed lock order (state after coordination)")
	} else if !strings.Contains(err.Error(), "reversed lock order") {
		t.Fatalf("expected reversed lock order error, got: %v", err)
	}
	// Correct order (coordination only) is permitted.
	if err := CheckOrder(coordPath); err != nil {
		t.Fatalf("coordination acquisition should be permitted: %v", err)
	}
}

func TestLockOrderPermitsCorrectOrder(t *testing.T) {
	// The tracker is process-global; clear any residue from earlier tests.
	lockOrder.mu.Lock()
	lockOrder.held = make(map[string]int)
	lockOrder.mu.Unlock()

	coordPath := filepath.Join(t.TempDir(), ".agent-coordination-lock")
	statePath := filepath.Join(t.TempDir(), ".orchestrator-state-lock")

	// Correct order: state held, then acquire coordination — must succeed.
	first, err := AcquireFor(statePath, "state")
	if err != nil {
		t.Fatal(err)
	}
	second, err := AcquireFor(coordPath, "coordination")
	if err != nil {
		first.Release()
		t.Fatalf("expected correct lock order to succeed, got: %v", err)
	}
	if err := second.Release(); err != nil {
		first.Release()
		t.Fatal(err)
	}
	if err := first.Release(); err != nil {
		t.Fatal(err)
	}
}

func TestHeldLocksTracksAcquisitions(t *testing.T) {
	// The tracker is process-global; clear any residue from earlier tests.
	lockOrder.mu.Lock()
	lockOrder.held = make(map[string]int)
	lockOrder.mu.Unlock()

	path1 := filepath.Join(t.TempDir(), ".orchestrator-state-lock")
	path2 := filepath.Join(t.TempDir(), ".agent-coordination-lock")

	if got := HeldLocks(); len(got) != 0 {
		t.Fatalf("expected no held locks, got %v", got)
	}

	l, err := AcquireFor(path1, "test")
	if err != nil {
		t.Fatal(err)
	}
	got := HeldLocks()
	if len(got) != 1 || got[0] != path1 {
		t.Fatalf("expected one held lock at %s, got %v", path1, got)
	}

	l2, err := AcquireFor(path2, "test")
	if err != nil {
		l.Release()
		t.Fatal(err)
	}
	got = HeldLocks()
	if len(got) != 2 {
		t.Fatalf("expected two held locks, got %v", got)
	}

	if err := l2.Release(); err != nil {
		l.Release()
		t.Fatal(err)
	}
	got = HeldLocks()
	if len(got) != 1 || got[0] != path1 {
		t.Fatalf("expected one held lock after release, got %v", got)
	}

	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
	if got := HeldLocks(); len(got) != 0 {
		t.Fatalf("expected no held locks after full release, got %v", got)
	}
}
