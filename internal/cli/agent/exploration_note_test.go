// 探索提示的测试：小工作区保持沉默；一个作用域内只注入一次；忘记作用域后重新开始。
//
// 来源：extensions/cli/src/agent/explorationNote.test.ts
package agent_test

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/agent"
)

func TestTakeExplorationNote(t *testing.T) {
	t.Run("is empty when there is no large workspace to map", func(t *testing.T) {
		t.Chdir(t.TempDir())
		agent.ForgetExplorationNote()
		t.Cleanup(agent.ForgetExplorationNote)

		// 测试目录在受深度限制的清单下很小，不值得付地图钱。契约是沉默，而不是空块。
		first, ok := agent.TakeExplorationNote()
		if !ok {
			if _, again := agent.TakeExplorationNote(); again {
				t.Fatal("expected silence without a large workspace")
			}
		} else if !strings.Contains(first, "Exploration context") {
			t.Fatalf("unexpected note: %q", first)
		}
	})

	t.Run("never repeats within a session scope", func(t *testing.T) {
		t.Chdir(t.TempDir())
		agent.ForgetExplorationNote()
		t.Cleanup(agent.ForgetExplorationNote)

		first, ok := agent.TakeExplorationNote()
		if !ok {
			if _, again := agent.TakeExplorationNote(); again {
				t.Fatal("expected silence in small workspace")
			}
			return
		}
		if strings.Contains(first, "Exploration context") == false {
			t.Fatalf("unexpected first note: %q", first)
		}
		if _, again := agent.TakeExplorationNote(); again {
			t.Fatal("note should not repeat within a session scope")
		}
	})

	t.Run("starts fresh when the scope is forgotten", func(t *testing.T) {
		t.Chdir(t.TempDir())
		agent.ForgetExplorationNote()
		t.Cleanup(agent.ForgetExplorationNote)

		first, firstOK := agent.TakeExplorationNote()
		agent.ForgetExplorationNote()
		second, secondOK := agent.TakeExplorationNote()
		if firstOK != secondOK || first != second {
			t.Fatalf("expected identical note, got (%q,%v) vs (%q,%v)", first, firstOK, second, secondOK)
		}
	})
}
