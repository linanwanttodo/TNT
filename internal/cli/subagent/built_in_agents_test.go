// 内置子代理测试（对应 extensions/cli/src/subagent/builtInAgents.test.ts）。
//
// 来源：extensions/cli/src/subagent/builtInAgents.test.ts
package subagent

import (
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/subagent"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func matchesPattern(t *testing.T, pattern, text, label string) {
	t.Helper()
	if !regexp.MustCompile(pattern).MatchString(text) {
		t.Fatalf("%s: %q does not match %q", label, text, pattern)
	}
}

func TestBuiltInAgents(t *testing.T) {
	t.Run("offers the nine roles by the names the listing tool shows", func(t *testing.T) {
		names := []string{}
		for _, agent := range subagent.BUILT_IN_AGENTS {
			names = append(names, agent.Name)
		}
		want := []string{"verification", "explore", "debug", "security-review", "shell", "ci-investigator", "browser", "best-of-n", "research"}
		if !reflect.DeepEqual(names, want) {
			t.Fatalf("names = %v", names)
		}
		lookups := map[string]*subagent.BuiltInAgentDefinition{
			"verification":    &subagent.VERIFICATION_AGENT,
			"explore":         &subagent.EXPLORE_AGENT,
			"debug":           &subagent.DEBUG_AGENT,
			"security-review": &subagent.SECURITY_REVIEW_AGENT,
			"shell":           &subagent.SHELL_AGENT,
			"ci-investigator": &subagent.CI_INVESTIGATOR_AGENT,
			"browser":         &subagent.BROWSER_AGENT,
			"best-of-n":       &subagent.BEST_OF_N_AGENT,
			"research":        &subagent.RESEARCH_AGENT,
		}
		for name, expected := range lookups {
			got := subagent.BuiltInAgentByName(name)
			if got == nil || got.Name != expected.Name || got.SystemMessage != expected.SystemMessage || got.Restriction != expected.Restriction {
				t.Fatalf("lookup %q = %+v, want %+v", name, got, expected)
			}
			if !reflect.DeepEqual(got.DeniedTools, expected.DeniedTools) {
				t.Fatalf("lookup %q deniedTools = %v", name, got.DeniedTools)
			}
		}
		if subagent.BuiltInAgentByName("configured-agent") != nil {
			t.Fatal("configured-agent resolved")
		}
	})

	t.Run("keeps every role name unique and every description usable", func(t *testing.T) {
		seen := map[string]bool{}
		for _, agent := range subagent.BUILT_IN_AGENTS {
			if seen[agent.Name] {
				t.Fatalf("duplicate name %q", agent.Name)
			}
			seen[agent.Name] = true
			if len(agent.Description) <= 40 {
				t.Fatalf("%s: description too short", agent.Name)
			}
			if len(agent.SystemMessage) <= 200 {
				t.Fatalf("%s: systemMessage too short", agent.Name)
			}
		}
	})

	t.Run("denies only tools that exist, so a deny entry always bites", func(t *testing.T) {
		toolNames := map[string]bool{}
		for _, tool := range tools.AllBuiltInTools() {
			toolNames[tool.Name] = true
		}
		for _, agent := range subagent.BUILT_IN_AGENTS {
			for _, name := range agent.DeniedTools {
				if !toolNames[name] {
					t.Fatalf("%s denies unknown tool %q", agent.Name, name)
				}
			}
		}
	})

	t.Run("keeps AskQuestion and Exit away from the verifier", func(t *testing.T) {
		if !reflect.DeepEqual(subagent.VERIFICATION_AGENT.DeniedTools, []string{"AskQuestion", "Exit"}) {
			t.Fatalf("deniedTools = %v", subagent.VERIFICATION_AGENT.DeniedTools)
		}
	})

	t.Run("restricts the verifier to no file writes, not to no shell", func(t *testing.T) {
		if subagent.VERIFICATION_AGENT.Restriction != subagent.RestrictionNoWrites {
			t.Fatalf("restriction = %q", subagent.VERIFICATION_AGENT.Restriction)
		}
	})

	t.Run("asks for the evidence and the verdict line the parser reads", func(t *testing.T) {
		message := subagent.VERIFICATION_AGENT.SystemMessage
		matchesPattern(t, `(?m)^VERDICT: PASS$`, message, "verdict line")
		if !strings.Contains(message, "Command run:") {
			t.Fatal("missing Command run:")
		}
		matchesPattern(t, `cannot (change|create|modify|write) (files|anything)`, message, "no-write notice")
	})

	t.Run("confines PARTIAL to what the environment made impossible (T3.5)", func(t *testing.T) {
		message := subagent.VERIFICATION_AGENT.SystemMessage
		if !strings.Contains(message, "It is not for uncertainty") {
			t.Fatal("missing partial limit note")
		}
		if !strings.Contains(message, "If a check can be run, decide PASS or FAIL") {
			t.Fatal("missing PASS/FAIL direction")
		}
	})

	t.Run("is described well enough to be chosen on", func(t *testing.T) {
		if !strings.Contains(subagent.VERIFICATION_AGENT.Description, "verdict") {
			t.Fatal("description missing verdict")
		}
	})

	t.Run("keeps exploration read-only, including the shell", func(t *testing.T) {
		if subagent.EXPLORE_AGENT.Restriction != subagent.RestrictionReadonly {
			t.Fatalf("restriction = %q", subagent.EXPLORE_AGENT.Restriction)
		}
		matchesPattern(t, `cannot create or modify files`, subagent.EXPLORE_AGENT.SystemMessage, "explore notice")
		if !strings.Contains(subagent.EXPLORE_AGENT.Description, "file:line") {
			t.Fatal("description missing file:line")
		}
	})

	t.Run("lets debugging run a failing command but not edit the fix", func(t *testing.T) {
		if subagent.DEBUG_AGENT.Restriction != subagent.RestrictionNoWrites {
			t.Fatalf("restriction = %q", subagent.DEBUG_AGENT.Restriction)
		}
		matchesPattern(t, `cannot create or modify files`, subagent.DEBUG_AGENT.SystemMessage, "debug notice")
		if !strings.Contains(subagent.DEBUG_AGENT.SystemMessage, "Root cause") || !strings.Contains(subagent.DEBUG_AGENT.SystemMessage, "Verification") {
			t.Fatal("debug message missing sections")
		}
	})

	t.Run("keeps the security review evidence-led and read-only for files", func(t *testing.T) {
		if subagent.SECURITY_REVIEW_AGENT.Restriction != subagent.RestrictionNoWrites {
			t.Fatalf("restriction = %q", subagent.SECURITY_REVIEW_AGENT.Restriction)
		}
		if !strings.Contains(subagent.SECURITY_REVIEW_AGENT.SystemMessage, "Severity") {
			t.Fatal("missing Severity")
		}
		matchesPattern(t, `Do not report a style preference`, subagent.SECURITY_REVIEW_AGENT.SystemMessage, "style preference note")
	})

	t.Run("runs commands without handing over the files", func(t *testing.T) {
		if subagent.SHELL_AGENT.Restriction != subagent.RestrictionNoWrites {
			t.Fatalf("restriction = %q", subagent.SHELL_AGENT.Restriction)
		}
		matchesPattern(t, `cannot create or modify files`, subagent.SHELL_AGENT.SystemMessage, "shell notice")
		if !strings.Contains(subagent.SHELL_AGENT.SystemMessage, "exit code") {
			t.Fatal("missing exit code")
		}
		if !strings.Contains(subagent.SHELL_AGENT.Description, "exit code") {
			t.Fatal("description missing exit code")
		}
	})

	t.Run("reads a failing run and says when it cannot", func(t *testing.T) {
		if subagent.CI_INVESTIGATOR_AGENT.Restriction != subagent.RestrictionNoWrites {
			t.Fatalf("restriction = %q", subagent.CI_INVESTIGATOR_AGENT.Restriction)
		}
		if !strings.Contains(subagent.CI_INVESTIGATOR_AGENT.SystemMessage, "first line that failed") {
			t.Fatal("missing first line that failed")
		}
		if !strings.Contains(subagent.CI_INVESTIGATOR_AGENT.SystemMessage, "unreachable") {
			t.Fatal("missing unreachable")
		}
		if !strings.Contains(subagent.CI_INVESTIGATOR_AGENT.Description, "Degrades honestly") {
			t.Fatal("description missing Degrades honestly")
		}
	})

	t.Run("describes a page it can only see, and says so", func(t *testing.T) {
		if subagent.BROWSER_AGENT.Restriction != subagent.RestrictionNoWrites {
			t.Fatalf("restriction = %q", subagent.BROWSER_AGENT.Restriction)
		}
		if !strings.Contains(subagent.BROWSER_AGENT.SystemMessage, "cannot read the DOM") {
			t.Fatal("missing cannot read the DOM")
		}
		if !strings.Contains(subagent.BROWSER_AGENT.SystemMessage, "Everything you get is a picture") {
			t.Fatal("missing picture note")
		}
		if !strings.Contains(subagent.BROWSER_AGENT.Description, "Visual only") {
			t.Fatal("description missing Visual only")
		}
	})

	t.Run("proposes candidates and applies none of them", func(t *testing.T) {
		if subagent.BEST_OF_N_AGENT.Restriction != subagent.RestrictionReadonly {
			t.Fatalf("restriction = %q", subagent.BEST_OF_N_AGENT.Restriction)
		}
		if !strings.Contains(subagent.BEST_OF_N_AGENT.SystemMessage, "diff sketch") || !strings.Contains(subagent.BEST_OF_N_AGENT.SystemMessage, "Ranking") {
			t.Fatal("best-of-n message missing sections")
		}
		if !strings.Contains(subagent.BEST_OF_N_AGENT.Description, "Applies nothing") {
			t.Fatal("description missing Applies nothing")
		}
	})

	t.Run("answers research questions with cited sources and marked inference", func(t *testing.T) {
		if subagent.RESEARCH_AGENT.Restriction != subagent.RestrictionNoWrites {
			t.Fatalf("restriction = %q", subagent.RESEARCH_AGENT.Restriction)
		}
		matchesPattern(t, `cannot create or modify files`, subagent.RESEARCH_AGENT.SystemMessage, "research notice")
		if !strings.Contains(subagent.RESEARCH_AGENT.SystemMessage, "Source") || !strings.Contains(subagent.RESEARCH_AGENT.SystemMessage, "Confidence") {
			t.Fatal("research message missing Source/Confidence")
		}
		if !strings.Contains(subagent.RESEARCH_AGENT.Description, "sources") {
			t.Fatal("description missing sources")
		}
	})

	t.Run("keeps AskQuestion and Exit away from every role", func(t *testing.T) {
		for _, agent := range subagent.BUILT_IN_AGENTS {
			if !reflect.DeepEqual(agent.DeniedTools, []string{"AskQuestion", "Exit"}) {
				t.Fatalf("%s deniedTools = %v", agent.Name, agent.DeniedTools)
			}
		}
	})
}

func TestDocumentedRoles(t *testing.T) {
	// TS 用例校验 docs/cli/subagents.mdx 与中文页；Go 仓库不携带 docs 目录
	// （文档页留在 TS 参考快照里），因此该检查没有标的。
	t.Skip("docs pages are not part of the Go repository; TS docs live in the reference snapshot")
}
