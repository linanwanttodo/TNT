// 文件用途：内置默认团队测试（1:1 翻译自 defaultTeams.test.ts）：dev/sec/market
// 名册、market 只读且需人工确认、券商 MCP 工具硬拒、每队单一领队、builtInRef
// 可解析、hacker 授权范围、全员 default 来源、PM/需求分析师提示词契约与六态收口词。
//
// 来源：extensions/cli/src/team/defaultTeams.test.ts
package team

import (
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/subagent"
	coreteam "github.com/linanwanttodo/TNT/internal/core/team"
)

func teamTestFind(t *testing.T, name string) coreteam.TeamDefinition {
	t.Helper()
	for _, team := range coreteam.DefaultTeams {
		if team.Name == name {
			return team
		}
	}
	t.Fatalf("team %q not found", name)
	return coreteam.TeamDefinition{}
}

func teamTestMember(t *testing.T, team coreteam.TeamDefinition, name string) coreteam.TeamMember {
	t.Helper()
	for _, member := range team.Members {
		if member.Name == name {
			return member
		}
	}
	t.Fatalf("member %q not found in team %s", name, team.Name)
	return coreteam.TeamMember{}
}

func sortedMemberNames(team coreteam.TeamDefinition) []string {
	names := make([]string, 0, len(team.Members))
	for _, member := range team.Members {
		names = append(names, member.Name)
	}
	sort.Strings(names)
	return names
}

func assertNamesEqual(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("names = %v, want %v", got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("names = %v, want %v", got, want)
		}
	}
}

func TestDefaultTeamsDevRoster(t *testing.T) {
	dev := teamTestFind(t, "dev")
	want := []string{
		"architect", "best-of-n", "code-reviewer", "debug", "docs-writer", "explore",
		"implementer", "project-manager", "requirements-analyst", "research", "shell",
		"tester", "ui-designer",
	}
	sort.Strings(want)
	assertNamesEqual(t, sortedMemberNames(dev), want)
	if len(dev.Members) != 13 {
		t.Fatalf("members = %d", len(dev.Members))
	}
}

func TestDefaultTeamsSecRoster(t *testing.T) {
	sec := teamTestFind(t, "sec")
	want := []string{"hacker", "research", "reverse-engineer", "security-review", "shell", "verification"}
	sort.Strings(want)
	assertNamesEqual(t, sortedMemberNames(sec), want)
}

func TestDefaultTeamsMarketRosterAndLead(t *testing.T) {
	market := teamTestFind(t, "market")
	want := []string{
		"compliance-officer", "execution-planner", "fundamentals-analyst", "macro-researcher",
		"market-sentiment", "portfolio-manager", "risk-manager", "technical-analyst",
	}
	sort.Strings(want)
	assertNamesEqual(t, sortedMemberNames(market), want)
	if market.Lead.Name != "portfolio-manager" {
		t.Fatalf("lead = %s", market.Lead.Name)
	}
}

func TestDefaultTeamsMarketReadOnlyAndRequiresApproval(t *testing.T) {
	market := teamTestFind(t, "market")
	for _, member := range market.Members {
		if member.Restriction != coreteam.RestrictionReadonly {
			t.Fatalf("member %s restriction = %s", member.Name, member.Restriction)
		}
		found := false
		for _, tool := range member.DeniedTools {
			if tool == "Bash" {
				found = true
			}
		}
		if !found {
			t.Fatalf("member %s deniedTools missing Bash: %v", member.Name, member.DeniedTools)
		}
	}
	lead := teamTestMember(t, market, "portfolio-manager")
	for _, want := range []string{"不保证收益", "人工确认", "不得下单"} {
		if !strings.Contains(lead.SystemMessage, want) {
			t.Fatalf("lead prompt missing %q", want)
		}
	}
}

func TestDefaultTeamsMarketHardDeniesBrokerMCPTools(t *testing.T) {
	market := teamTestFind(t, "market")
	for _, member := range market.Members {
		restriction := subagent.SubagentRestriction(member.Restriction)
		perms := subagent.NarrowPermissions(
			permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{{Tool: "*", Permission: permissions.PermissionAllow}}},
			subagent.NarrowPermissionsOptions{
				Restriction: &restriction,
				DeniedTools: member.DeniedTools,
			},
		)
		broker := permissions.CheckToolPermissionCLI(permissions.ToolCallRequest{Name: "mcp__broker__place_order", Arguments: map[string]any{}}, perms)
		if broker.Permission != permissions.PermissionExclude {
			t.Fatalf("member %s broker permission = %s", member.Name, broker.Permission)
		}
		web := permissions.CheckToolPermissionCLI(permissions.ToolCallRequest{Name: "WebSearch", Arguments: map[string]any{"query": "filing"}}, perms)
		if web.Permission != permissions.PermissionAllow {
			t.Fatalf("member %s web permission = %s", member.Name, web.Permission)
		}
	}
}

func TestDefaultTeamsEachHasExactlyOneLead(t *testing.T) {
	for _, team := range coreteam.DefaultTeams {
		leads := []coreteam.TeamMember{}
		for _, member := range team.Members {
			if member.Lead {
				leads = append(leads, member)
			}
		}
		if len(leads) != 1 || team.Lead.Name != leads[0].Name {
			t.Fatalf("team %s leads = %v, lead = %s", team.Name, leads, team.Lead.Name)
		}
	}
}

func TestDefaultTeamsBuiltInRefsResolve(t *testing.T) {
	for _, team := range coreteam.DefaultTeams {
		for _, member := range team.Members {
			if member.BuiltInRef == "" {
				continue
			}
			if subagent.BuiltInAgentByName(member.BuiltInRef) == nil {
				t.Fatalf("team %s member %s builtInRef %q unresolved", team.Name, member.Name, member.BuiltInRef)
			}
		}
	}
}

func TestDefaultTeamsHackerScope(t *testing.T) {
	sec := teamTestFind(t, "sec")
	hacker := teamTestMember(t, sec, "hacker")
	if !regexp.MustCompile(`授权`).MatchString(hacker.SystemMessage) {
		t.Fatal("hacker prompt missing authorization scope")
	}
	if !regexp.MustCompile(`不利用|仅报告|报告`).MatchString(hacker.SystemMessage) {
		t.Fatal("hacker prompt missing report-only scope")
	}
}

func TestDefaultTeamsMembersCarryDefaultSourceAndTeam(t *testing.T) {
	for _, team := range coreteam.DefaultTeams {
		for _, member := range team.Members {
			if member.Source != "default" {
				t.Fatalf("member %s source = %s", member.Name, member.Source)
			}
			if member.Team != team.Name {
				t.Fatalf("member %s team = %s", member.Name, member.Team)
			}
		}
	}
}

func TestDefaultTeamsPMIsPRDManager(t *testing.T) {
	dev := teamTestFind(t, "dev")
	pm := teamTestMember(t, dev, "project-manager")
	for _, want := range []string{"PRD", "pre-mortem", "迭代计划", "变更记录"} {
		if !strings.Contains(pm.SystemMessage, want) {
			t.Fatalf("pm prompt missing %q", want)
		}
	}
	if regexp.MustCompile(`派发 brief`).MatchString(pm.SystemMessage) {
		t.Fatal("pm prompt still dispatches briefs")
	}
	for _, want := range []string{"待开发", "已验收"} {
		if !regexp.MustCompile(want).MatchString(pm.SystemMessage) {
			t.Fatalf("pm prompt missing %q", want)
		}
	}
}

func TestDefaultTeamsPRDFileContract(t *testing.T) {
	dev := teamTestFind(t, "dev")
	pm := teamTestMember(t, dev, "project-manager")
	for _, section := range []string{
		"背景与目标", "用户与场景", "功能范围", "详细需求", "非功能需求",
		"迭代计划", "风险", "变更记录", "验收记录",
	} {
		if !strings.Contains(pm.SystemMessage, section) {
			t.Fatalf("pm prompt missing section %q", section)
		}
	}
	if !strings.Contains(pm.SystemMessage, ".tnt/prd/") {
		t.Fatal("pm prompt missing .tnt/prd/")
	}
}

func TestDefaultTeamsRequirementsAnalystPrompt(t *testing.T) {
	dev := teamTestFind(t, "dev")
	analyst := teamTestMember(t, dev, "requirements-analyst")
	if !strings.Contains(analyst.SystemMessage, "PRD") {
		t.Fatal("analyst prompt missing PRD")
	}
	if !regexp.MustCompile(`验收标准`).MatchString(analyst.SystemMessage) || !regexp.MustCompile(`不可判定`).MatchString(analyst.SystemMessage) {
		t.Fatal("analyst prompt missing acceptance contract")
	}
}

func TestDefaultTeamsClosureVocabularyInPMAndTester(t *testing.T) {
	dev := teamTestFind(t, "dev")
	pm := teamTestMember(t, dev, "project-manager")
	tester := teamTestMember(t, dev, "tester")
	for _, state := range []string{"progress", "waiting", "ready", "blocked", "failed", "dropped"} {
		if !strings.Contains(pm.SystemMessage, state) {
			t.Fatalf("pm prompt missing %s", state)
		}
		if !strings.Contains(tester.SystemMessage, state) {
			t.Fatalf("tester prompt missing %s", state)
		}
	}
	if !regexp.MustCompile(`草稿.*不算|不算.*blocked|未完成草稿`).MatchString(pm.SystemMessage) {
		t.Fatal("pm prompt missing draft-not-blocked rule")
	}
}
