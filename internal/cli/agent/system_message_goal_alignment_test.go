// 会话目标的对齐行与 autoConvoke 指令在 userRules 段里的测试。
//
// 来源：extensions/cli/src/agent/systemMessage.goalAlignment.test.ts
package agent_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	coreagent "github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/prompt"
	"github.com/linanwanttodo/TNT/internal/core/team"
)

const goalAlignmentGoal = "让 /goal 命令的输出带上下文"

func sectionNames(sections []prompt.SystemMessageSection) []string {
	names := []string{}
	for _, section := range sections {
		names = append(names, section.Name)
	}
	return names
}

func goalRulesText(sections []prompt.SystemMessageSection) string {
	parts := []string{}
	for _, section := range sections {
		if strings.HasPrefix(section.Name, "userRules") {
			parts = append(parts, section.Text)
		}
	}
	return strings.Join(parts, "")
}

func setupGoalProject(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	project := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", home)
	t.Setenv("HOME", home)
	t.Setenv("TNT_DISABLE_RTK", "1")
	t.Chdir(project)
	team.InvalidateTeamCache()
	return project
}

func writeGoalProjectSetting(t *testing.T, project, key string, value any) {
	t.Helper()
	dir := filepath.Join(project, ".tnt")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := ""
	if key == "team.autoConvoke" {
		flag := "false"
		if value == true {
			flag = "true"
		}
		content = `{"team":{"autoConvoke":` + flag + `}}`
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	// 标量读取只在项目受信任后才应用项目层。
	config.TrustProject(project)
}

func TestGoalAlignmentLineInUserRules(t *testing.T) {
	t.Run("is absent without a goal: the session is byte-identical to the no-goal shape", func(t *testing.T) {
		setupGoalProject(t)
		coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{})
		t.Cleanup(func() { coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{}) })
		sections := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
		for _, section := range sections {
			if strings.HasPrefix(section.Name, "userRules") {
				t.Fatalf("unexpected userRules section: %s text=%q all=%v", section.Name, section.Text, sectionNames(sections))
			}
		}
	})

	t.Run("carries the goal text without a team active: the generic layer works alone", func(t *testing.T) {
		setupGoalProject(t)
		coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{
			SessionGoal: func() string { return goalAlignmentGoal },
		})
		t.Cleanup(func() { coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{}) })
		sections := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
		rules := goalRulesText(sections)
		if !strings.Contains(rules, goalAlignmentGoal) {
			t.Errorf("rules missing goal: %s", rules)
		}
		if !strings.Contains(rules, "goal-align") {
			t.Errorf("rules missing goal-align marker: %s", rules)
		}
		if strings.Contains(rules, "team-reception") {
			t.Errorf("rules should not have team reception: %s", rules)
		}
	})

	t.Run("stays present when a team is active, next to the reception discipline", func(t *testing.T) {
		project := setupGoalProject(t)
		teamDir := filepath.Join(project, ".tnt", "teams", "dev")
		if err := os.MkdirAll(teamDir, 0o755); err != nil {
			t.Fatal(err)
		}
		lead := "---\nname: lead\ndescription: Leads the dev team\nteam: dev\nlead: true\n---\n\nYou lead the dev team.\n"
		if err := os.WriteFile(filepath.Join(teamDir, "lead.md"), []byte(lead), 0o644); err != nil {
			t.Fatal(err)
		}
		team.InvalidateTeamCache()
		coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{
			SessionGoal:       func() string { return goalAlignmentGoal },
			SessionActiveTeam: func() string { return "dev" },
			GetTeam: func(name, cwd string) *coreagent.Team {
				if found := team.GetTeam(name, cwd); found != nil {
					return &coreagent.Team{Name: found.Name}
				}
				return nil
			},
		})
		t.Cleanup(func() { coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{}) })

		sections := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
		rules := goalRulesText(sections)
		for _, want := range []string{"goal-align", goalAlignmentGoal} {
			if !strings.Contains(rules, want) {
				t.Errorf("rules missing %q", want)
			}
		}
	})

	t.Run("disappears on the next turn after /goal clear", func(t *testing.T) {
		setupGoalProject(t)
		goal := goalAlignmentGoal
		coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{
			SessionGoal: func() string { return goal },
		})
		t.Cleanup(func() { coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{}) })
		coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")

		goal = ""
		after := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
		for _, section := range after {
			if strings.HasPrefix(section.Name, "userRules") {
				t.Fatalf("unexpected userRules section after clear: %s", section.Name)
			}
		}
	})

	t.Run("does not move between calls with the same goal (volatile latch)", func(t *testing.T) {
		setupGoalProject(t)
		coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{
			SessionGoal: func() string { return goalAlignmentGoal },
		})
		t.Cleanup(func() { coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{}) })
		first := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
		second := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
		if len(first) != len(second) {
			t.Fatalf("section count moved: %d vs %d", len(first), len(second))
		}
		for i := range first {
			if first[i] != second[i] {
				t.Fatalf("section %d moved: %+v vs %+v", i, first[i], second[i])
			}
		}
	})
}

func TestAutoConvokeInstructionInUserRules(t *testing.T) {
	t.Run("is absent when the switch is unset or false: no auto-convoke is the anti-goal guard", func(t *testing.T) {
		project := setupGoalProject(t)
		coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{
			SessionGoal: func() string { return goalAlignmentGoal },
		})
		t.Cleanup(func() { coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{}) })

		unset := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
		if strings.Contains(goalRulesText(unset), "convoke") {
			t.Error("unexpected convoke without switch")
		}
		writeGoalProjectSetting(t, project, "team.autoConvoke", false)
		off := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
		if strings.Contains(goalRulesText(off), "convoke") {
			t.Error("unexpected convoke with switch false")
		}
	})

	t.Run("carries the convoke instruction when the switch is true, riding the volatile section", func(t *testing.T) {
		project := setupGoalProject(t)
		writeGoalProjectSetting(t, project, "team.autoConvoke", true)
		coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{
			SessionGoal: func() string { return goalAlignmentGoal },
		})
		t.Cleanup(func() { coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{}) })

		sections := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
		rules := goalRulesText(sections)
		for _, want := range []string{"goal-align", "team-convoke"} {
			if !strings.Contains(rules, want) {
				t.Errorf("rules missing %q:\n%s", want, rules)
			}
		}
	})

	t.Run("vanishes on the next turn when the switch turns off", func(t *testing.T) {
		project := setupGoalProject(t)
		writeGoalProjectSetting(t, project, "team.autoConvoke", true)
		coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{
			SessionGoal: func() string { return goalAlignmentGoal },
		})
		t.Cleanup(func() { coreagent.SetSystemMessageHost(coreagent.SystemMessageHost{}) })
		coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")

		writeGoalProjectSetting(t, project, "team.autoConvoke", false)
		after := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, nil, nil, false, "")
		if strings.Contains(goalRulesText(after), "team-convoke") {
			t.Error("convoke instruction should vanish when switch off")
		}
	})
}
