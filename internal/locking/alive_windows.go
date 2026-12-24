//go:build windows

package locking

// processAlive is conservative on Windows: recovery refuses while a holder
// cannot be proven dead.
func processAlive(pid int) bool { return pid > 0 }
