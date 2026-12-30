// /loop 命令测试：计划/提示词切分与自动化创建（cron、一次性、五段 cron）。
//
// 来源：extensions/cli/src/ui/commands/handlers/loop.test.ts
package handlers

import (
	"path/filepath"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/services"
)

func TestSplitScheduleAndPrompt(t *testing.T) {
	cases := []struct {
		name       string
		args       []string
		wantSpec   string
		wantPrompt string
	}{
		{"every 20 minutes", []string{"every", "20", "minutes", "check", "the", "CI"}, "every 20 minutes", "check the CI"},
		{"in 30 minutes", []string{"in", "30", "minutes", "run", "it"}, "in 30 minutes", "run it"},
		{"every 6 hours", []string{"every", "6", "hours", "review", "PRs"}, "every 6 hours", "review PRs"},
		{"five field cron", []string{"0", "9", "*", "*", "1-5", "check", "status"}, "0 9 * * 1-5", "check status"},
		{"bogus spec", []string{"bogus", "do", "the", "thing"}, "bogus", "do the thing"},
		{"bare minutes", []string{"20", "run", "tests"}, "20", "run tests"},
		{"no prompt", []string{"every", "20", "minutes"}, "every 20 minutes", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec, prompt := SplitScheduleAndPrompt(tc.args)
			if spec != tc.wantSpec || prompt != tc.wantPrompt {
				t.Fatalf("got (%q, %q), want (%q, %q)", spec, prompt, tc.wantSpec, tc.wantPrompt)
			}
		})
	}
}

func TestHandleLoopCreatesSchedules(t *testing.T) {
	createdIDs := []string{}
	t.Cleanup(func() {
		for _, id := range createdIDs {
			services.DeleteAutomation(id)
		}
	})
	latestAutomation := func(t *testing.T) services.Automation {
		t.Helper()
		automations := services.ListAutomations()
		if len(automations) == 0 {
			t.Fatal("no automation created")
		}
		automation := automations[len(automations)-1]
		createdIDs = append(createdIDs, automation.ID)
		return automation
	}

	t.Run("creates a recurring cron schedule from multi-word args", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		result := HandleLoop([]string{"every", "20", "minutes", "check", "the", "CI"})
		if result.Output == "" {
			t.Fatal("expected output")
		}
		automation := latestAutomation(t)
		if automation.Schedule.Mode != "cron" || automation.Schedule.CronExpr != "*/20 * * * *" {
			t.Fatalf("unexpected schedule: %+v", automation.Schedule)
		}
		if automation.Prompt != "check the CI" || !automation.Recurring {
			t.Fatalf("unexpected automation: %+v", automation)
		}
	})

	t.Run("creates a one-shot schedule from in N minutes", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		HandleLoop([]string{"in", "15", "minutes", "poke", "the", "build"})
		automation := latestAutomation(t)
		if automation.Schedule.Mode != "once" || automation.Prompt != "poke the build" {
			t.Fatalf("unexpected automation: %+v", automation)
		}
	})

	t.Run("creates a cron schedule from five-field cron args", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		HandleLoop([]string{"0", "9", "*", "*", "1-5", "check", "status"})
		automation := latestAutomation(t)
		if automation.Schedule.Mode != "cron" || automation.Schedule.CronExpr != "0 9 * * 1-5" {
			t.Fatalf("unexpected schedule: %+v", automation.Schedule)
		}
		if automation.Prompt != "check status" {
			t.Fatalf("unexpected prompt: %q", automation.Prompt)
		}
	})
}

var _ = filepath.Join
