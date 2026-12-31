// 自主目标 CLI 执行器测试（对应 extensions/cli/src/autonomous/executor.test.ts）。
//
// 会起 node 假 CLI 的用例在缺少 node 时 skip。
//
// 来源：extensions/cli/src/autonomous/executor.test.ts
package autonomous

import (
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/autonomous"
	"github.com/linanwanttodo/TNT/internal/core/scheduled"
)

func requireNode(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("node is required for the fake CLI executor tests")
	}
}

func fakeCLI(t *testing.T, dir, name, body string) string {
	t.Helper()
	file := filepath.Join(dir, name)
	if err := os.WriteFile(file, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	return file
}

func testContextFor(t *testing.T, tmpDir, goalWorkspace string) autonomous.AutonomousHeartbeatContext {
	t.Helper()
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC).UnixMilli()
	store, err := autonomous.NewAutonomousGoalStore(autonomous.AutonomousGoalStoreOptions{
		Dir: filepath.Join(tmpDir, "store"),
		Now: func() int64 { return now },
	})
	if err != nil {
		t.Fatal(err)
	}
	goal, err := store.AddGoal(autonomous.AddAutonomousGoalInput{
		Title:     "Ship feature",
		Detail:    "Implement the requested change",
		Workspace: goalWorkspace,
	})
	if err != nil {
		t.Fatal(err)
	}
	runNumber := 1
	return autonomous.BuildAutonomousWakeContext(autonomous.AutonomousWakeContextInput{
		Goal:      goal,
		NowMs:     now,
		TimeZone:  "UTC",
		RunNumber: &runNumber,
	})
}

func TestAutonomousCLIExecutor(t *testing.T) {
	t.Run("parses progress evidence and usage from a stream-json result line", func(t *testing.T) {
		output := strings.Join([]string{
			`{"type":"assistant","content":"working"}`,
			`{"type":"result","subtype":"success","content":"Fixed the bug\nEvidence: npm test; git commit abc123\nProgress: yes\nNext step: open PR","usage":{"promptTokens":100,"completionTokens":25,"totalCost":0.02}}`,
		}, "\n")
		result, err := ParseAutonomousRunOutput(output, 0)
		if err != nil {
			t.Fatal(err)
		}
		if result.Summary != "Fixed the bug" {
			t.Fatalf("summary = %q", result.Summary)
		}
		if strings.Join(result.Evidence, ",") != "npm test,git commit abc123" {
			t.Fatalf("evidence = %v", result.Evidence)
		}
		if !result.Progress {
			t.Fatal("progress = false")
		}
		if result.Tokens == nil || *result.Tokens != 125 {
			t.Fatalf("tokens = %v", result.Tokens)
		}
		if result.CostUsd == nil || *result.CostUsd != 0.02 {
			t.Fatalf("costUsd = %v", result.CostUsd)
		}
		if result.NextStep == nil || *result.NextStep != "open PR" {
			t.Fatalf("nextStep = %v", result.NextStep)
		}
	})

	t.Run("treats a report without evidence as no verified progress", func(t *testing.T) {
		result, err := ParseAutonomousRunOutput(
			`{"type":"result","subtype":"success","content":"Looked around but tested nothing"}`,
			0,
		)
		if err != nil {
			t.Fatal(err)
		}
		if result.Progress {
			t.Fatal("progress = true")
		}
		if len(result.Evidence) != 0 {
			t.Fatalf("evidence = %v", result.Evidence)
		}
	})

	t.Run("rejects a non-zero run and surfaces the error result", func(t *testing.T) {
		_, err := ParseAutonomousRunOutput(
			`{"type":"result","subtype":"error","error":"429 rate limit exceeded"}`,
			1,
		)
		if err == nil || !strings.Contains(err.Error(), "429 rate limit exceeded") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("spawns a fake CLI in the goal workspace and records a verified report", func(t *testing.T) {
		requireNode(t)
		tmpDir := t.TempDir()
		workspace := filepath.Join(tmpDir, "workspace")
		if err := os.MkdirAll(workspace, 0o755); err != nil {
			t.Fatal(err)
		}
		script := fakeCLI(t, tmpDir, "fake-cli.mjs", `
import fs from "fs";
fs.writeFileSync("ran.txt", process.env.TNT_AUTONOMOUS_GOAL_ID ?? "missing");
process.stdout.write(JSON.stringify({
  type: "result",
  subtype: "success",
  content: "Implemented change\nEvidence: npm test passed; commit deadbeef\nProgress: yes",
  usage: { promptTokens: 80, completionTokens: 40, totalCost: 0.015 }
}) + "\n");
`)
		goalDir := filepath.Join(tmpDir, "goal-store")
		goalStore, err := autonomous.NewAutonomousGoalStore(autonomous.AutonomousGoalStoreOptions{Dir: goalDir})
		if err != nil {
			t.Fatal(err)
		}
		maxRuns := 3.0
		goal, err := goalStore.AddGoal(autonomous.AddAutonomousGoalInput{
			Title:     "End to end",
			Detail:    "Runs a fake executor",
			Workspace: workspace,
			Budget:    &autonomous.AutonomousGoalBudget{MaxRuns: &maxRuns},
		})
		if err != nil {
			t.Fatal(err)
		}
		host := autonomous.NewAutonomousGoalHost(autonomous.AutonomousGoalHostOptions{
			Store: goalStore,
			Lock:  scheduled.NewSchedulerLock(filepath.Join(tmpDir, "locks")),
			Owner: "e2e",
			RunGoal: func(_ context.Context, heartbeatContext autonomous.AutonomousHeartbeatContext) (autonomous.AutonomousRunResult, error) {
				return ExecuteAutonomousGoal(heartbeatContext, AutonomousExecutorOptions{Entry: script})
			},
			GetPowerPolicy: func() (autonomous.AutonomousHostPowerPolicy, error) {
				return autonomous.AutonomousHostPowerPolicy{PauseAutonomousGoals: false}, nil
			},
		})
		if !host.Start() {
			t.Fatal("host.Start() = false")
		}
		ranFile := filepath.Join(workspace, "ran.txt")
		deadline := time.Now().Add(10 * time.Second)
		for {
			recorded := goalStore.GetGoal(goal.ID)
			if _, statErr := os.Stat(ranFile); statErr == nil && recorded != nil &&
				recorded.Spent.Runs == 1 && len(goalStore.ListReports(goal.ID)) == 1 {
				break
			}
			if time.Now().After(deadline) {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		host.Stop()

		content, err := os.ReadFile(ranFile)
		if err != nil || string(content) != goal.ID {
			t.Fatalf("ran.txt = %q err=%v", content, err)
		}
		updated := goalStore.GetGoal(goal.ID)
		if updated == nil || updated.Status != "active" {
			t.Fatalf("updated = %+v", updated)
		}
		if updated.Spent.Runs != 1 || updated.Spent.Tokens != 120 {
			t.Fatalf("spent = %+v", updated.Spent)
		}
		if math.Abs(updated.Spent.CostUsd-0.015) > 1e-9 {
			t.Fatalf("costUsd = %v", updated.Spent.CostUsd)
		}
		if updated.NextRunAt == nil || *updated.NextRunAt == "" {
			t.Fatalf("nextRunAt = %v", updated.NextRunAt)
		}
		reports := goalStore.ListReports(goal.ID)
		if len(reports) != 1 {
			t.Fatalf("reports = %d", len(reports))
		}
		if reports[0].Summary != "Implemented change" {
			t.Fatalf("summary = %q", reports[0].Summary)
		}
		if strings.Join(reports[0].Evidence, ",") != "npm test passed,commit deadbeef" {
			t.Fatalf("evidence = %v", reports[0].Evidence)
		}
		if !reports[0].Progress {
			t.Fatal("progress = false")
		}
	})

	t.Run("rejects when the fake executor fails so failure backoff applies", func(t *testing.T) {
		requireNode(t)
		tmpDir := t.TempDir()
		workspace := filepath.Join(tmpDir, "workspace")
		if err := os.MkdirAll(workspace, 0o755); err != nil {
			t.Fatal(err)
		}
		script := fakeCLI(t, tmpDir, "failing-cli.mjs", `console.error(JSON.stringify({ type: "result", subtype: "error", error: "boom" }));
process.exit(1);
`)
		heartbeatContext := testContextFor(t, tmpDir, workspace)
		_, err := ExecuteAutonomousGoal(heartbeatContext, AutonomousExecutorOptions{Entry: script})
		if err == nil || !strings.Contains(err.Error(), "boom") {
			t.Fatalf("err = %v", err)
		}
	})
}
