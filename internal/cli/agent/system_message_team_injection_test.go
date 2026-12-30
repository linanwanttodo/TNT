// 活动团队受理块测试：userRules 段携带活动团队受理块，无团队时消失；
// 解析走 getTeam 并命名名册自己的团队；同输入两次调用文本一致；与目标对齐并存且有序。
//
// 来源：extensions/cli/src/agent/systemMessage.teamInjection.test.ts
package agent_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	coreagent "github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/prompt"
	"github.com/linanwanttodo/TNT/internal/core/team"
)

const teamLeadPrompt = `---
name: lead
description: Leads the dev team
team: dev
lead: true
---

You lead the dev team: break the work down, dispatch briefs, collect verdicts.
`

func setupTeamProject(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	project := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", home)
	t.Setenv("HOME", home)
	t.Setenv("TNT_DISABLE_RTK", "1")
	t.Chdir(project)
	teamDir := filepath.Join(project, ".tnt", "teams", "dev")
	if err := os.MkdirAll(teamDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(teamDir, "lead.md"), []byte(teamLeadPrompt), 0o644); err != nil {
		t.Fatal(err)
	}
	team.InvalidateTeamCache()
	t.Cleanup(team.InvalidateTeamCache)
	return project
}

func teamRulesText(sections []prompt.SystemMessageSection) string {
	parts := []string{}
	for _, section := range sections {
		if strings.HasPrefix(section.Name, "userRules") {
			parts = append(parts, section.Text)
		}
	}
	return strings.Join(parts, "")
}

func setTeamHost(activeTeam *string, goal *string) func() {
	host := coreagent.SystemMessageHost{
		GetTeam: func(name, cwd string) *coreagent.Team {
			if found := team.GetTeam(name, cwd); found != nil {
				return &coreagent.Team{Name: found.Name}
			}
			return nil
		},
	}
	if activeTeam != nil {
		host.SessionActiveTeam = func() string { return *activeTeam }
	}
	if goal != nil {
		host.SessionGoal = func() string { return *goal }
	}
	coreagent.SetSystemMessageHost(host)
	return func() { coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{}) }
}

func TestTeamLeadPromptInUserRules(t *testing.T) {
	t.Run("carries the reception block for the active team, and drops it when none is active", func(t *testing.T) {
		setupTeamProject(t)
		active := "dev"
		cleanup := setTeamHost(&active, nil)
		defer cleanup()

		sections := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
		rules := teamRulesText(sections)
		if !strings.Contains(rules, "team-reception") {
			t.Fatalf("missing team-reception:\n%s", rules)
		}
		if !strings.Contains(rules, `source="dev"`) {
			t.Fatalf("missing team source:\n%s", rules)
		}

		active = ""
		off := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
		if strings.Contains(teamRulesText(off), "team-reception") {
			t.Fatal("expected no team-reception without active team")
		}
	})

	t.Run("resolves through getTeam so the block names the roster's own team", func(t *testing.T) {
		project := setupTeamProject(t)
		active := "dev"
		cleanup := setTeamHost(&active, nil)
		defer cleanup()

		found := team.GetTeam("dev", project)
		if found == nil || found.Name != "dev" {
			t.Fatalf("team.GetTeam = %+v", found)
		}
		sections := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
		if !strings.Contains(teamRulesText(sections), `source="`+found.Name+`"`) {
			t.Error("rules should name the roster team")
		}
	})

	t.Run("latches: two calls with the same active team produce the same text", func(t *testing.T) {
		setupTeamProject(t)
		active := "dev"
		cleanup := setTeamHost(&active, nil)
		defer cleanup()

		first := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
		second := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
		if len(first) != len(second) {
			t.Fatalf("section count moved: %d vs %d", len(first), len(second))
		}
		for i := range first {
			if first[i] != second[i] {
				t.Fatalf("section %d moved", i)
			}
		}
	})

	t.Run("does not add a team-lead rules block when no rules and no team exist", func(t *testing.T) {
		setupTeamProject(t)
		cleanup := setTeamHost(nil, nil)
		defer cleanup()
		sections := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
		for _, section := range sections {
			if strings.HasPrefix(section.Name, "userRules") {
				t.Fatalf("unexpected userRules section: %s", section.Name)
			}
		}
	})

	t.Run("resolves a default team's builtInRef lead to the same reception block", func(t *testing.T) {
		setupTeamProject(t)
		active := "sec"
		cleanup := setTeamHost(&active, nil)
		defer cleanup()

		sections := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
		rules := teamRulesText(sections)
		if !strings.Contains(rules, `source="sec"`) {
			t.Errorf("rules missing sec source:\n%s", rules)
		}
		if !strings.Contains(rules, "the sec team is active") {
			t.Errorf("rules missing active team phrase:\n%s", rules)
		}
	})

	t.Run("injects the receptionist discipline, not the lead prompt", func(t *testing.T) {
		setupTeamProject(t)
		active := "dev"
		cleanup := setTeamHost(&active, nil)
		defer cleanup()

		rules := teamRulesText(coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, ""))
		if !strings.Contains(rules, "team-reception") {
			t.Error("rules missing team-reception")
		}
		if !strings.Contains(rules, "the dev team is active") {
			t.Error("rules missing active team phrase")
		}
		if strings.Contains(rules, "You lead the dev team") {
			t.Error("lead prompt should stay out")
		}
	})

	t.Run("keeps the discipline beside the goal alignment block", func(t *testing.T) {
		setupTeamProject(t)
		active := "dev"
		goal := "把 goal-PRD 流程接完"
		cleanup := setTeamHost(&active, &goal)
		defer cleanup()

		rules := teamRulesText(coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, ""))
		if !strings.Contains(rules, "goal-align") || !strings.Contains(rules, "team-reception") {
			t.Fatalf("rules missing blocks:\n%s", rules)
		}
		if strings.Index(rules, "goal-align") >= strings.Index(rules, "team-reception") {
			t.Error("goal-align should come before team-reception")
		}
	})
}
