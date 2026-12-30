// git status 块测试：干净/小列表原样报告，条目与字符上限截断并说明丢弃数，
// 且明确告诉模型这是不会更新的快照。
//
// 来源：extensions/cli/src/agent/systemMessage.gitStatus.test.ts
package agent_test

import (
	"fmt"
	"strings"
	"testing"

	coreagent "github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/prompt"
)

func gitEntry(index, width int) string {
	return " M src/module-" + fmt.Sprint(index) + ".ts" + strings.Repeat("x", width)
}

func TestFormatGitStatusBlock(t *testing.T) {
	t.Run("reports a clean tree and a small one unchanged", func(t *testing.T) {
		if got := prompt.FormatGitStatus(""); got != "Working tree clean" {
			t.Errorf("empty status = %q", got)
		}
		if got := prompt.FormatGitStatus("   \n\n"); got != "Working tree clean" {
			t.Errorf("whitespace status = %q", got)
		}
		two := gitEntry(1, 0) + "\n" + gitEntry(2, 0)
		if got := prompt.FormatGitStatus(two); got != two {
			t.Errorf("small status changed:\n%s", got)
		}
	})

	t.Run("stops at the entry limit and names what it dropped", func(t *testing.T) {
		entries := make([]string, 250)
		for i := range entries {
			entries[i] = gitEntry(i, 0)
		}
		text := prompt.FormatGitStatus(strings.Join(entries, "\n"))
		kept := 0
		for _, line := range strings.Split(text, "\n") {
			if strings.HasPrefix(line, " M") {
				kept++
			}
		}
		if kept != 200 {
			t.Errorf("kept entries = %d, want 200", kept)
		}
		for _, want := range []string{"50 of 250 entries are not shown", "Run git status for the whole picture"} {
			if !strings.Contains(text, want) {
				t.Errorf("text missing %q", want)
			}
		}
	})

	t.Run("stops at the character limit too", func(t *testing.T) {
		text := prompt.FormatGitStatus(strings.Join([]string{
			gitEntry(1, 3900),
			gitEntry(2, 3900),
			gitEntry(3, 3900),
		}, "\n"))
		if !strings.Contains(text, "src/module-1.ts") {
			t.Error("text missing first entry")
		}
		if strings.Contains(text, "src/module-3.ts") {
			t.Error("text should not include third entry")
		}
		if !strings.Contains(text, "entries are not shown") {
			t.Error("text missing truncation note")
		}
	})

	t.Run("tells the model the block is a snapshot that will not update", func(t *testing.T) {
		message := coreagent.ConstructSystemMessage(permissions.PermissionModeDefault, nil, nil, false, "")
		for _, want := range []string{
			`<context name="gitStatus">`,
			"a snapshot in time, and will not update during the conversation",
		} {
			if !strings.Contains(message, want) {
				t.Errorf("message missing %q", want)
			}
		}
	})
}
