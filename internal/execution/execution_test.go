package execution

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/eeyung1/multi-agent-orchestrator/internal/coordination"
)

func TestSuperviseCancellationCannotReportSuccess(t *testing.T) {
	for _, mode := range []string{"cancellation", "deadline"} {
		t.Run(mode, func(t *testing.T) {
			root, wt := setup(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			req := Request{Primary: root, Worktree: wt, SessionID: "a1", Context: ctx}
			want := context.Canceled
			if mode == "deadline" {
				req.Timeout = time.Nanosecond
				want = context.DeadlineExceeded
			}
			joined := make(chan struct{})
			result, err := Supervise(req, func(call context.Context) error {
				defer close(joined)
				if mode == "cancellation" {
					cancel()
				}
				<-call.Done()
				return nil // A buggy bridge must not manufacture success.
			})
			if !errors.Is(err, want) || result.ExitCode == 0 {
				t.Fatalf("cancelled exchange succeeded: %+v %v", result, err)
			}
			select {
			case <-joined:
			default:
				t.Fatal("supervisor returned before joining operation")
			}
			if status, err := coordination.SessionStatus(root, "a1"); err != nil || status != "BLOCKED" {
				t.Fatalf("cancelled assignment not blocked: %s %v", status, err)
			}
		})
	}
}

func setup(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	wt := filepath.Join(root, "wt")
	if err := os.MkdirAll(filepath.Join(root, "multi-agent-orchestrator"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(wt, 0o755); err != nil {
		t.Fatal(err)
	}
	meeting := "# Agent Meeting\n\n## Active Agents\n\n| Agent/session ID | Role | Status | Heartbeat UTC | Feature | Branch/worktree | Claim reference |\n| --- | --- | --- | --- | --- | --- | --- |\n| a1 | backend | WORKING | old | F1 | branch @ " + wt + " | t1 |\n\n## Atomic Claims\n\n| Token | Agent/session ID | Feature | Scope | Claimed UTC |\n| --- | --- | --- | --- | --- |\n| t1 | a1 | F1 | result.txt | old |\n"
	if err := os.WriteFile(filepath.Join(root, "multi-agent-orchestrator", "agentmeeting.md"), []byte(meeting), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "multi-agent-orchestrator", "resolution.md"), []byte("# Resolution\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, wt
}

func TestAfterExitCleanupPrecedesFailureBlock(t *testing.T) {
	root, wt := setup(t)
	called := false
	result, err := Run(Request{
		Primary: root, Worktree: wt, SessionID: "a1", Command: Command{Program: "false"},
		AfterExit: func(result Result) error {
			called = true
			if result.ExitCode == 0 {
				t.Fatal("failing validator was presented as PASS to cleanup")
			}
			if err := coordination.VerifyExecution(root, "a1", wt); err != nil {
				return err
			}
			_, err := Run(Request{Primary: root, Worktree: wt, SessionID: "a1", Command: Command{Program: "touch", Args: []string{"cleanup-ran"}}})
			return err
		},
	})
	if !called || err == nil || result.ExitCode == 0 {
		t.Fatalf("cleanup suppressed validator failure: %+v %v", result, err)
	}
	if _, err := os.Stat(filepath.Join(wt, "cleanup-ran")); err != nil {
		t.Fatal("supervised cleanup was unable to run before BLOCKED")
	}
	if status, err := coordination.SessionStatus(root, "a1"); err != nil || status != "BLOCKED" {
		t.Fatalf("failed validator did not block: %s %v", status, err)
	}
}

func TestAfterExitFailureRejectsSuccess(t *testing.T) {
	root, wt := setup(t)
	cleanupErr := errors.New("fixture cleanup failed")
	result, err := Run(Request{Primary: root, Worktree: wt, SessionID: "a1", Command: Command{Program: "true"}, AfterExit: func(Result) error { return cleanupErr }})
	if !errors.Is(err, cleanupErr) || result.ExitCode == 0 {
		t.Fatalf("cleanup failure was accepted: %+v %v", result, err)
	}
	if status, err := coordination.SessionStatus(root, "a1"); err != nil || status != "BLOCKED" {
		t.Fatalf("cleanup failure did not block: %s %v", status, err)
	}
}

func TestAfterExitFailureSurvivesTimeout(t *testing.T) {
	root, wt := setup(t)
	cleanupErr := errors.New("fixture boundary integrity failed")
	_, err := Run(Request{
		Primary: root, Worktree: wt, SessionID: "a1", Command: Command{Program: "true"}, Timeout: time.Nanosecond,
		AfterExit: func(Result) error { return cleanupErr },
	})
	if !errors.Is(err, cleanupErr) || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("timeout concealed boundary failure: %v", err)
	}
}

func TestAfterExitNotInvokedAfterGuardLoss(t *testing.T) {
	root, wt := setup(t)
	calls, cleanupCalled := 0, false
	_, err := Run(Request{
		Primary: root, Worktree: wt, SessionID: "a1", Command: Command{Program: "true"},
		Guard: func() error {
			calls++
			if calls > 1 {
				return errors.New("fixture generation changed")
			}
			return nil
		},
		AfterExit: func(Result) error { cleanupCalled = true; return nil },
	})
	if err == nil || cleanupCalled {
		t.Fatalf("cleanup ran after assignment guard loss: %v", err)
	}
}

func TestRunExecutesInsideWorktree(t *testing.T) {
	root, wt := setup(t)
	got, err := Run(Request{Primary: root, Worktree: wt, SessionID: "a1", Command: Command{Program: "sh", Args: []string{"-c", "printf $ORCHESTRATOR_SESSION_ID > result.txt"}}, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if got.ExitCode != 0 {
		t.Fatalf("exit=%d", got.ExitCode)
	}
	if got.Duration <= 0 || got.StartedAt.IsZero() || got.FinishedAt.Before(got.StartedAt) {
		t.Fatalf("Go-measured timing missing: %+v", got)
	}
	data, err := os.ReadFile(filepath.Join(wt, "result.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "a1" {
		t.Fatalf("result=%q", data)
	}
}

func TestRunFailureBlocksSession(t *testing.T) {
	root, wt := setup(t)
	result, err := Run(Request{Primary: root, Worktree: wt, SessionID: "a1", Command: Command{Program: "sh", Args: []string{"-c", "echo failed; exit 7"}}, Timeout: time.Second})
	if err == nil || result.ExitCode != 7 {
		t.Fatalf("expected original subprocess failure code: %+v %v", result, err)
	}
	if result.Duration <= 0 {
		t.Fatalf("failed run lost its measured duration: %+v", result)
	}
	data, _ := os.ReadFile(filepath.Join(root, "multi-agent-orchestrator", "agentmeeting.md"))
	if !strings.Contains(string(data), "| a1 | backend | BLOCKED |") {
		t.Fatalf("ledger=%s", data)
	}
}

func TestMetacharactersAreLiteralArgs(t *testing.T) {
	root, wt := setup(t)
	marker := filepath.Join(wt, "pwned")
	_, err := Run(Request{Primary: root, Worktree: wt, SessionID: "a1", Command: Command{Program: "printf", Args: []string{"%s", "; touch " + marker}}, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("shell metacharacters were interpreted")
	}
}

func TestRunRejectsWrongWorktree(t *testing.T) {
	root, wt := setup(t)
	other := filepath.Join(root, "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := Run(Request{Primary: root, Worktree: other, SessionID: "a1", Command: Command{Program: "touch", Args: []string{"should-not-run"}}, Timeout: time.Second})
	if err == nil || !strings.Contains(err.Error(), "worktree does not match") {
		t.Fatalf("err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(other, "should-not-run")); !os.IsNotExist(err) {
		t.Fatal("unauthorized command executed")
	}
	_ = wt
}

func TestRunRefreshesHeartbeatWhileWorking(t *testing.T) {
	root, wt := setup(t)
	_, err := Run(Request{Primary: root, Worktree: wt, SessionID: "a1", Command: Command{Program: "sh", Args: []string{"-c", "sleep 0.08"}}, Timeout: time.Second, HeartbeatInterval: 20 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "multi-agent-orchestrator", "agentmeeting.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "| a1 | backend | WORKING | old |") {
		t.Fatalf("heartbeat was not refreshed: %s", data)
	}
}

func TestRunRejectsSessionWithoutClaim(t *testing.T) {
	root, wt := setup(t)
	path := filepath.Join(root, "multi-agent-orchestrator", "agentmeeting.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if strings.HasPrefix(line, "| t1 | a1 |") {
			continue
		}
		out = append(out, line)
	}
	if err := os.WriteFile(path, []byte(strings.Join(out, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = Run(Request{Primary: root, Worktree: wt, SessionID: "a1", Command: Command{Program: "true"}, Timeout: time.Second})
	if err == nil || !strings.Contains(err.Error(), "no active claims") {
		t.Fatalf("err=%v", err)
	}
}
