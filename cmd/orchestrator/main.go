package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/eeyung1/multi-agent-orchestrator/internal/activation"
	"github.com/eeyung1/multi-agent-orchestrator/internal/agentlog"
	"github.com/eeyung1/multi-agent-orchestrator/internal/completion"
	"github.com/eeyung1/multi-agent-orchestrator/internal/coordination"
	"github.com/eeyung1/multi-agent-orchestrator/internal/enrollment"
	"github.com/eeyung1/multi-agent-orchestrator/internal/execution"
	"github.com/eeyung1/multi-agent-orchestrator/internal/locking"
	"github.com/eeyung1/multi-agent-orchestrator/internal/objective"
	"github.com/eeyung1/multi-agent-orchestrator/internal/operations"
	"github.com/eeyung1/multi-agent-orchestrator/internal/repository"
	"github.com/eeyung1/multi-agent-orchestrator/internal/review"
	runflow "github.com/eeyung1/multi-agent-orchestrator/internal/run"
	"github.com/eeyung1/multi-agent-orchestrator/internal/scheduler"
	"github.com/eeyung1/multi-agent-orchestrator/internal/state"
	workflowrun "github.com/eeyung1/multi-agent-orchestrator/internal/workflow"
	"github.com/eeyung1/multi-agent-orchestrator/internal/worktree"
)

func main() {
	if dispatchOperations() {
		return
	}
	var workspace, agent, role, session, feature, scope, token, lifecycleState, nextSession, base, worktreePath, validateProgram, agentProgram, planFile, completedTasks, objectiveID, taskID, resultBranch, validationEvidence, reviewDecision, reviewActor string
	var validateArgs, agentArgs stringList
	var heartbeat, release, createWorktree, start, complete, execute, fullRun, preflight, enroll, acquireNext, collectResult, reviewPackage, reconcileLegacy, migrateLegacy, acknowledgeLegacy bool
	var timeout time.Duration
	var assignmentGeneration uint64
	var artifacts, blockers, limitations stringList
	var enrollmentDisposition, enrollmentProvenance, logLevel string
	var lockPath, expectedAcquisition string
	var lockInspect, unlock, writersStopped, publishSession, verifyState, migratePermissions bool
	flag.StringVar(&lockPath, "lock-path", "", "lock directory for --lock-inspect/--unlock")
	flag.BoolVar(&lockInspect, "lock-inspect", false, "read-only lock holder report")
	flag.BoolVar(&unlock, "unlock", false, "recover a stale lock (requires --lock-path, --expected-acquisition, --writers-stopped)")
	flag.StringVar(&expectedAcquisition, "expected-acquisition", "", "exact acquisition ID reported by --lock-inspect")
	flag.BoolVar(&writersStopped, "writers-stopped", false, "human confirms no writer can hold the lock")
	flag.BoolVar(&publishSession, "publish-session", false, "retry operational publication for a registered session (with --session and --role)")
	flag.BoolVar(&verifyState, "verify-state", false, "read-only state verification: schema, repository identity, referential consistency and checksum")
	flag.BoolVar(&migratePermissions, "migrate-permissions", false, "migrate state directory and file to private modes (0o700/0o600)")
	flag.StringVar(&logLevel, "log-level", "off", "structured decision log level: off, debug, info, warn, error (JSON to stderr)")
	flag.StringVar(&workspace, "workspace", ".", "target project workspace")
	flag.StringVar(&agent, "agent", "", "agent identity prefix")
	flag.StringVar(&role, "role", "coding-agent", "agent role")
	flag.StringVar(&session, "session", "", "existing agent session ID")
	flag.StringVar(&feature, "feature", "", "feature identifier")
	flag.StringVar(&scope, "scope", "", "claimed file scope")
	flag.StringVar(&token, "token", "", "claim token")
	flag.StringVar(&lifecycleState, "state", "", "lifecycle state transition")
	flag.BoolVar(&heartbeat, "heartbeat", false, "refresh session heartbeat")
	flag.BoolVar(&release, "release", false, "release a claim")
	flag.StringVar(&nextSession, "handoff", "", "transfer claim to another session")
	flag.BoolVar(&createWorktree, "create-worktree", false, "create isolated feature worktree")
	flag.StringVar(&base, "base", "main", "base ref for worktree")
	flag.BoolVar(&start, "start", false, "run activation, claim, worktree and WORKING transition")
	flag.BoolVar(&complete, "complete", false, "validate and complete an agent session")
	flag.StringVar(&worktreePath, "worktree", "", "agent worktree path")
	flag.StringVar(&validateProgram, "validate-program", "", "validation executable")
	flag.Var(&validateArgs, "validate-arg", "validation argument; repeat for multiple arguments")
	flag.BoolVar(&execute, "execute", false, "run an implementation agent command inside its worktree")
	flag.StringVar(&agentProgram, "agent-program", "", "implementation agent executable")
	flag.Var(&agentArgs, "agent-arg", "implementation argument; repeat for multiple arguments")
	flag.DurationVar(&timeout, "timeout", 30*time.Minute, "agent execution timeout")
	flag.BoolVar(&fullRun, "run", false, "run start, execution, validation and completion end-to-end")
	flag.BoolVar(&preflight, "preflight", false, "inspect repository coordination authority before enrollment")
	flag.BoolVar(&enroll, "enroll", false, "explicitly enroll repository under ORCHESTRATOR authority")
	flag.StringVar(&enrollmentDisposition, "enrollment-disposition", "", "enrollment disposition: NATIVE or COMPATIBLE_ADAPTER")
	flag.StringVar(&enrollmentProvenance, "enrollment-provenance", "", "human/decision provenance for enrollment")
	flag.BoolVar(&reconcileLegacy, "reconcile-legacy", false, "inventory legacy coordination ownership")
	flag.BoolVar(&migrateLegacy, "migrate-legacy", false, "establish migrated structured authority after reconciliation")
	flag.BoolVar(&acknowledgeLegacy, "acknowledge-legacy-history", false, "acknowledge reconciled historical legacy claims")
	flag.BoolVar(&acquireNext, "acquire-next", false, "acquire the next eligible task from an objective plan")
	flag.StringVar(&planFile, "plan-file", "", "JSON objective plan file")
	flag.StringVar(&completedTasks, "completed-tasks", "", "comma-separated completed task IDs")
	flag.BoolVar(&collectResult, "collect-result", false, "collect a task result for objective review")
	flag.BoolVar(&reviewPackage, "review-package", false, "print the objective review package")
	flag.StringVar(&objectiveID, "objective-id", "", "objective identifier")
	flag.StringVar(&taskID, "task-id", "", "task identifier")
	flag.Uint64Var(&assignmentGeneration, "assignment-generation", 0, "task assignment generation")
	flag.StringVar(&resultBranch, "result-branch", "", "result branch")
	flag.StringVar(&validationEvidence, "validation-evidence", "", "validation evidence summary")
	flag.Var(&artifacts, "artifact", "result artifact; repeat")
	flag.Var(&blockers, "blocker", "result blocker; repeat")
	flag.Var(&limitations, "limitation", "result limitation; repeat")
	flag.StringVar(&reviewDecision, "review-decision", "", "review decision: APPROVED or CHANGES_REQUESTED")
	flag.StringVar(&reviewActor, "review-actor", "", "human review authority")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if logLevel != "off" {
		levels := map[string]slog.Level{"debug": slog.LevelDebug, "info": slog.LevelInfo, "warn": slog.LevelWarn, "error": slog.LevelError}
		level, ok := levels[logLevel]
		if !ok {
			fail(fmt.Errorf("invalid --log-level %q", logLevel))
		}
		logger = agentlog.New(os.Stderr, level)
	}

	if lockInspect {
		if lockPath == "" {
			fail(fmt.Errorf("--lock-path is required"))
		}
		h, known, err := locking.Inspect(lockPath)
		if err != nil {
			fail(err)
		}
		report := struct {
			Path   string          `json:"path"`
			Known  bool            `json:"holder_metadata_known"`
			Holder *locking.Holder `json:"holder,omitempty"`
		}{Path: lockPath, Known: known}
		if known {
			report.Holder = &h
		}
		b, _ := json.MarshalIndent(report, "", "  ")
		fmt.Println(string(b))
		logger.Info("lock inspected", "operation", "lock-inspect", "outcome", fmt.Sprintf("holder_metadata_known=%t", known))
		return
	}
	if unlock {
		if lockPath == "" || expectedAcquisition == "" {
			fail(fmt.Errorf("--unlock requires --lock-path and --expected-acquisition from --lock-inspect"))
		}
		h, err := locking.Recover(lockPath, expectedAcquisition, writersStopped)
		if err != nil {
			fail(err)
		}
		b, _ := json.MarshalIndent(h, "", "  ")
		fmt.Println(string(b))
		logger.Info("lock recovered", "operation", "unlock", "outcome", "removed")
		return
	}

	primary, err := filepath.Abs(workspace)
	if err != nil {
		fail(err)
	}

	if publishSession {
		if session == "" {
			fail(fmt.Errorf("--publish-session requires --session and --role"))
		}
		repositoryID, err := repository.Identity(primary)
		if err != nil {
			fail(err)
		}
		if err := activation.PublishSession(primary, repositoryID, session, role); err != nil {
			fail(err)
		}
		fmt.Printf("session=%s published\n", session)
		return
	}

	if verifyState {
		repositoryID, err := repository.Identity(primary)
		if err != nil {
			fail(err)
		}
		if err := state.Verify(primary, repositoryID); err != nil {
			fail(err)
		}
		fmt.Println("state verified")
		return
	}

	if migratePermissions {
		prevDir, prevFile, err := state.MigratePermissions(primary)
		if err != nil {
			fail(err)
		}
		fmt.Printf("permissions migrated: dir=%o->0o700 file=%o->0o600\n", prevDir, prevFile)
		return
	}

	if reconcileLegacy {
		r, err := enrollment.Reconcile(workspace)
		if err != nil {
			fail(err)
		}
		b, _ := json.MarshalIndent(r, "", "  ")
		fmt.Println(string(b))
		return
	}
	if migrateLegacy {
		r, err := enrollment.Migrate(workspace, enrollmentProvenance, acknowledgeLegacy)
		if err != nil {
			fail(err)
		}
		b, _ := json.MarshalIndent(r, "", "  ")
		fmt.Println(string(b))
		return
	}

	if collectResult {
		r, err := review.Collect(review.ResultInput{Workspace: workspace, ObjectiveID: objectiveID, TaskID: taskID, SessionID: session, Token: token, Branch: resultBranch, Worktree: worktreePath, Validation: validationEvidence, AssignmentGeneration: assignmentGeneration, Artifacts: artifacts, Blockers: blockers, Limitations: limitations})
		if err != nil {
			fail(err)
		}
		b, _ := json.MarshalIndent(r, "", "  ")
		fmt.Println(string(b))
		return
	}
	if reviewPackage {
		p, err := review.Build(workspace, objectiveID)
		if err != nil {
			fail(err)
		}
		b, _ := json.MarshalIndent(p, "", "  ")
		fmt.Println(string(b))
		return
	}
	if reviewDecision != "" {
		if err := review.Decide(workspace, objectiveID, reviewDecision, reviewActor); err != nil {
			fail(err)
		}
		fmt.Printf("objective=%s review=%s\n", objectiveID, strings.ToUpper(reviewDecision))
		logger.Info("review decided", "operation", "review", "objective_id", objectiveID, "outcome", strings.ToUpper(reviewDecision))
		return
	}

	if acquireNext {
		data, err := os.ReadFile(planFile)
		if err != nil {
			fail(err)
		}
		var plan objective.Plan
		if err := json.Unmarshal(data, &plan); err != nil {
			fail(err)
		}
		done := map[string]bool{}
		for _, id := range strings.Split(completedTasks, ",") {
			if id = strings.TrimSpace(id); id != "" {
				done[id] = true
			}
		}
		result, err := scheduler.Acquire(scheduler.Request{Workspace: workspace, Agent: agent, Role: role, Base: base, Plan: plan, Completed: done})
		if err != nil {
			fail(err)
		}
		out, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			fail(err)
		}
		fmt.Println(string(out))
		return
	}

	if preflight {
		report, err := enrollment.Preflight(workspace)
		if err != nil {
			fail(err)
		}
		data, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			fail(err)
		}
		fmt.Println(string(data))
		return
	}
	if enroll {
		report, err := enrollment.Enroll(workspace, enrollment.Disposition(enrollmentDisposition), enrollmentProvenance)
		if err != nil {
			fail(err)
		}
		data, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			fail(err)
		}
		fmt.Println(string(data))
		return
	}

	if fullRun {
		result, err := runflow.Run(runflow.Request{Workspace: workspace, Agent: agent, Role: role, Feature: feature, Scope: scope, Token: token, Base: base, AgentCommand: execution.Command{Program: agentProgram, Args: agentArgs}, Validate: execution.Command{Program: validateProgram, Args: validateArgs}, Timeout: timeout})
		if err != nil {
			fail(err)
		}
		fmt.Printf("agent=%s state=%s branch=%s worktree=%s\n", result.SessionID, result.State, result.Branch, result.Worktree)
		return
	}

	if execute {
		result, err := execution.Run(execution.Request{Primary: primary, Worktree: worktreePath, SessionID: session, Command: execution.Command{Program: agentProgram, Args: agentArgs}, Timeout: timeout})
		if err != nil {
			fail(err)
		}
		fmt.Printf("exit=%d output=%s\n", result.ExitCode, result.Output)
		return
	}

	if complete {
		result, err := completion.Complete(completion.Request{Primary: primary, Worktree: worktreePath, SessionID: session, Token: token, Feature: feature, Validate: execution.Command{Program: validateProgram, Args: validateArgs}})
		if err != nil {
			fail(err)
		}
		fmt.Printf("state=%s validation=%s\n", result.State, result.Output)
		return
	}

	if start {
		result, err := workflowrun.Start(workflowrun.Request{Workspace: workspace, Agent: agent, Role: role, Feature: feature, Scope: scope, Token: token, Base: base})
		if err != nil {
			fail(err)
		}
		fmt.Printf("agent=%s state=%s claim=%s branch=%s worktree=%s\n", result.SessionID, result.State, result.Claim, result.Branch, result.Worktree)
		return
	}

	if createWorktree {
		result, err := worktree.Create(primary, feature, base)
		if err != nil {
			fail(err)
		}
		fmt.Printf("branch=%s worktree=%s\n", result.Branch, result.Path)
		return
	}

	if session != "" {
		if release {
			if err := coordination.ReleaseClaim(primary, session, token); err != nil {
				fail(err)
			}
			fmt.Println("claim released")
			return
		}
		if nextSession != "" {
			if err := coordination.Handoff(primary, session, token, nextSession); err != nil {
				fail(err)
			}
			fmt.Printf("handoff=%s\n", nextSession)
			return
		}
		if heartbeat {
			if err := coordination.Heartbeat(primary, session); err != nil {
				fail(err)
			}
			fmt.Println("heartbeat refreshed")
			return
		}
		if lifecycleState != "" {
			if err := coordination.Transition(primary, session, lifecycleState); err != nil {
				fail(err)
			}
			fmt.Printf("state=%s\n", lifecycleState)
			return
		}
		if feature != "" || scope != "" || token != "" {
			if err := coordination.ClaimScope(primary, coordination.Claim{SessionID: session, Feature: feature, Scope: scope, Token: token}); err != nil {
				fail(err)
			}
			fmt.Printf("claim=%s scope=%s\n", token, scope)
			return
		}
	}

	if agent == "" {
		fmt.Fprintln(os.Stderr, "--agent is required for activation")
		os.Exit(2)
	}
	result, err := activation.Activate(workspace, agent, role)
	if err != nil {
		logger.Warn("activation incomplete", "operation", "activate", "outcome", "error", "session_id", result.SessionID, "state", result.State)
		fail(err)
	}
	logger.Info("activation published", "operation", "activate", "session_id", result.SessionID, "state", result.State)
	fmt.Printf("agent=%s state=%s coordination=%s\n", result.SessionID, result.State, result.CoordinationDir)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "orchestrator:", operations.RedactText(err.Error()))
	os.Exit(1)
}

type stringList []string

func (s *stringList) String() string     { return fmt.Sprint([]string(*s)) }
func (s *stringList) Set(v string) error { *s = append(*s, v); return nil }
