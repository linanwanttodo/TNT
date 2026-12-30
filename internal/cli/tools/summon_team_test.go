// SummonTeam：lead 简报、roster 选择与校验、计划预览、工作流/旧路径派发与失败封装。
// 来源：extensions/cli/src/tools/summonTeam.test.ts
package tools_test

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func devTeamRoster() tools.TeamRoster {
	lead := tools.TeamRosterMember{Name: "project-manager", Description: "manages the dev team", Lead: true}
	return tools.TeamRoster{
		Name: "dev",
		Lead: &lead,
		Members: []tools.TeamRosterMember{
			lead,
			{Name: "implementer", Description: "writes the code"},
			{Name: "tester", Description: "writes and runs tests"},
			{Name: "code-reviewer", Description: "reviews changes"},
		},
	}
}

func resetSummonHooks() {
	tools.LoadTeamsHook = nil
	tools.GetSessionActiveTeamHook = nil
	tools.ResolveHostedAgentStateHook = nil
	tools.CurrentEngineSessionIDProvider = nil
	tools.BeginTeamRunHook = nil
	tools.FinishTeamRunHook = nil
	tools.BuildTeamWorkflowHook = nil
	tools.StartTeamWorkflowRunHook = nil
	tools.RunLegacyTeamSummonHook = nil
	tools.IsLegacyTeamDispatchHook = nil
	tools.RunInTeamRunScopeHook = nil
	tools.TeamWorkflowLimitsHook = nil
	tools.GetCurrentTeamRunIDProvider = nil
	tools.GetCurrentTeamRunMemberHook = nil
	tools.GetTeamBriefsHook = nil
}

func setupSummonHooks(t *testing.T) {
	t.Helper()
	resetSummonHooks()
	t.Cleanup(resetSummonHooks)
	teams := []tools.TeamRoster{devTeamRoster()}
	active := "dev"
	tools.LoadTeamsHook = func() []tools.TeamRoster { return teams }
	tools.GetSessionActiveTeamHook = func() string { return active }
	tools.ResolveHostedAgentStateHook = func(name string) *tools.ModelAgentState {
		return &tools.ModelAgentState{Name: name}
	}
	tools.CurrentEngineSessionIDProvider = func() string { return "parent-session-id" }
	tools.BuildTeamWorkflowHook = func(team *tools.TeamRoster, goal string, mode tools.TeamRunMode, members []tools.TeamRosterMember) tools.TeamWorkflowPlan {
		return tools.TeamWorkflowPlan{Script: "workflow", Name: team.Name}
	}
	tools.StartTeamWorkflowRunHook = func(plan tools.TeamWorkflowPlan, resolved *tools.ResolvedSummon, context *tools.ToolRunContext) tools.TeamExecutionResult {
		return tools.TeamExecutionResult{Success: true, Response: "lead report"}
	}
	_ = teams
	_ = active
}

func TestSummonTeamLeadBrief(t *testing.T) {
	team := devTeamRoster()

	t.Run("carries the goal and the roster descriptions, without the lead", func(t *testing.T) {
		brief := tools.ComposeLeadBrief(team, "ship the feature", tools.LeadBriefOptions{})
		if !strings.Contains(brief, "ship the feature") || !strings.Contains(brief, "You are the lead of the dev team.") {
			t.Fatalf("brief = %s", brief)
		}
		for _, member := range team.Members {
			if member.Lead {
				continue
			}
			want := "- " + member.Name + ": " + member.Description
			if !strings.Contains(brief, want) {
				t.Fatalf("brief missing %q", want)
			}
		}
		if strings.Contains(brief, "- project-manager:") {
			t.Fatal("lead must not appear in roster list")
		}
		if !strings.Contains(brief, "Subagent tool") {
			t.Fatal("brief must mention the Subagent tool")
		}
	})

	t.Run("tells a serial lead to run the members one at a time, in order", func(t *testing.T) {
		brief := tools.ComposeLeadBrief(team, "ship the feature", tools.LeadBriefOptions{Mode: tools.TeamRunModeSerial})
		for _, want := range []string{"Run strategy: serial", "one at a time, in the order listed", "do not start a member until the previous"} {
			if !strings.Contains(brief, want) {
				t.Fatalf("brief missing %q", want)
			}
		}
	})

	t.Run("tells a parallel lead to dispatch non-overlapping members together", func(t *testing.T) {
		brief := tools.ComposeLeadBrief(team, "ship the feature", tools.LeadBriefOptions{Mode: tools.TeamRunModeParallel})
		for _, want := range []string{"Run strategy: parallel", "together in one batch", "non-overlapping scopes run together"} {
			if !strings.Contains(brief, want) {
				t.Fatalf("brief missing %q", want)
			}
		}
	})

	t.Run("lets an auto lead decide the order", func(t *testing.T) {
		brief := tools.ComposeLeadBrief(team, "ship the feature", tools.LeadBriefOptions{Mode: tools.TeamRunModeAuto})
		for _, want := range []string{"Run strategy: auto", "Decide the order yourself"} {
			if !strings.Contains(brief, want) {
				t.Fatalf("brief missing %q", want)
			}
		}
	})

	t.Run("lists only the requested members and says so", func(t *testing.T) {
		implementer := tools.TeamRosterMember{Name: "implementer", Description: "writes the code"}
		brief := tools.ComposeLeadBrief(team, "ship the feature", tools.LeadBriefOptions{Members: []tools.TeamRosterMember{implementer}})
		if !strings.Contains(brief, "- implementer: writes the code") {
			t.Fatalf("brief missing implementer: %s", brief)
		}
		if strings.Contains(brief, "- tester:") {
			t.Fatal("unrequested member must not be listed")
		}
		if !strings.Contains(brief, "Only these members are in scope for this run") {
			t.Fatal("brief must say the scope is narrowed")
		}
	})
}

func TestSummonTeamTool(t *testing.T) {
	tool := tools.SummonTeamTool

	t.Run("states the frozen intercom and the legacy switch in its description", func(t *testing.T) {
		for _, want := range []string{"Members cannot message each other during the run", "TNT_TEAM_LEGACY=1"} {
			if !strings.Contains(tool.Description, want) {
				t.Fatalf("description missing %q", want)
			}
		}
	})

	t.Run("workflow path returns the lead report in the usual envelope", func(t *testing.T) {
		setupSummonHooks(t)
		var ledgerStatus string
		tools.BeginTeamRunHook = func(input tools.TeamRunInput) tools.TeamRunLedger { return tools.TeamRunLedger{RunID: "team-run-1"} }
		tools.FinishTeamRunHook = func(runID, status string) { ledgerStatus = status }
		result, err := tool.Run(map[string]any{"goal": "ship the feature"}, &tools.ToolRunContext{ToolCallID: "call-1", ParallelToolCallCount: 1})
		if err != nil {
			t.Fatal(err)
		}
		output := tools.ToolResultContent(result)
		for _, want := range []string{"lead report", "status: completed"} {
			if !strings.Contains(output, want) {
				t.Fatalf("output missing %q:\n%s", want, output)
			}
		}
		if ledgerStatus != "completed" {
			t.Fatalf("ledger status = %q", ledgerStatus)
		}
	})

	t.Run("marks the ledger run failed when the lead fails", func(t *testing.T) {
		setupSummonHooks(t)
		var ledgerStatus string
		tools.BeginTeamRunHook = func(input tools.TeamRunInput) tools.TeamRunLedger { return tools.TeamRunLedger{RunID: "team-run-1"} }
		tools.FinishTeamRunHook = func(runID, status string) { ledgerStatus = status }
		tools.StartTeamWorkflowRunHook = func(plan tools.TeamWorkflowPlan, resolved *tools.ResolvedSummon, context *tools.ToolRunContext) tools.TeamExecutionResult {
			return tools.TeamExecutionResult{Success: false, Error: "lead stopped"}
		}
		result, err := tool.Run(map[string]any{"goal": "ship the feature"}, &tools.ToolRunContext{})
		if err != nil {
			t.Fatal(err)
		}
		output := tools.ToolResultContent(result)
		for _, want := range []string{"lead stopped", "status: failed"} {
			if !strings.Contains(output, want) {
				t.Fatalf("output missing %q:\n%s", want, output)
			}
		}
		if ledgerStatus != "failed" {
			t.Fatalf("ledger status = %q", ledgerStatus)
		}
	})

	t.Run("rejects an unknown member before dispatching", func(t *testing.T) {
		setupSummonHooks(t)
		dispatched := false
		tools.StartTeamWorkflowRunHook = func(plan tools.TeamWorkflowPlan, resolved *tools.ResolvedSummon, context *tools.ToolRunContext) tools.TeamExecutionResult {
			dispatched = true
			return tools.TeamExecutionResult{Success: true, Response: "lead report"}
		}
		result, err := tool.Run(map[string]any{"goal": "ship the feature", "members": []any{"no-such-member"}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(tools.ToolResultContent(result), "not a dispatchable member") {
			t.Fatalf("output = %s", tools.ToolResultContent(result))
		}
		if dispatched {
			t.Fatal("must not dispatch on unknown member")
		}
	})

	t.Run("rejects more members than one run may dispatch", func(t *testing.T) {
		setupSummonHooks(t)
		tooMany := make([]any, tools.MAX_TEAM_RUN_MEMBERS+1)
		for i := range tooMany {
			tooMany[i] = "member-" + itoa(i)
		}
		result, err := tool.Run(map[string]any{"goal": "ship the feature", "members": tooMany}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(tools.ToolResultContent(result), "at most 16") {
			t.Fatalf("output = %s", tools.ToolResultContent(result))
		}
	})

	t.Run("rejects an unknown mode before dispatching", func(t *testing.T) {
		setupSummonHooks(t)
		result, err := tool.Run(map[string]any{"goal": "ship the feature", "mode": "everyone-at-once"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(tools.ToolResultContent(result), "Unknown run mode") {
			t.Fatalf("output = %s", tools.ToolResultContent(result))
		}
	})

	t.Run("lists rosters when several exist and none can be chosen", func(t *testing.T) {
		setupSummonHooks(t)
		second := devTeamRoster()
		second.Name = "sec"
		tools.LoadTeamsHook = func() []tools.TeamRoster { return []tools.TeamRoster{devTeamRoster(), second} }
		tools.GetSessionActiveTeamHook = func() string { return "" }
		result, err := tool.Run(map[string]any{"goal": "ship the feature"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		output := tools.ToolResultContent(result)
		for _, want := range []string{"No roster could be chosen", "dev", "sec", "status: failed"} {
			if !strings.Contains(output, want) {
				t.Fatalf("output missing %q:\n%s", want, output)
			}
		}
	})

	t.Run("names the requested roster without a prior /team activation", func(t *testing.T) {
		setupSummonHooks(t)
		tools.GetSessionActiveTeamHook = func() string { return "" }
		result, err := tool.Run(map[string]any{"team": "dev", "goal": "ship the feature"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(tools.ToolResultContent(result), "status: failed") {
			t.Fatalf("output = %s", tools.ToolResultContent(result))
		}
	})

	t.Run("runs with no stated goal when the main agent decides not to set one", func(t *testing.T) {
		setupSummonHooks(t)
		result, err := tool.Run(map[string]any{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		output := tools.ToolResultContent(result)
		for _, notWant := range []string{"needs a goal", "status: failed"} {
			if strings.Contains(output, notWant) {
				t.Fatalf("output must not contain %q:\n%s", notWant, output)
			}
		}
	})

	t.Run("returns a clear failure when the active team has no lead", func(t *testing.T) {
		setupSummonHooks(t)
		broken := devTeamRoster()
		broken.Name = "broken"
		broken.Lead = nil
		for i := range broken.Members {
			broken.Members[i].Lead = false
		}
		tools.LoadTeamsHook = func() []tools.TeamRoster { return []tools.TeamRoster{broken} }
		tools.GetSessionActiveTeamHook = func() string { return "broken" }
		result, err := tool.Run(map[string]any{"goal": "ship the feature"}, nil)
		if err != nil {
			t.Fatal(err)
		}
		output := tools.ToolResultContent(result)
		for _, want := range []string{"Team broken has no lead", "status: failed"} {
			if !strings.Contains(output, want) {
				t.Fatalf("output missing %q:\n%s", want, output)
			}
		}
	})
}

func TestSummonTeamPreviewsAndLegacy(t *testing.T) {
	tool := tools.SummonTeamTool

	t.Run("previews team, mode, members and limits without dispatching", func(t *testing.T) {
		setupSummonHooks(t)
		tools.TeamWorkflowLimitsHook = func(mode tools.TeamRunMode, memberCount int) tools.TeamWorkflowLimits {
			concurrency := 2
			maxAgents := 4
			return tools.TeamWorkflowLimits{Concurrency: &concurrency, MaxAgents: &maxAgents}
		}
		result, err := tool.Preprocess(map[string]any{
			"goal":    "ship the feature",
			"mode":    "parallel",
			"members": []any{"implementer", "tester"},
		})
		if err != nil {
			t.Fatal(err)
		}
		text := result.Preview[0].Content
		for _, want := range []string{
			"SummonTeam: dev (parallel)",
			"implementer, tester",
			"Concurrency: 2, max agents: 4",
			"cannot message each other",
			"TNT_TEAM_LEGACY=1",
		} {
			if !strings.Contains(text, want) {
				t.Fatalf("preview missing %q:\n%s", want, text)
			}
		}
	})

	t.Run("previews the resolution error instead of throwing", func(t *testing.T) {
		setupSummonHooks(t)
		result, err := tool.Preprocess(map[string]any{"goal": "ship the feature", "members": []any{"no-such-member"}})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(result.Preview[0].Content, "not a dispatchable member") {
			t.Fatalf("preview = %s", result.Preview[0].Content)
		}
	})

	t.Run("legacy dispatch calls the legacy hook and streams completion", func(t *testing.T) {
		setupSummonHooks(t)
		tools.IsLegacyTeamDispatchHook = func() bool { return true }
		legacyCalls := 0
		tools.RunLegacyTeamSummonHook = func(resolved *tools.ResolvedSummon, context *tools.ToolRunContext) tools.TeamExecutionResult {
			legacyCalls++
			if resolved.Mode != tools.TeamRunModeSerial {
				t.Fatalf("mode = %s", resolved.Mode)
			}
			brief := tools.ComposeLeadBrief(resolved.Team, resolved.Goal, tools.LeadBriefOptions{Mode: resolved.Mode, Members: resolved.Members})
			if !strings.Contains(brief, "Run strategy: serial") {
				t.Fatalf("brief = %s", brief)
			}
			return tools.TeamExecutionResult{Success: true, Response: "lead report"}
		}
		result, err := tool.Run(map[string]any{
			"goal":    "ship the feature",
			"mode":    "serial",
			"members": []any{"tester", "implementer"},
		}, &tools.ToolRunContext{ToolCallID: "call-1", ParallelToolCallCount: 1})
		if err != nil {
			t.Fatal(err)
		}
		if legacyCalls != 1 {
			t.Fatalf("legacy calls = %d", legacyCalls)
		}
		output := tools.ToolResultContent(result)
		for _, want := range []string{"lead report", "status: completed"} {
			if !strings.Contains(output, want) {
				t.Fatalf("output missing %q:\n%s", want, output)
			}
		}
	})

	t.Run("previews the legacy path as legacy", func(t *testing.T) {
		setupSummonHooks(t)
		tools.IsLegacyTeamDispatchHook = func() bool { return true }
		result, err := tool.Preprocess(map[string]any{"goal": "ship the feature"})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(result.Preview[0].Content, "legacy lead dispatch (TNT_TEAM_LEGACY=1)") {
			t.Fatalf("preview = %s", result.Preview[0].Content)
		}
	})

	// TS 的 confirmation gate 断言默认权限表与工作流执行明细；
	// Go 的权限表在 core/permissions 与工作流执行器分属其它批次，这里只验证工具层预览。
	t.Log("shortcut: permission policy defaults and workflow execution trace assertions are covered in core/permissions and workflow packages")
}
