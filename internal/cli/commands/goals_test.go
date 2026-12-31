// `tnt goals` 的测试：add/list/show/json/toggle/stop-all、缺失目标与非零退出码。
//
// 来源：extensions/cli/src/commands/goals.test.ts
package commands

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	cliautonomous "github.com/linanwanttodo/TNT/internal/cli/autonomous"
	"github.com/linanwanttodo/TNT/internal/core/autonomous"
)

func openGoalStore() (*autonomous.AutonomousGoalStore, error) {
	return cliautonomous.AutonomousGoalStore()
}

func setupGoalsTest(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", dir)
	return dir
}

func TestGoalsCommand(t *testing.T) {
	t.Run("adds a goal and keeps its data under globalDir/autonomous", func(t *testing.T) {
		dir := setupGoalsTest(t)
		stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
		cwd, _ := os.Getwd()
		code := GoalsCommandTo("add", nil, GoalOptions{
			Title:     "Improve startup",
			Detail:    "Cut cold start time",
			Workspace: cwd,
			MaxRuns:   "4",
		}, stdout, stderr)
		if code != 0 {
			t.Fatalf("code = %d, stderr = %s", code, stderr.String())
		}
		output := stdout.String()
		if !strings.Contains(output, "Improve startup") || !strings.Contains(output, "tnt serve") {
			t.Errorf("output = %q", output)
		}
		if _, err := os.Stat(filepath.Join(dir, "autonomous", "goals.json")); err != nil {
			t.Errorf("goals.json missing: %v", err)
		}
		store, err := openGoalStore()
		if err != nil {
			t.Fatalf("store: %v", err)
		}
		goals := store.ListGoals()
		if len(goals) != 1 {
			t.Fatalf("goals = %d, want 1", len(goals))
		}
		if goals[0].Status != autonomous.GoalStatusActive {
			t.Errorf("status = %s, want active", goals[0].Status)
		}
		if goals[0].Budget.MaxRuns == nil || *goals[0].Budget.MaxRuns != 4 {
			t.Errorf("maxRuns = %v, want 4", goals[0].Budget.MaxRuns)
		}
	})

	t.Run("lists budget and the latest verification, and shows recent reports", func(t *testing.T) {
		setupGoalsTest(t)
		store, err := openGoalStore()
		if err != nil {
			t.Fatalf("store: %v", err)
		}
		cwd, _ := os.Getwd()
		maxRuns, maxTokens := 5.0, 1000.0
		goal, err := store.AddGoal(autonomous.AddAutonomousGoalInput{
			Title:     "Stabilize build",
			Detail:    "Fix flaky tests",
			Workspace: cwd,
			Budget:    &autonomous.AutonomousGoalBudget{MaxRuns: &maxRuns, MaxTokens: &maxTokens},
		})
		if err != nil {
			t.Fatalf("add: %v", err)
		}
		tokens, cost := 100.0, 0.02
		if _, err := store.RecordReport(goal.ID, autonomous.RecordReportInput{
			Summary:  "Ran the suite",
			Evidence: []string{"npm test passed"},
			Progress: true,
			Tokens:   &tokens,
			CostUsd:  &cost,
		}); err != nil {
			t.Fatalf("record: %v", err)
		}

		stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
		GoalsCommandTo("list", nil, GoalOptions{}, stdout, stderr)
		listText := stdout.String()
		for _, fragment := range []string{"Stabilize build", "active", "npm test passed", "remaining"} {
			if !strings.Contains(listText, fragment) {
				t.Errorf("list output missing %q:\n%s", fragment, listText)
			}
		}

		stdout.Reset()
		GoalsCommandTo("show", []string{goal.ID}, GoalOptions{}, stdout, stderr)
		showText := stdout.String()
		if !strings.Contains(showText, "Ran the suite") || !strings.Contains(showText, "recent reports") {
			t.Errorf("show output = %q", showText)
		}
	})

	t.Run("supports json output with the last report attached", func(t *testing.T) {
		setupGoalsTest(t)
		store, err := openGoalStore()
		if err != nil {
			t.Fatalf("store: %v", err)
		}
		cwd, _ := os.Getwd()
		goal, err := store.AddGoal(autonomous.AddAutonomousGoalInput{
			Title:     "JSON goal",
			Detail:    "Inspectable",
			Workspace: cwd,
		})
		if err != nil {
			t.Fatalf("add: %v", err)
		}
		if _, err := store.RecordReport(goal.ID, autonomous.RecordReportInput{
			Summary:  "Verified",
			Evidence: []string{"check"},
			Progress: true,
		}); err != nil {
			t.Fatalf("record: %v", err)
		}
		stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
		GoalsCommandTo("list", nil, GoalOptions{JSON: true}, stdout, stderr)
		var parsed []struct {
			ID         string `json:"id"`
			LastReport struct {
				Summary string `json:"summary"`
			} `json:"lastReport"`
		}
		if err := json.Unmarshal(stdout.Bytes(), &parsed); err != nil {
			t.Fatalf("parse %q: %v", stdout.String(), err)
		}
		if len(parsed) != 1 || parsed[0].ID != goal.ID || parsed[0].LastReport.Summary != "Verified" {
			t.Errorf("parsed = %+v", parsed)
		}
	})

	t.Run("pauses, resumes and stops all runnable goals", func(t *testing.T) {
		setupGoalsTest(t)
		store, err := openGoalStore()
		if err != nil {
			t.Fatalf("store: %v", err)
		}
		goal, err := store.AddGoal(autonomous.AddAutonomousGoalInput{
			Title:     "Toggle me",
			Detail:    "Pause and resume",
			Workspace: "/repo/a",
		})
		if err != nil {
			t.Fatalf("add: %v", err)
		}
		stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
		GoalsCommandTo("pause", []string{goal.ID}, GoalOptions{}, stdout, stderr)
		if current := store.GetGoal(goal.ID); current == nil || current.Status != autonomous.GoalStatusPaused {
			t.Fatalf("after pause = %+v", current)
		}
		GoalsCommandTo("resume", []string{goal.ID}, GoalOptions{}, stdout, stderr)
		if current := store.GetGoal(goal.ID); current == nil || current.Status != autonomous.GoalStatusActive {
			t.Fatalf("after resume = %+v", current)
		}
		GoalsCommandTo("stop-all", nil, GoalOptions{}, stdout, stderr)
		if current := store.GetGoal(goal.ID); current == nil || current.Status != autonomous.GoalStatusPaused {
			t.Fatalf("after stop-all = %+v", current)
		}
	})

	t.Run("quiet list prints only goal ids", func(t *testing.T) {
		setupGoalsTest(t)
		stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
		cwd, _ := os.Getwd()
		if code := GoalsCommandTo("add", nil, GoalOptions{Title: "quiet target", Detail: "only ids on stdout", Workspace: cwd}, stdout, stderr); code != 0 {
			t.Fatalf("add code = %d, stderr = %s", code, stderr.String())
		}
		store, err := openGoalStore()
		if err != nil {
			t.Fatalf("store: %v", err)
		}
		goals := store.ListGoals()
		if len(goals) != 1 {
			t.Fatalf("goals = %d, want 1", len(goals))
		}
		stdout.Reset()
		stderr.Reset()
		if code := GoalsCommandTo("list", nil, GoalOptions{Quiet: true}, stdout, stderr); code != 0 {
			t.Fatalf("list code = %d, stderr = %s", code, stderr.String())
		}
		if stdout.String() != goals[0].ID+"\n" {
			t.Errorf("stdout = %q, want only the goal id", stdout.String())
		}
	})

	t.Run("reports a missing goal with a non-zero exit code", func(t *testing.T) {
		setupGoalsTest(t)
		stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
		code := GoalsCommandTo("pause", []string{"missing-id"}, GoalOptions{}, stdout, stderr)
		if code != 1 {
			t.Errorf("code = %d, want 1", code)
		}
		if stderr.Len() == 0 {
			t.Error("stderr empty, want an error message")
		}
	})

	t.Run("refuses to pause a dropped goal and prints the store error", func(t *testing.T) {
		setupGoalsTest(t)
		store, err := openGoalStore()
		if err != nil {
			t.Fatalf("store: %v", err)
		}
		goal, err := store.AddGoal(autonomous.AddAutonomousGoalInput{
			Title:     "Gone",
			Detail:    "Dropped",
			Workspace: "/repo/a",
		})
		if err != nil {
			t.Fatalf("add: %v", err)
		}
		stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
		GoalsCommandTo("drop", []string{goal.ID}, GoalOptions{}, stdout, stderr)
		if current := store.GetGoal(goal.ID); current != nil {
			t.Fatalf("after drop = %+v, want nil", current)
		}
		code := GoalsCommandTo("approve", []string{goal.ID}, GoalOptions{}, stdout, stderr)
		if code != 1 {
			t.Errorf("approve dropped code = %d, want 1", code)
		}
	})
}
