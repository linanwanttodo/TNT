// 子代理 brief 合成测试（对应 extensions/cli/src/subagent/brief.test.ts）。
//
// 来源：extensions/cli/src/subagent/brief.test.ts
package subagent

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/subagent"
)

const tersePrompt = "fix the parser bug in src/parser.ts"

func restrictTest(value subagent.SubagentRestriction) *subagent.SubagentRestriction {
	return &value
}

func TestComposeSubagentBrief(t *testing.T) {
	t.Run("expands a terse prompt and keeps the objective verbatim", func(t *testing.T) {
		brief := subagent.ComposeSubagentBrief(subagent.SubagentBriefInput{
			MemberName:  "implementer",
			Description: "writes code",
			Prompt:      tersePrompt,
		})
		if !brief.Composed {
			t.Fatal("composed = false")
		}
		for _, want := range []string{"Role: implementer - writes code", "Objective (verbatim from the caller):", tersePrompt} {
			if !strings.Contains(brief.Prompt, want) {
				t.Fatalf("prompt missing %q:\n%s", want, brief.Prompt)
			}
		}
	})

	t.Run("leaves a prompt with sections byte for byte unchanged", func(t *testing.T) {
		structured := strings.Join([]string{
			"Objective: fix the parser bug.",
			"",
			"Scope:",
			"- src/parser.ts",
			"",
			"Constraints:",
			"- Do not change the public API.",
			"",
			"Report: what changed and the test output.",
		}, "\n")
		brief := subagent.ComposeSubagentBrief(subagent.SubagentBriefInput{
			MemberName: "implementer",
			Prompt:     structured,
		})
		if brief.Composed || brief.Prompt != structured {
			t.Fatalf("composed=%v prompt=%q", brief.Composed, brief.Prompt)
		}
	})

	t.Run("leaves a long unstructured prompt unchanged", func(t *testing.T) {
		long := tersePrompt + ". " + strings.Repeat("Explain the call path before changing it. ", 20)
		if len(long) < 480 {
			t.Fatalf("len = %d", len(long))
		}
		brief := subagent.ComposeSubagentBrief(subagent.SubagentBriefInput{
			MemberName: "implementer",
			Prompt:     long,
		})
		if brief.Composed || brief.Prompt != long {
			t.Fatalf("composed=%v", brief.Composed)
		}
	})

	t.Run("reflects a read-only restriction", func(t *testing.T) {
		brief := subagent.ComposeSubagentBrief(subagent.SubagentBriefInput{
			MemberName:  "explore",
			Prompt:      "map the parser call path",
			Restriction: restrictTest(subagent.RestrictionReadonly),
		})
		if !strings.Contains(brief.Prompt, "Read-only:") || !strings.Contains(brief.Prompt, "cannot run commands") {
			t.Fatalf("prompt = %s", brief.Prompt)
		}
	})

	t.Run("reflects a no-writes restriction", func(t *testing.T) {
		brief := subagent.ComposeSubagentBrief(subagent.SubagentBriefInput{
			MemberName:  "verification",
			Prompt:      "run the parser tests",
			Restriction: restrictTest(subagent.RestrictionNoWrites),
		})
		if !strings.Contains(brief.Prompt, "No file writes:") || !strings.Contains(brief.Prompt, "running commands are allowed") {
			t.Fatalf("prompt = %s", brief.Prompt)
		}
	})

	t.Run("names every denied tool", func(t *testing.T) {
		brief := subagent.ComposeSubagentBrief(subagent.SubagentBriefInput{
			MemberName:  "verification",
			Prompt:      "run the parser tests",
			DeniedTools: []string{"AskQuestion", "Exit"},
		})
		if !strings.Contains(brief.Prompt, "Unavailable tools: AskQuestion, Exit.") {
			t.Fatalf("prompt = %s", brief.Prompt)
		}
	})

	t.Run("lists the files the caller declared", func(t *testing.T) {
		brief := subagent.ComposeSubagentBrief(subagent.SubagentBriefInput{
			MemberName: "implementer",
			Prompt:     tersePrompt,
			Files:      []string{"src/parser.ts", "src/parser.test.ts"},
		})
		if !strings.Contains(brief.Prompt, "Scope (files): src/parser.ts, src/parser.test.ts") {
			t.Fatalf("prompt = %s", brief.Prompt)
		}
	})

	t.Run("says so when no file scope was declared", func(t *testing.T) {
		brief := subagent.ComposeSubagentBrief(subagent.SubagentBriefInput{
			MemberName: "implementer",
			Prompt:     tersePrompt,
		})
		if !strings.Contains(brief.Prompt, "Scope (files): none declared.") {
			t.Fatalf("prompt = %s", brief.Prompt)
		}
	})

	t.Run("carries the expected report shape", func(t *testing.T) {
		brief := subagent.ComposeSubagentBrief(subagent.SubagentBriefInput{
			MemberName: "implementer",
			Prompt:     tersePrompt,
		})
		for _, want := range []string{
			"Report:",
			"progress, waiting, ready, blocked, failed, or dropped",
			"VERDICT: PASS | FAIL | PARTIAL",
			"commands you ran with their output",
		} {
			if !strings.Contains(brief.Prompt, want) {
				t.Fatalf("prompt missing %q:\n%s", want, brief.Prompt)
			}
		}
	})

	t.Run("uses an explicit goal as the objective and keeps the raw prompt", func(t *testing.T) {
		brief := subagent.ComposeSubagentBrief(subagent.SubagentBriefInput{
			MemberName: "implementer",
			Prompt:     "do the thing",
			Goal:       "Make the parser reject empty input.",
		})
		if !strings.Contains(brief.Prompt, "Objective (verbatim from the caller):\nMake the parser reject empty input.") {
			t.Fatalf("prompt = %s", brief.Prompt)
		}
		if !strings.Contains(brief.Prompt, "Caller's prompt (verbatim):\ndo the thing") {
			t.Fatalf("prompt = %s", brief.Prompt)
		}
	})

	t.Run("keeps an empty prompt unchanged when there is no goal", func(t *testing.T) {
		brief := subagent.ComposeSubagentBrief(subagent.SubagentBriefInput{
			MemberName: "implementer",
			Prompt:     "",
		})
		if brief.Composed || brief.Prompt != "" {
			t.Fatalf("composed=%v prompt=%q", brief.Composed, brief.Prompt)
		}
	})
}

func TestIsStructuredSubagentPrompt(t *testing.T) {
	t.Run("recognizes markdown headings and labeled sections", func(t *testing.T) {
		if !subagent.IsStructuredSubagentPrompt("## Task\nfix it") {
			t.Fatal("markdown heading not recognized")
		}
		if !subagent.IsStructuredSubagentPrompt("Goal:\nfix it") {
			t.Fatal("labeled section not recognized")
		}
	})

	t.Run("recognizes a prompt with several lines and enough words", func(t *testing.T) {
		body := strings.Join([]string{
			"Read the parser first and note where empty input is handled.",
			"Then add the guard and run the parser tests.",
			"Finally report the command output and anything still unresolved.",
			"Do not change the public API or the error message wording.",
		}, "\n")
		if !subagent.IsStructuredSubagentPrompt(body) {
			t.Fatal("body not recognized")
		}
	})

	t.Run("does not mistake a terse instruction for a brief", func(t *testing.T) {
		if subagent.IsStructuredSubagentPrompt(tersePrompt) {
			t.Fatal("terse prompt recognized as structured")
		}
		if subagent.IsStructuredSubagentPrompt("do it") {
			t.Fatal("short prompt recognized as structured")
		}
	})
}
