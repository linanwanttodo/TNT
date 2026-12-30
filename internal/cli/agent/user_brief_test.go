// 用户消息摘要测试：只抽取真实句子，不发明约束或验收项，并解析插入位置。
//
// 来源：extensions/cli/src/agent/userBrief.test.ts
package agent_test

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	coreagent "github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func briefOf(t *testing.T, text string, context ...coreagent.UserBriefContext) *coreagent.UserBrief {
	t.Helper()
	ctx := coreagent.UserBriefContext{}
	if len(context) > 0 {
		ctx = context[0]
	}
	brief := coreagent.BuildUserBrief(text, ctx)
	if brief == nil {
		t.Fatalf("expected a brief for %q", text)
	}
	return brief
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func TestBuildUserBrief(t *testing.T) {
	t.Run("reads a bug report into goal, constraints, acceptance and references", func(t *testing.T) {
		brief := briefOf(t, strings.Join([]string{
			"TypeError: Cannot read properties of null in src/parser.ts",
			"The loader crashes when config.json is missing.",
			"It must fall back to defaults and must not throw.",
			"Run `npm test` and ensure the parser tests pass.",
		}, "\n"))

		if brief.Objective != "The loader crashes when config.json is missing." {
			t.Errorf("objective = %q", brief.Objective)
		}
		if len(brief.Constraints) == 0 || !strings.Contains(strings.Join(brief.Constraints, " "), "It must fall back to defaults and must not throw.") {
			t.Errorf("constraints missing clause: %v", brief.Constraints)
		}
		if len(brief.Acceptance) == 0 || !strings.Contains(strings.Join(brief.Acceptance, " "), "Run `npm test` and ensure the parser tests pass.") {
			t.Errorf("acceptance missing clause: %v", brief.Acceptance)
		}
		if !containsString(brief.References.Paths, "src/parser.ts") {
			t.Errorf("paths missing src/parser.ts: %v", brief.References.Paths)
		}
		if !containsString(brief.References.Paths, "config.json") {
			t.Errorf("paths missing config.json: %v", brief.References.Paths)
		}
		if !containsString(brief.References.Commands, "npm test") {
			t.Errorf("commands missing npm test: %v", brief.References.Commands)
		}
		if !strings.Contains(strings.Join(brief.References.Errors, " "), "TypeError") {
			t.Errorf("errors missing TypeError: %v", brief.References.Errors)
		}
		if brief.Language != "en" {
			t.Errorf("language = %q", brief.Language)
		}

		for _, want := range []string{"Objective: ", "Constraints:", "Acceptance:", "References:", "Language: en"} {
			if !strings.Contains(brief.Text, want) {
				t.Errorf("text missing %q:\n%s", want, brief.Text)
			}
		}
	})

	t.Run("reads a feature request without inventing constraints", func(t *testing.T) {
		brief := briefOf(t, strings.Join([]string{
			"Add a /brief toggle that persists in settings.",
			"It must work without an extra model call and must not change the system prompt.",
			"Existing tests should pass and `npm run lint` should stay green.",
		}, "\n"))

		if brief.Objective != "Add a /brief toggle that persists in settings." {
			t.Errorf("objective = %q", brief.Objective)
		}
		if len(brief.Constraints) == 0 || !strings.Contains(strings.Join(brief.Constraints, " "), "It must work without an extra model call and must not change the system prompt.") {
			t.Errorf("constraints = %v", brief.Constraints)
		}
		if len(brief.Acceptance) == 0 || !strings.Contains(strings.Join(brief.Acceptance, " "), "Existing tests should pass and `npm run lint` should stay green.") {
			t.Errorf("acceptance = %v", brief.Acceptance)
		}
		if !containsString(brief.References.Commands, "npm run lint") {
			t.Errorf("commands = %v", brief.References.Commands)
		}
		if len(brief.References.Paths) != 0 {
			t.Errorf("paths = %v, want empty", brief.References.Paths)
		}
	})

	t.Run("returns nil for a short continuation", func(t *testing.T) {
		for _, text := range []string{"continue", "please continue", "好的", ""} {
			if brief := coreagent.BuildUserBrief(text, coreagent.UserBriefContext{}); brief != nil {
				t.Errorf("expected nil for %q, got %+v", text, brief)
			}
		}
	})

	t.Run("returns nil for slash commands and when disabled", func(t *testing.T) {
		if brief := coreagent.BuildUserBrief("/brief on", coreagent.UserBriefContext{}); brief != nil {
			t.Errorf("expected nil for slash command, got %+v", brief)
		}
		disabled := false
		if brief := coreagent.BuildUserBrief("Fix the loader crash in src/parser.ts and make the tests pass.", coreagent.UserBriefContext{Enabled: &disabled}); brief != nil {
			t.Errorf("expected nil when disabled, got %+v", brief)
		}
	})

	t.Run("detects Chinese and keeps the original sentences", func(t *testing.T) {
		brief := briefOf(t, "修复登录页在密码为空时报错的问题。必须保留现有的接口，不要修改 src/login.ts 之外的代码。运行 npm test 验证。")

		if brief.Objective != "修复登录页在密码为空时报错的问题。" {
			t.Errorf("objective = %q", brief.Objective)
		}
		constraints := strings.Join(brief.Constraints, " ")
		if !strings.Contains(constraints, "必须保留现有的接口") {
			t.Errorf("constraints missing 必须保留现有的接口: %v", brief.Constraints)
		}
		if !strings.Contains(constraints, "不要修改") {
			t.Errorf("constraints missing 不要修改: %v", brief.Constraints)
		}
		if !strings.Contains(strings.Join(brief.Acceptance, " "), "运行 npm test 验证") {
			t.Errorf("acceptance missing 运行 npm test 验证: %v", brief.Acceptance)
		}
		if !containsString(brief.References.Paths, "src/login.ts") {
			t.Errorf("paths = %v", brief.References.Paths)
		}
		if !containsString(brief.References.Commands, "npm test") {
			t.Errorf("commands = %v", brief.References.Commands)
		}
		if brief.Language != "zh" {
			t.Errorf("language = %q", brief.Language)
		}
	})

	t.Run("extracts explicit paths and commands", func(t *testing.T) {
		brief := briefOf(t, "Update packages/cli/src/agent/userBrief.ts and run `npm run lint` in packages/cli.")
		if !containsString(brief.References.Paths, "packages/cli/src/agent/userBrief.ts") {
			t.Errorf("paths = %v", brief.References.Paths)
		}
		if !containsString(brief.References.Paths, "packages/cli") {
			t.Errorf("paths = %v", brief.References.Paths)
		}
		if !containsString(brief.References.Commands, "npm run lint") {
			t.Errorf("commands = %v", brief.References.Commands)
		}
	})

	t.Run("does not hallucinate constraints or acceptance from prose", func(t *testing.T) {
		brief := briefOf(t, "Add a dark mode toggle to the settings screen. Put it next to the theme picker.")
		if brief.Objective != "Add a dark mode toggle to the settings screen." {
			t.Errorf("objective = %q", brief.Objective)
		}
		if len(brief.Constraints) != 0 {
			t.Errorf("constraints = %v, want empty", brief.Constraints)
		}
		if len(brief.Acceptance) != 0 {
			t.Errorf("acceptance = %v, want empty", brief.Acceptance)
		}
	})

	t.Run("renders a wrapped user-role context message", func(t *testing.T) {
		brief := briefOf(t, "Fix the loader crash in src/parser.ts and make the tests pass.")
		message := coreagent.RenderUserBriefMessage(*brief)
		if !strings.HasPrefix(message, coreagent.USER_BRIEF_OPEN) {
			t.Errorf("message should start with open tag: %q", message)
		}
		if !strings.HasSuffix(message, "</user-brief>") {
			t.Errorf("message should end with close tag: %q", message)
		}
		if !coreagent.IsUserBriefContent(message) {
			t.Errorf("message should be recognized as brief content")
		}
	})
}

func TestUserBriefPlacement(t *testing.T) {
	const userText = "Fix the loader crash in src/parser.ts. It must fall back to defaults and `npm test` must pass."

	baseHistory := func(t *testing.T) []core.ChatHistoryItem {
		t.Helper()
		history, err := util.ConvertToUnifiedHistory([]util.ChatCompletionMessageParam{
			{Role: "user", Content: "Earlier request about the docs."},
			{Role: "assistant", Content: "Done."},
			{Role: "user", Content: userText},
		})
		if err != nil {
			t.Fatalf("convert history: %v", err)
		}
		return history
	}

	t.Run("inserts the brief immediately before the current user message", func(t *testing.T) {
		base := baseHistory(t)
		enabled := true
		result, item, _ := coreagent.WithUserBrief(base, coreagent.UserBriefContext{Enabled: &enabled})
		if item == nil {
			t.Fatal("expected an inserted item")
		}
		if len(result) != len(base)+1 {
			t.Fatalf("history length = %d, want %d", len(result), len(base)+1)
		}
		if result[0].Message.Content != base[0].Message.Content || result[1].Message.Content != base[1].Message.Content {
			t.Fatal("history prefix should keep order")
		}
		if content, ok := result[2].Message.Content.(string); !ok || !coreagent.IsUserBriefContent(content) {
			t.Fatalf("index 2 should be the brief, got %v", result[2].Message.Content)
		}
		if result[3].Message.Content != base[2].Message.Content {
			t.Fatal("user message should move one slot after the brief")
		}
	})

	t.Run("returns the history untouched when the toggle is off", func(t *testing.T) {
		base := baseHistory(t)
		disabled := false
		result, item, _ := coreagent.WithUserBrief(base, coreagent.UserBriefContext{Enabled: &disabled})
		if item != nil {
			t.Fatalf("expected no item, got %+v", item)
		}
		if len(result) != len(base) {
			t.Fatalf("history length = %d, want %d", len(result), len(base))
		}
		if coreagent.PlanUserBrief(base, coreagent.UserBriefContext{Enabled: &disabled}) != nil {
			t.Fatal("expected nil plan when disabled")
		}
	})

	t.Run("does not brief a resumed history that ends on an assistant turn", func(t *testing.T) {
		history, err := util.ConvertToUnifiedHistory([]util.ChatCompletionMessageParam{
			{Role: "user", Content: userText},
			{Role: "assistant", Content: "Finished."},
		})
		if err != nil {
			t.Fatal(err)
		}
		if coreagent.PlanUserBrief(history, coreagent.UserBriefContext{}) != nil {
			t.Fatal("expected nil plan for assistant-ending history")
		}
	})

	t.Run("does not repeat a brief already in front of the same message", func(t *testing.T) {
		base := baseHistory(t)
		once, _, _ := coreagent.WithUserBrief(base, coreagent.UserBriefContext{})
		if coreagent.PlanUserBrief(once, coreagent.UserBriefContext{}) != nil {
			t.Fatal("expected nil plan when a brief is already in front")
		}
	})

	t.Run("finds the real user text after a brief was inserted", func(t *testing.T) {
		base := baseHistory(t)
		once, _, _ := coreagent.WithUserBrief(base, coreagent.UserBriefContext{})
		text, ok := coreagent.FindLastUserText(once)
		if !ok || text != userText {
			t.Fatalf("FindLastUserText = (%q,%v), want %q", text, ok, userText)
		}
	})
}
