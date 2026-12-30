// 工具描述的静态工作规则：每个工具说明它何时用、何时不用，以及不能从 schema 推断的约束。
// 来源：extensions/cli/src/tools/toolGuidance.test.ts
package tools_test

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/subagent"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func describeTool(t *testing.T, name string) string {
	t.Helper()
	return findBuiltInTool(t, name).Description
}

func TestToolGuidance(t *testing.T) {
	bash := describeTool(t, "Bash")

	t.Run("sends a file read to Read instead of the shell, including the range", func(t *testing.T) {
		for _, want := range []string{
			"Read a file with Read, not cat, head, tail or sed",
			"start_line/end_line",
			"Edit, MultiEdit or Write, not sed, awk or 'echo >'",
			"not in echo or printf",
		} {
			if !strings.Contains(bash, want) {
				t.Fatalf("Bash description missing %q", want)
			}
		}
	})

	t.Run("splits file lookup from content search, and says where List stops", func(t *testing.T) {
		list := describeTool(t, "List")
		search := describeTool(t, "Search")
		glob := describeTool(t, "Glob")
		for _, want := range []string{"one directory", "does not recurse", "rg --files"} {
			if !strings.Contains(list, want) {
				t.Fatalf("List description missing %q", want)
			}
		}
		if !strings.Contains(search, "content of files, not their names") {
			t.Fatal("Search description must separate content search from file names")
		}
		for _, want := range []string{"by name pattern at any depth", "honours .gitignore", "newest"} {
			if !strings.Contains(glob, want) {
				t.Fatalf("Glob description missing %q", want)
			}
		}
	})

	t.Run("says what a fetch brings back and what it cannot", func(t *testing.T) {
		fetch := describeTool(t, "Fetch")
		for _, want := range []string{"markdown", "one part at a time", "offset", "Scripts do not run", "not evidence that the page has nothing"} {
			if !strings.Contains(fetch, want) {
				t.Fatalf("Fetch description missing %q", want)
			}
		}
	})

	t.Run("states the shell hygiene the reference insists on", func(t *testing.T) {
		for _, want := range []string{"quote any path that can contain spaces", "'&&', so a failure stops the chain", "Never separate commands with a newline"} {
			if !strings.Contains(bash, want) {
				t.Fatalf("Bash description missing %q", want)
			}
		}
	})

	t.Run("states the git safety rules", func(t *testing.T) {
		for _, want := range []string{"create a new commit rather than '--amend'", "amending would rewrite the previous one", "git status -uall", "only when the user asks for it"} {
			if !strings.Contains(bash, want) {
				t.Fatalf("Bash description missing %q", want)
			}
		}
	})

	t.Run("says what comes back from a shell, and what cannot come back", func(t *testing.T) {
		for _, want := range []string{"The output returns to you, not reliably to the user", "repeated in your answer", "There is no terminal to answer a prompt"} {
			if !strings.Contains(bash, want) {
				t.Fatalf("Bash description missing %q", want)
			}
		}
	})

	t.Run("keeps a verification read from being spent on an edit that already landed", func(t *testing.T) {
		if got := describeTool(t, "Read"); !strings.Contains(got, "Do not read a file back just to confirm an edit landed") {
			t.Fatal("Read description missing verification rule")
		}
	})

	t.Run("keeps the todo list honest about progress", func(t *testing.T) {
		todo := describeTool(t, "Todo")
		for _, want := range []string{"exactly one item in_progress", "not mark an item completed while its test still fails", "three or more steps"} {
			if !strings.Contains(todo, want) {
				t.Fatalf("Todo description missing %q", want)
			}
		}
	})

	t.Run("tells the delegating agent to write a real brief", func(t *testing.T) {
		description := subagent.GenerateSubagentToolDescription()
		for _, want := range []string{"BRIEF FOR A COLLEAGUE WHO JUST WALKED IN", "Never delegate understanding", "do not repeat its search", "file paths and line numbers"} {
			if !strings.Contains(description, want) {
				t.Fatalf("subagent description missing %q", want)
			}
		}
	})

	t.Run("sends a change that crosses files to one patch approved once", func(t *testing.T) {
		patch := describeTool(t, "ApplyPatch")
		for _, want := range []string{"several files in one step", "approved once", "nothing is written unless every file", "*** Begin Patch", "inside the workspace"} {
			if !strings.Contains(patch, want) {
				t.Fatalf("ApplyPatch description missing %q", want)
			}
		}
		if !strings.Contains(describeTool(t, "Write"), "prefer ApplyPatch") {
			t.Fatal("Write description must hand multi-file changes to ApplyPatch")
		}
	})

	t.Run("keeps skill activation optional and the selected procedure ordered", func(t *testing.T) {
		skills := tools.SKILLS_TOOL_META.Description
		for _, want := range []string{
			"Calling no skill is valid",
			"After selecting a skill, read its instructions",
			"before applying the procedure",
			"do not create unrelated work or override",
			"Never invent a skill name",
			"while its content remains in context",
			"open them with Read",
		} {
			if !strings.Contains(skills, want) {
				t.Fatalf("Skills description missing %q", want)
			}
		}
	})

	// TS 的最后一组用例经 services/ServiceContainer 注册模型后用 getAllAvailableTools 验证；
	// Go 需要宿主 model service，这里跳过并在报告注明。
	t.Skip("offered-tools assertion needs the host model service wiring; product descriptions are covered above")
}
