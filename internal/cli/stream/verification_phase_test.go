// 验证阶段测试：观察项目检查结果，按批次与重试预算决定继续、要求验证或失败。
//
// 来源：extensions/cli/src/stream/verificationPhase.test.ts
package stream_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/loop"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func verificationWorkspace(t *testing.T, scripts map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	data, err := json.Marshal(map[string]any{"scripts": scripts})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func verificationEditDetails() *corestream.ToolOutcomeDetails {
	output := "Successfully edited"
	return &corestream.ToolOutcomeDetails{
		Arguments: map[string]any{"file_path": "src/a.ts"},
		Output:    &output,
	}
}

func verificationBashDetails(command, output string) *corestream.ToolOutcomeDetails {
	return &corestream.ToolOutcomeDetails{
		Arguments: map[string]any{"command": command},
		Output:    &output,
	}
}

func verificationBashOutcomeDetails(command, output string, outcome loop.ToolRunOutcome) *corestream.ToolOutcomeDetails {
	details := verificationBashDetails(command, output)
	details.Outcome = &outcome
	return details
}

func withVerificationPhase(t *testing.T, dir string, fn func(ctx context.Context, phase *corestream.VerificationPhase)) {
	t.Helper()
	util.RunInWorkspaceScope(context.Background(), dir, func(ctx context.Context) struct{} {
		fn(ctx, corestream.NewVerificationPhase(ctx))
		return struct{}{}
	})
}

func TestVerificationPhaseObserveAndDecide(t *testing.T) {
	t.Run("ignores a check that ran in the same batch as an edit", func(t *testing.T) {
		dir := verificationWorkspace(t, map[string]string{"test": "node check.mjs"})
		withVerificationPhase(t, dir, func(_ context.Context, phase *corestream.VerificationPhase) {
			phase.Observe("Edit", true, verificationEditDetails(), 1)
			phase.Observe("Bash", true, verificationBashDetails("npm test", "PASS"), 1)
			if got := phase.Decide().Kind; got != "prompt" {
				t.Fatalf("kind = %q, want prompt", got)
			}
			phase.Observe("Bash", true, verificationBashDetails("npm test", "PASS"), 2)
			if got := phase.Decide().Kind; got != "done" {
				t.Fatalf("kind = %q, want done", got)
			}
		})
	})

	t.Run("treats a persistent shell's non-zero exit as a failed check", func(t *testing.T) {
		dir := verificationWorkspace(t, map[string]string{"test": "node check.mjs"})
		withVerificationPhase(t, dir, func(_ context.Context, phase *corestream.VerificationPhase) {
			phase.Observe("Edit", true, verificationEditDetails(), 1)
			phase.Observe("Bash", true, verificationBashDetails("npm run test", "Exit code 1\nFAIL: nope"), 2)
			decision := phase.Decide()
			if decision.Kind != "prompt" {
				t.Fatalf("kind = %q, want prompt", decision.Kind)
			}
			if !strings.Contains(decision.Prompt, "FAIL: nope") {
				t.Fatalf("prompt = %q", decision.Prompt)
			}
		})
	})

	t.Run("does not count an unrelated shell command as a check", func(t *testing.T) {
		dir := verificationWorkspace(t, map[string]string{"test": "node check.mjs"})
		withVerificationPhase(t, dir, func(_ context.Context, phase *corestream.VerificationPhase) {
			phase.Observe("Edit", true, verificationEditDetails(), 1)
			phase.Observe("Bash", true, verificationBashDetails("echo test passed", "test"), 2)
			if got := phase.Decide().Kind; got != "prompt" {
				t.Fatalf("kind = %q, want prompt", got)
			}
		})
	})

	t.Run("fails a check whose command timed out", func(t *testing.T) {
		dir := verificationWorkspace(t, map[string]string{"test": "node check.mjs"})
		withVerificationPhase(t, dir, func(_ context.Context, phase *corestream.VerificationPhase) {
			phase.Observe("Edit", true, verificationEditDetails(), 1)
			phase.Observe("Bash", true, verificationBashOutcomeDetails(
				"npm run test",
				"running\n\n[Command timed out after 180 seconds of no output.]",
				loop.ToolRunOutcome{Status: "timeout", Reason: "the command timed out before it reported a result"},
			), 2)
			decision := phase.Decide()
			if decision.Kind != "prompt" {
				t.Fatalf("kind = %q, want prompt", decision.Kind)
			}
			for _, want := range []string{"do not pass", "the command timed out before it reported a result"} {
				if !strings.Contains(decision.Prompt, want) {
					t.Fatalf("prompt = %q, want %q", decision.Prompt, want)
				}
			}
		})
	})

	t.Run("fails a check whose output says the command timed out", func(t *testing.T) {
		dir := verificationWorkspace(t, map[string]string{"test": "node check.mjs"})
		withVerificationPhase(t, dir, func(_ context.Context, phase *corestream.VerificationPhase) {
			phase.Observe("Edit", true, verificationEditDetails(), 1)
			phase.Observe("Bash", true, verificationBashDetails(
				"npm run test",
				"running\n\n[Command timed out after 180 seconds of no output.]",
			), 2)
			decision := phase.Decide()
			if decision.Kind != "prompt" {
				t.Fatalf("kind = %q, want prompt", decision.Kind)
			}
			for _, want := range []string{"do not pass", "the command timed out before it reported a result"} {
				if !strings.Contains(decision.Prompt, want) {
					t.Fatalf("prompt = %q, want %q", decision.Prompt, want)
				}
			}
		})
	})

	t.Run("leaves a check that was moved to the background owed", func(t *testing.T) {
		dir := verificationWorkspace(t, map[string]string{"test": "node check.mjs"})
		withVerificationPhase(t, dir, func(_ context.Context, phase *corestream.VerificationPhase) {
			phase.Observe("Edit", true, verificationEditDetails(), 1)
			phase.Observe("Bash", true, verificationBashOutcomeDetails(
				"npm run test",
				"Command started in background. Job ID: job-1",
				loop.ToolRunOutcome{
					Status: "background",
					Reason: "the command was started in the background and has not reported a result yet",
				},
			), 2)
			decision := phase.Decide()
			if decision.Kind != "prompt" {
				t.Fatalf("kind = %q, want prompt", decision.Kind)
			}
			if !strings.Contains(decision.Prompt, "have not verified them") {
				t.Fatalf("prompt = %q", decision.Prompt)
			}
		})
	})

	t.Run("accepts a check the project runs by its own command", func(t *testing.T) {
		dir := verificationWorkspace(t, map[string]string{"test": "vitest run"})
		withVerificationPhase(t, dir, func(_ context.Context, phase *corestream.VerificationPhase) {
			phase.Observe("Edit", true, verificationEditDetails(), 1)
			phase.Observe("Bash", true, verificationBashDetails("npx vitest run", "PASS"), 2)
			if got := phase.Decide().Kind; got != "done" {
				t.Fatalf("kind = %q, want done", got)
			}
		})
	})

	t.Run("fails after the retry budget is spent", func(t *testing.T) {
		dir := verificationWorkspace(t, map[string]string{"test": "node check.mjs"})
		withVerificationPhase(t, dir, func(_ context.Context, phase *corestream.VerificationPhase) {
			phase.Observe("Edit", true, verificationEditDetails(), 1)
			for attempt := 0; attempt < corestream.MAX_VERIFICATION_ROUNDS; attempt++ {
				if got := phase.Decide().Kind; got != "prompt" {
					t.Fatalf("attempt %d kind = %q, want prompt", attempt, got)
				}
			}
			if got := phase.Decide().Kind; got != "failed" {
				t.Fatalf("kind = %q, want failed", got)
			}
		})
	})
}
