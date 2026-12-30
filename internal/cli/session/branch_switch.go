// 把对话移动到会话树的另一个条目。`switch` 续接到已存在的分支并总结离开的分支；
// `derive` 从更早的条目派生新分支，旧未来留在磁盘上，无需总结。
//
// 来源：extensions/cli/src/session/branchSwitch.ts
package session

import (
	"errors"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// MoveToTreeEntryOptions 是移动选项。
type MoveToTreeEntryOptions struct {
	// TargetID 是要继续自的条目。
	TargetID string
	// Mode 是 switch 或 derive（空默认 switch）。
	Mode string
	// CarryBranch 总结被离开的分支并返回承载它的条目。模型调用留给调用方。
	CarryBranch func(items []core.ChatHistoryItem) (core.ChatHistoryItem, error)
}

// MoveToTreeEntryResult 是移动结果。
type MoveToTreeEntryResult struct {
	History         []core.ChatHistoryItem
	LeafID          *string
	Summarized      int
	SummaryError    string
	HasSummaryError bool
}

// MoveToTreeEntry 把当前会话移动到会话树的 target 条目。
func MoveToTreeEntry(options MoveToTreeEntryOptions) (MoveToTreeEntryResult, error) {
	current := coresession.GetCurrentSession()
	sessionID := current.SessionID
	tree := coresession.SessionStoreSingleton.ReadTree(sessionID)
	if tree == nil {
		return MoveToTreeEntryResult{}, errors.New(i18n.T("tree.noSession", nil))
	}
	found := false
	for _, node := range tree.Nodes {
		if node.ID == options.TargetID {
			found = true
			break
		}
	}
	if !found {
		return MoveToTreeEntryResult{}, errors.New(i18n.T("tree.unknownEntry", map[string]any{"id": options.TargetID}))
	}

	fromLeafID := tree.LeafID
	targetID := options.TargetID
	leaving := coresession.AbandonedIDS(coresession.ParentsOf(*tree), fromLeafID, &targetID)
	generation := coresession.GetSessionHistoryGeneration()

	var summaryItem *core.ChatHistoryItem
	var summaryError string
	hasSummaryError := false
	mode := options.Mode
	if mode == "" {
		mode = "switch"
	}
	if mode == "switch" && len(leaving) > 0 {
		item, errText, hasErr := carryLeftBranch(sessionID, fromLeafID, leaving, options.CarryBranch)
		summaryItem = item
		if hasErr {
			summaryError = errText
			hasSummaryError = true
		}
	}

	// 总结期间落地的回合会在下面的 checkout 中被覆盖，因为 checkout 安装的是此前算好的历史。
	if coresession.GetSessionHistoryGeneration() != generation {
		return MoveToTreeEntryResult{}, errors.New(i18n.T("tree.changedDuringSummary", nil))
	}

	checkoutOptions := coresession.SessionCheckoutOptions{LeafID: &targetID, SummaryItem: summaryItem}
	if summaryItem != nil {
		checkoutOptions.SummaryOf = &coresession.SessionCheckoutBranch{FromLeafID: fromLeafID, Entries: len(leaving)}
	}
	checkedOut, err := coresession.SessionStoreSingleton.Checkout(current, checkoutOptions)
	if err != nil {
		return MoveToTreeEntryResult{}, errors.New(checkoutRefusal(err))
	}
	coresession.UpdateSessionHistory(checkedOut.History)

	result := MoveToTreeEntryResult{
		History: checkedOut.History,
		LeafID:  checkedOut.LeafID,
	}
	if summaryItem != nil {
		result.Summarized = len(leaving)
	}
	if hasSummaryError {
		result.SummaryError = summaryError
		result.HasSummaryError = true
	}
	return result, nil
}

func carryLeftBranch(sessionID string, fromLeafID *string, leaving []string, carryBranch func([]core.ChatHistoryItem) (core.ChatHistoryItem, error)) (*core.ChatHistoryItem, string, bool) {
	if carryBranch == nil {
		return nil, i18n.T("tree.noSummarizer", nil), true
	}
	chain, ok := coresession.SessionStoreSingleton.PathTo(sessionID, fromLeafID)
	if !ok {
		return nil, i18n.T("tree.noSession", nil), true
	}
	// shortcut: Go 的 ChatHistoryItem 不携带 messageId，离开的分支对应叶子链最后 len(leaving) 条
	// （AbandonedIDS 返回的正是该链在公共祖先之后的条目）；落盘后若条目带 id 可按 id 过滤。
	if len(leaving) == 0 || len(chain) == 0 {
		return nil, "", false
	}
	start := len(chain) - len(leaving)
	if start < 0 {
		start = 0
	}
	items := chain[start:]
	if len(items) == 0 {
		return nil, "", false
	}
	item, err := carryBranch(items)
	if err != nil {
		util.SessionLog.Warn("Could not summarize the branch being left", map[string]any{
			"sessionId": sessionID,
			"entries":   len(items),
			"error":     err.Error(),
		})
		return nil, err.Error(), true
	}
	return &item, "", false
}

// checkoutRefusal 把存储的拒绝原因翻成读者语言；其它错误原样返回。
func checkoutRefusal(err error) string {
	var storeErr *coresession.SessionStoreError
	if errors.As(err, &storeErr) {
		switch storeErr.Code {
		case coresession.StoreErrConflict:
			return i18n.T("tree.changedOnDisk", nil)
		case coresession.StoreErrNotFound:
			return i18n.T("tree.missingEntry", nil)
		case coresession.StoreErrLeased:
			return i18n.T("tree.leased", nil)
		}
	}
	return err.Error()
}
