// 文件用途：修改重放（rebase）测试：批准后的编辑在文件被外部改动时按原配方在当前内容上重放。
// 来源：extensions/cli/src/tools/editRebase.test.ts
package tools_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func TestEditRebaseApproved(t *testing.T) {
	t.Run("replays a single replacement on current contents", func(t *testing.T) {
		result, err := tools.RebaseSingleEdit(tools.RebasePlan{
			CurrentContent: "header\nold\nfooter",
			BaseContent:    "old\nfooter",
			PlannedContent: "new\nfooter",
			Recipe:         &tools.SingleEditRecipe{OldString: "old", NewString: "new", ReplaceAll: false},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result != "header\nnew\nfooter" {
			t.Fatalf("got %q, want %q", result, "header\nnew\nfooter")
		}
	})

	t.Run("replays a multi-edit recipe on current contents", func(t *testing.T) {
		result, err := tools.RebaseMultiEdit(tools.RebasePlan{
			CurrentContent: "header\none\ntwo",
			BaseContent:    "one\ntwo",
			PlannedContent: "1\n2",
			Edits: []tools.EditOperation{
				{OldString: "one", NewString: "1"},
				{OldString: "two", NewString: "2"},
			},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result != "header\n1\n2" {
			t.Fatalf("got %q, want %q", result, "header\n1\n2")
		}
	})

	t.Run("returns current context when the anchor no longer exists", func(t *testing.T) {
		_, err := tools.RebaseSingleEdit(tools.RebasePlan{
			CurrentContent: "header\nchanged\nfooter",
			BaseContent:    "old\nfooter",
			PlannedContent: "new\nfooter",
			Recipe:         &tools.SingleEditRecipe{OldString: "old", NewString: "new", ReplaceAll: false},
		})
		var tntErr *util.TntError
		if !errors.As(err, &tntErr) {
			t.Fatalf("expected a TntError, got %v", err)
		}
		if tntErr.Reason != util.TntErrorReasonFindAndReplaceOldStringNotFound {
			t.Fatalf("reason = %q, want %q", tntErr.Reason, util.TntErrorReasonFindAndReplaceOldStringNotFound)
		}
		for _, want := range []string{"header", "changed", "Searched for the line"} {
			if !strings.Contains(tntErr.Error(), want) {
				t.Fatalf("message %q does not contain %q", tntErr.Error(), want)
			}
		}
	})

	t.Run("refuses a stale edit with no replay recipe", func(t *testing.T) {
		_, err := tools.RebaseSingleEdit(tools.RebasePlan{
			CurrentContent: "changed",
			BaseContent:    "old",
			PlannedContent: "new",
		})
		var tntErr *util.TntError
		if !errors.As(err, &tntErr) {
			t.Fatalf("expected a TntError, got %v", err)
		}
		if tntErr.Reason != util.TntErrorReasonEditToolFileNotRead {
			t.Fatalf("reason = %q, want %q", tntErr.Reason, util.TntErrorReasonEditToolFileNotRead)
		}
	})
}
