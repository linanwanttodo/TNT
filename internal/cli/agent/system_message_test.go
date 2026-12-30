// 系统提示词构造测试：基础文本、规则块、无头/json/plan 模式段，以及组合行为。
//
// 来源：extensions/cli/src/agent/systemMessage.test.ts
package agent_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	coreagent "github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
)

func buildPromptForTest(t *testing.T, mode permissions.PermissionMode, rules []string, format *config.OutputFormat, headless bool) string {
	t.Helper()
	return coreagent.ConstructSystemMessage(mode, rules, format, headless, "")
}

func TestConstructSystemMessage(t *testing.T) {
	t.Run("returns base system message with rules when additionalRules is provided", func(t *testing.T) {
		rules := []string{"These are the rules for the assistant."}
		result := buildPromptForTest(t, permissions.PermissionModeDefault, rules, nil, false)
		for _, want := range []string{"You are an agent in TNT", `<context name="userRules">`, rules[0], "</context>"} {
			if !strings.Contains(result, want) {
				t.Errorf("result missing %q", want)
			}
		}
	})

	t.Run("returns base system message with agent content when no rules but agent file exists", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("AGENT-FILE-BODY"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Chdir(dir)
		result := buildPromptForTest(t, permissions.PermissionModeDefault, nil, nil, false)
		for _, want := range []string{"You are an agent in TNT", `<context name="userRules">`, "AGENTS.md"} {
			if !strings.Contains(result, want) {
				t.Errorf("result missing %q", want)
			}
		}
	})

	t.Run("includes base system message components", func(t *testing.T) {
		result := buildPromptForTest(t, permissions.PermissionModeDefault, nil, nil, false)
		for _, want := range []string{"You are an agent in TNT", "<env>", `<context name="gitStatus">`} {
			if !strings.Contains(result, want) {
				t.Errorf("result missing %q", want)
			}
		}
	})

	t.Run("keeps emoji and decorative headings out of answers", func(t *testing.T) {
		result := buildPromptForTest(t, permissions.PermissionModeDefault, nil, nil, false)
		for _, want := range []string{"Use plain Markdown without emoji or decorative headings", "or decorative headings"} {
			if !strings.Contains(result, want) {
				t.Errorf("result missing %q", want)
			}
		}
	})

	t.Run("handles whitespace-only rules message", func(t *testing.T) {
		result := buildPromptForTest(t, permissions.PermissionModeDefault, []string{"   "}, nil, false)
		for _, want := range []string{"You are an agent in TNT", `<context name="userRules">`} {
			if !strings.Contains(result, want) {
				t.Errorf("result missing %q", want)
			}
		}
	})

	t.Run("includes working directory information", func(t *testing.T) {
		result := buildPromptForTest(t, permissions.PermissionModeDefault, nil, nil, false)
		for _, want := range []string{"Working directory:", "<env>"} {
			if !strings.Contains(result, want) {
				t.Errorf("result missing %q", want)
			}
		}
	})

	t.Run("includes platform information", func(t *testing.T) {
		result := buildPromptForTest(t, permissions.PermissionModeDefault, nil, nil, false)
		if !strings.Contains(result, "Platform:") {
			t.Error("result missing platform")
		}
	})

	t.Run("includes current date", func(t *testing.T) {
		result := buildPromptForTest(t, permissions.PermissionModeDefault, nil, nil, false)
		today := time.Now().UTC().Format("2006-01-02")
		for _, want := range []string{"Today's date:", today} {
			if !strings.Contains(result, want) {
				t.Errorf("result missing %q", want)
			}
		}
	})

	t.Run("formats rules section correctly", func(t *testing.T) {
		rulesMessage := "Rule 1: Do this\nRule 2: Do that"
		result := buildPromptForTest(t, permissions.PermissionModeDefault, []string{rulesMessage}, nil, false)
		for _, want := range []string{`<context name="userRules">`, rulesMessage, "</context>"} {
			if !strings.Contains(result, want) {
				t.Errorf("result missing %q", want)
			}
		}
	})

	t.Run("handles multiline rules message", func(t *testing.T) {
		rulesMessage := "Rule 1: First rule\nRule 2: Second rule\nRule 3: Third rule"
		result := buildPromptForTest(t, permissions.PermissionModeDefault, []string{rulesMessage}, nil, false)
		for _, want := range []string{rulesMessage, `<context name="userRules">`, "</context>"} {
			if !strings.Contains(result, want) {
				t.Errorf("result missing %q", want)
			}
		}
	})

	t.Run("handles special characters in rules message", func(t *testing.T) {
		rulesMessage := "Rule with <special> characters & symbols!"
		result := buildPromptForTest(t, permissions.PermissionModeDefault, []string{rulesMessage}, nil, false)
		for _, want := range []string{rulesMessage, `<context name="userRules">`} {
			if !strings.Contains(result, want) {
				t.Errorf("result missing %q", want)
			}
		}
	})

	t.Run("handles very long rules message", func(t *testing.T) {
		rulesMessage := strings.Repeat("A", 1000)
		result := buildPromptForTest(t, permissions.PermissionModeDefault, []string{rulesMessage}, nil, false)
		for _, want := range []string{rulesMessage, `<context name="userRules">`} {
			if !strings.Contains(result, want) {
				t.Errorf("result missing %q", want)
			}
		}
	})

	t.Run("combines rules and agent content when both are present", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte("AGENT-FILE-BODY"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Chdir(dir)
		result := buildPromptForTest(t, permissions.PermissionModeDefault, []string{"These are the rules."}, nil, false)
		for _, want := range []string{`<context name="userRules">`, "These are the rules.", "AGENTS.md", "</context>"} {
			if !strings.Contains(result, want) {
				t.Errorf("result missing %q", want)
			}
		}
	})

	t.Run("adds headless mode instructions when headless is true", func(t *testing.T) {
		result := buildPromptForTest(t, permissions.PermissionModeDefault, nil, nil, true)
		for _, want := range []string{
			"You are an agent in TNT",
			"IMPORTANT: You are running in headless mode",
			"Provide only the final answer",
			"Omit progress commentary and private reasoning",
		} {
			if !strings.Contains(result, want) {
				t.Errorf("result missing %q", want)
			}
		}
	})

	t.Run("does not add headless mode instructions when headless is false", func(t *testing.T) {
		result := buildPromptForTest(t, permissions.PermissionModeDefault, nil, nil, false)
		for _, unwanted := range []string{"IMPORTANT: You are running in headless mode", "Provide only the final answer"} {
			if strings.Contains(result, unwanted) {
				t.Errorf("result should not contain %q", unwanted)
			}
		}
	})

	t.Run("adds JSON format instructions when format is json", func(t *testing.T) {
		format := config.OutputFormatJSON
		result := buildPromptForTest(t, permissions.PermissionModeDefault, nil, &format, false)
		for _, want := range []string{
			"IMPORTANT: You are operating in JSON output mode",
			"Your final response MUST be valid JSON",
			"JSON.parse()",
		} {
			if !strings.Contains(result, want) {
				t.Errorf("result missing %q", want)
			}
		}
	})

	t.Run("adds plan mode instructions when mode is plan", func(t *testing.T) {
		result := buildPromptForTest(t, permissions.PermissionModePlan, nil, nil, false)
		for _, want := range []string{
			"You are operating in _Plan Mode_",
			"which means that your goal is to help the user investigate their ideas",
			"produce a plan before taking action",
			"may write documentation files",
			"must not change code or any other file",
			"Produce planning artifacts only",
		} {
			if !strings.Contains(result, want) {
				t.Errorf("result missing %q", want)
			}
		}
	})

	t.Run("does not add plan mode instructions when mode is not plan", func(t *testing.T) {
		result := buildPromptForTest(t, permissions.PermissionModeDefault, nil, nil, false)
		for _, unwanted := range []string{
			"You are operating in _Plan Mode_",
			"which means that your goal is to help the user investigate their ideas",
		} {
			if strings.Contains(result, unwanted) {
				t.Errorf("result should not contain %q", unwanted)
			}
		}
	})

	t.Run("combines plan mode with headless mode instructions", func(t *testing.T) {
		result := buildPromptForTest(t, permissions.PermissionModePlan, nil, nil, true)
		for _, want := range []string{
			"IMPORTANT: You are running in headless mode",
			"You are operating in _Plan Mode_",
			"which means that your goal is to help the user investigate their ideas",
		} {
			if !strings.Contains(result, want) {
				t.Errorf("result missing %q", want)
			}
		}
	})

	t.Run("combines plan mode with JSON format instructions", func(t *testing.T) {
		format := config.OutputFormatJSON
		result := buildPromptForTest(t, permissions.PermissionModePlan, nil, &format, false)
		for _, want := range []string{
			"IMPORTANT: You are operating in JSON output mode",
			"You are operating in _Plan Mode_",
			"which means that your goal is to help the user investigate their ideas",
		} {
			if !strings.Contains(result, want) {
				t.Errorf("result missing %q", want)
			}
		}
	})
}
