// Package locking serializes local controller operations with an exclusive
// directory. Contention is retried; an existing lock is never removed or taken
// over based on its age.
package locking

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/eeyung1/multi-agent-orchestrator/internal/fsutil"
)

// ErrLocked means acquisition failed before entering the protected operation.
// Callers may retry within their own bounded context; it never permits takeover.
var ErrLocked = errors.New("coordination is locked")

// ErrOwnership means release found different holder metadata. The lock is left
// in place.
var ErrOwnership = errors.New("lock ownership changed")

// ErrUnsafeRecovery means recovery refused: ambiguous, mismatched, remote or
// live holder, or missing human confirmation.
var ErrUnsafeRecovery = errors.New("lock recovery refused")

const holderFile = "holder.json"

// Lock tier for acquisition-order enforcement. The documented order is:
// structured state first (.orchestrator-state-lock), coordination second
// (.agent-coordination-lock). Acquiring a lower-tier lock while holding a
// higher-tier lock is reversed nesting and is rejected.
const (
	lockTierUnknown = 0
	lockTierState   = 1
	lockTierCoord   = 2
)

// lockOrder tracks currently held locks to detect reversed acquisition order.
type lockOrderTracker struct {
	mu   sync.Mutex
	held map[string]int // lock path -> tier
}

var lockOrder = lockOrderTracker{held: make(map[string]int)}

func lockTier(path string) int {
	if strings.Contains(path, ".orchestrator-state-lock") {
		return lockTierState
	}
	if strings.Contains(path, ".agent-coordination-lock") {
		return lockTierCoord
	}
	return lockTierUnknown
}

// checkOrder returns an error if acquiring a lock at the given tier would
// reverse the documented order (state before coordination). Unknown tiers are
// unconstrained.
func checkOrder(path string) error {
	tier := lockTier(path)
	if tier == lockTierUnknown {
		return nil
	}
	lockOrder.mu.Lock()
	defer lockOrder.mu.Unlock()
	for heldPath, heldTier := range lockOrder.held {
		if heldTier > tier {
			return fmt.Errorf("%w: reversed lock order: %q (tier %d) held while acquiring %q (tier %d)",
				ErrLocked, heldPath, heldTier, path, tier)
		}
	}
	return nil
}

func trackAcquire(path string) {
	lockOrder.mu.Lock()
	defer lockOrder.mu.Unlock()
	lockOrder.held[path] = lockTier(path)
}

func trackRelease(path string) {
	lockOrder.mu.Lock()
	defer lockOrder.mu.Unlock()
	delete(lockOrder.held, path)
}

// CheckOrder reports whether acquiring a lock at the given path would reverse
// the documented acquisition order (state before coordination). Tests can use
// this to assert that no reversed nesting occurs. Unknown tiers are unconstrained.
func CheckOrder(path string) error {
	return checkOrder(path)
}

// HeldLocks returns a sorted copy of the currently held lock paths, for tests.
func HeldLocks() []string {
	lockOrder.mu.Lock()
	defer lockOrder.mu.Unlock()
	paths := make([]string, 0, len(lockOrder.held))
	for p := range lockOrder.held {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths
}

const acquireTimeout = 5 * time.Second

// Holder is private lock metadata. Command arguments are never recorded.
type Holder struct {
	AcquisitionID string `json:"acquisition_id"`
	Host          string `json:"host"`
	PID           int    `json:"pid"`
	Operation     string `json:"operation"`
	AcquiredUTC   string `json:"acquired_utc"`
}

// Lock is one acquisition. Release is bound to it.
type Lock struct {
	path     string
	holder   Holder
	released bool
}

func newHolder(operation string) (Holder, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return Holder{}, err
	}
	host, err := os.Hostname()
	if err != nil {
		return Holder{}, err
	}
	if operation == "" {
		operation = "unspecified"
	}
	return Holder{AcquisitionID: hex.EncodeToString(raw[:]), Host: host, PID: os.Getpid(), Operation: operation, AcquiredUTC: time.Now().UTC().Format(time.RFC3339Nano)}, nil
}

// Acquire keeps the original API: it acquires with an unspecified operation and
// returns a release function.
func Acquire(path string) (func(), error) {
	l, err := AcquireFor(path, "unspecified")
	if err != nil {
		return nil, err
	}
	return func() { _ = l.Release() }, nil
}

// AcquireFor acquires the lock and publishes private holder metadata. A crash
// between directory creation and metadata publication leaves a legacy-style
// lock that Inspect reports as unknown and Recover refuses.
func AcquireFor(path, operation string) (*Lock, error) {
	deadline := time.Now().Add(acquireTimeout)
	for {
		err := os.Mkdir(path, 0o700)
		if err == nil {
			holder, e := newHolder(operation)
			if e == nil {
				e = writeHolder(path, holder)
			}
			if e != nil {
				os.RemoveAll(path)
				return nil, e
			}
			trackAcquire(path)
			return &Lock{path: path, holder: holder}, nil
		}
		if !os.IsExist(err) {
			return nil, err
		}
		if time.Now().After(deadline) {
			h, known, _ := Inspect(path)
			if known {
				return nil, fmt.Errorf("%w: %s held by %s pid %d on %s since %s (operation %q)", ErrLocked, path, h.AcquisitionID, h.PID, h.Host, h.AcquiredUTC, h.Operation)
			}
			return nil, fmt.Errorf("%w: %s (legacy lock without holder metadata; inspect manually)", ErrLocked, path)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func writeHolder(path string, h Holder) error {
	data, err := json.Marshal(h)
	if err != nil {
		return err
	}
	return fsutil.AtomicWrite(filepath.Join(path, holderFile), append(data, '\n'), 0o600)
}

// Inspect is read-only. known=false means the lock exists but has no
// unambiguous holder metadata (legacy or interrupted acquisition).
func Inspect(path string) (Holder, bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return Holder{}, false, nil
	}
	if err != nil {
		return Holder{}, false, err
	}
	if !info.IsDir() {
		return Holder{}, false, errors.New("lock path is not a directory")
	}
	f, err := os.Open(filepath.Join(path, holderFile))
	if errors.Is(err, os.ErrNotExist) {
		return Holder{}, false, nil
	}
	if err != nil {
		return Holder{}, false, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil || len(data) > 4096 {
		return Holder{}, false, errors.New("holder metadata unreadable")
	}
	var h Holder
	if json.Unmarshal(data, &h) != nil || h.AcquisitionID == "" {
		return Holder{}, false, nil
	}
	return h, true, nil
}

// Release removes this acquisition only. Repeated release is harmless.
func (l *Lock) Release() error {
	if l == nil || l.released {
		return nil
	}
	// Always stop tracking this lock, even if the removal fails, so the
	// order tracker does not retain stale entries.
	defer func() {
		l.released = true
		trackRelease(l.path)
	}()
	h, known, err := Inspect(l.path)
	if err != nil {
		return err
	}
	if !known {
		return fmt.Errorf("%w: holder metadata missing", ErrOwnership)
	}
	if h.AcquisitionID != l.holder.AcquisitionID {
		return fmt.Errorf("%w: expected %s found %s", ErrOwnership, l.holder.AcquisitionID, h.AcquisitionID)
	}
	if err := os.Remove(filepath.Join(l.path, holderFile)); err != nil {
		return err
	}
	if err := os.Remove(l.path); err != nil {
		return err
	}
	return nil
}

// Holder returns the acquisition metadata.
func (l *Lock) Holder() Holder { return l.holder }

// Recover removes a lock only with explicit human authorization (writersStopped),
// after inspection, when the holder is unambiguous, local and not alive. It
// removes a lock directory; it never transfers a task or claim.
func Recover(path, expectedAcquisitionID string, writersStopped bool) (Holder, error) {
	if !writersStopped {
		return Holder{}, fmt.Errorf("%w: human must confirm writers stopped", ErrUnsafeRecovery)
	}
	h, known, err := Inspect(path)
	if err != nil {
		return Holder{}, err
	}
	if !known {
		return Holder{}, fmt.Errorf("%w: legacy or ambiguous holder; follow the documented quiescence procedure", ErrUnsafeRecovery)
	}
	if expectedAcquisitionID == "" || h.AcquisitionID != expectedAcquisitionID {
		return Holder{}, fmt.Errorf("%w: expected acquisition %q does not match observed %q", ErrUnsafeRecovery, expectedAcquisitionID, h.AcquisitionID)
	}
	host, err := os.Hostname()
	if err != nil {
		return Holder{}, err
	}
	if h.Host != host {
		return Holder{}, fmt.Errorf("%w: holder is on %q, not this host", ErrUnsafeRecovery, h.Host)
	}
	if processAlive(h.PID) {
		return Holder{}, fmt.Errorf("%w: holder process %d is alive", ErrUnsafeRecovery, h.PID)
	}
	if err := os.RemoveAll(path); err != nil {
		return Holder{}, err
	}
	return h, nil
}
