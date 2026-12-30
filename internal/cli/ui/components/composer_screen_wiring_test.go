// Composer 屏幕接线测试：会话树的选择必须穿过 Composer 到达树处理器。
//
// 来源：extensions/cli/src/ui/components/Composer.screenWiring.test.tsx
package components

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/session"
)

func TestComposerScreenWiring(t *testing.T) {
	t191SetLocaleEn(t)

	t.Run("hands the session tree's choice to the tree handler", func(t *testing.T) {
		var entryID, mode string
		composer := NewComposer(ComposerProps{
			Following:       true,
			CurrentScreen:   "tree",
			IsScreenActive:  func(screen string) bool { return screen == "tree" },
			HandleTreeEntry: func(id, move string) { entryID, mode = id, move },
			LoadTree: func() *session.SessionTreeView {
				return &session.SessionTreeView{
					Nodes: []session.SessionTreeNode{{
						ID:      "m1",
						Role:    "user",
						Preview: "the only turn",
					}},
				}
			},
		})
		if !strings.Contains(composer.Render(), "Session tree") {
			t.Fatalf("frame missing tree screen: %q", composer.Render())
		}
		composer.HandleKey("\r", Key{Return: true})
		if entryID != "m1" || mode != "switch" {
			t.Fatalf("tree choice = (%q, %q), want (m1, switch)", entryID, mode)
		}
	})
}
