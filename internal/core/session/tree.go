// 会话树：transcript 每条记录都有 parentId，分叉以 rewind + 新尾巴保存；
// 本模块是无 I/O 的读取器与树计算，store 把记录回放进 tracker，投影与选择器从它读取。
// 来源：core/session/tree.ts
package session

import (
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// SessionTreeNode 是选择器与分支切换看到的一个节点。
type SessionTreeNode struct {
	ID            string  `json:"id"`
	ParentID      *string `json:"parentId"`
	Role          string  `json:"role"`
	Preview       string  `json:"preview"`
	Timestamp     string  `json:"timestamp"`
	Compaction    bool    `json:"compaction"`
	BranchSummary bool    `json:"branchSummary"`
	Hidden        bool    `json:"hidden"`
	Prunable      bool    `json:"prunable,omitempty"`
}

// SessionTreeView 是树视图。
type SessionTreeView struct {
	Nodes  []SessionTreeNode `json:"nodes"`
	LeafID *string           `json:"leafId"`
}

// TreeBranch 是 checkout 时写入的分支摘要描述。
type TreeBranch struct {
	MessageID  string  `json:"messageId"`
	Entries    int     `json:"entries"`
	FromLeafID *string `json:"fromLeafId"`
}

// TreeRecordLike 是回放需要的记录字段。
type TreeRecordLike struct {
	Type      string
	Timestamp string
	MessageID string
	ParentID  *string
	Item      *core.ChatHistoryItem
	History   []core.ChatHistoryItem
	LeafID    *string
	Branch    *TreeBranch
}

type treeEntry struct {
	id            string
	parentID      *string
	item          *core.ChatHistoryItem
	role          string
	preview       string
	timestamp     string
	compaction    bool
	branchSummary bool
	hidden        bool
	prunable      bool
}

const previewLimit = 120

var whitespacePattern = regexp.MustCompile("\\s+")

func textOfContent(content any) string {
	switch typed := content.(type) {
	case string:
		return typed
	case []any:
		parts := make([]string, 0, len(typed))
		for _, raw := range typed {
			switch part := raw.(type) {
			case string:
				parts = append(parts, part)
			case map[string]any:
				if text, ok := part["text"].(string); ok {
					parts = append(parts, text)
				}
			case core.MessagePart:
				parts = append(parts, part.Text)
			}
		}
		return strings.Join(parts, " ")
	case []core.MessagePart:
		parts := make([]string, 0, len(typed))
		for _, part := range typed {
			parts = append(parts, part.Text)
		}
		return strings.Join(parts, " ")
	}
	return ""
}

// PreviewOf 返回选择器为一条记录显示的一行预览。
func PreviewOf(item core.ChatHistoryItem) string {
	text := strings.TrimSpace(whitespacePattern.ReplaceAllString(textOfContent(item.Message.Content), " "))
	if runes := []rune(text); len(runes) > previewLimit {
		return string(runes[:previewLimit])
	}
	return text
}

// IsCompactionEntry 判断条目是否是压缩摘要。
func IsCompactionEntry(item core.ChatHistoryItem) bool {
	return item.ConversationSummary != "" ||
		(item.CompactionCheckpoint != nil && item.CompactionCheckpoint.Kind == "compact-checkpoint")
}

// SessionTreeTracker 把记录回放进树索引。
type SessionTreeTracker struct {
	keepItems   bool
	entries     map[string]*treeEntry
	order       []string
	currentLeaf *string
}

// NewSessionTreeTracker 创建 tracker；keepItems 决定是否保留条目正文。
func NewSessionTreeTracker(keepItems bool) *SessionTreeTracker {
	return &SessionTreeTracker{keepItems: keepItems, entries: map[string]*treeEntry{}}
}

// LeafID 返回当前叶子 id。
func (t *SessionTreeTracker) LeafID() *string {
	if t.currentLeaf == nil {
		return nil
	}
	value := *t.currentLeaf
	return &value
}

// Size 返回条目数。
func (t *SessionTreeTracker) Size() int { return len(t.order) }

// Has 报告 id 是否存在。
func (t *SessionTreeTracker) Has(id string) bool {
	_, ok := t.entries[id]
	return ok
}

// MessageIDOf 返回条目携带的 messageId（空串表示没有）。
func MessageIDOf(item core.ChatHistoryItem) string {
	if item.MessageID != "" {
		return item.MessageID
	}
	return ""
}

// Seed 把作为可见历史到达、从未成为节点的条目串成链。
func (t *SessionTreeTracker) Seed(history []core.ChatHistoryItem, timestamp string) {
	parent := t.currentLeaf
	for _, item := range history {
		id := MessageIDOf(item)
		if id == "" {
			continue
		}
		if _, ok := t.entries[id]; ok {
			t.update(id, item, &timestamp)
		} else {
			t.add(id, parent, item, timestamp)
		}
		value := id
		parent = &value
	}
	t.currentLeaf = parent
}

// Message 记录一条 message 记录；parentID 为 nil 时挂到当前叶子。
func (t *SessionTreeTracker) Message(id string, parentID *string, item core.ChatHistoryItem, timestamp string) {
	if _, ok := t.entries[id]; ok {
		t.update(id, item, &timestamp)
	} else {
		parent := parentID
		if parent == nil {
			parent = t.currentLeaf
		}
		t.add(id, parent, item, timestamp)
	}
	value := id
	t.currentLeaf = &value
}

// Patch 更新已存在条目的正文。
func (t *SessionTreeTracker) Patch(id string, item core.ChatHistoryItem) {
	if _, ok := t.entries[id]; !ok {
		return
	}
	t.update(id, item, nil)
}

// Replace 用替换链的可见历史替换当前链（压缩、快照、导入）。
func (t *SessionTreeTracker) Replace(history []core.ChatHistoryItem, timestamp string, ids []string) {
	parent := t.currentLeaf
	for index := 1; index < len(history) && index < len(ids); index++ {
		if ids[index] == "" {
			continue
		}
		if entry, ok := t.entries[ids[index]]; ok {
			parent = entry.parentID
			break
		}
	}
	previous := parent
	for index, item := range history {
		if index >= len(ids) || ids[index] == "" {
			continue
		}
		id := ids[index]
		if existing, ok := t.entries[id]; ok {
			t.update(id, item, &timestamp)
			existing.parentID = previous
		} else {
			t.add(id, previous, item, timestamp)
		}
		value := id
		previous = &value
	}
	t.currentLeaf = previous
}

// Rewind 回退到已有条目（或空）。
func (t *SessionTreeTracker) Rewind(id *string) {
	if id != nil && t.entries[*id] != nil {
		value := *id
		t.currentLeaf = &value
		return
	}
	t.currentLeaf = nil
}

// Checkout 记录一次位置移动（条目不变）。
func (t *SessionTreeTracker) Checkout(leafID *string) {
	t.Rewind(leafID)
}

// MarkBranchSummary 标记分支摘要节点。
func (t *SessionTreeTracker) MarkBranchSummary(id string) {
	if entry, ok := t.entries[id]; ok {
		entry.branchSummary = true
	}
}

// explorationSplit 把 checkpoint 之后的条目分成两段：紧跟 checkpoint 的同批工具结果
// 留在保留分支上，其余才是可剪枝的探索条目。
func (t *SessionTreeTracker) explorationSplit(checkpointID *string) (keptSiblings []string, branch []string) {
	if checkpointID == nil {
		return nil, nil
	}
	abandoned := AbandonedIDS(ParentsOf(t.View()), t.LeafID(), checkpointID)
	keep := 0
	for keep < len(abandoned) {
		entry := t.entries[abandoned[keep]]
		if entry == nil || entry.role != "tool" {
			break
		}
		keep++
	}
	return abandoned[:keep], abandoned[keep:]
}

// ExplorationBranch 返回 checkpointID 之后可剪枝的探索条目（最旧在前）。
func (t *SessionTreeTracker) ExplorationBranch(checkpointID *string) []string {
	_, branch := t.explorationSplit(checkpointID)
	return branch
}

// MarkExplorationPrunable 把 checkpoint 之后的探索分支标记为可剪枝，返回被标记的条目。
func (t *SessionTreeTracker) MarkExplorationPrunable(checkpointID *string) []string {
	branch := t.ExplorationBranch(checkpointID)
	for _, id := range branch {
		if entry, ok := t.entries[id]; ok {
			entry.prunable = true
		}
	}
	return branch
}

// PruneExploration 剪掉 checkpoint 之后的探索分支：探索条目标记为可剪枝并隐藏，
// 分支摘要节点重挂到保留分支末尾成为新叶子；同批兄弟工具结果留在保留分支上。
// 返回被剪掉的条目 id（最旧在前）。
func (t *SessionTreeTracker) PruneExploration(checkpointID *string, summaryID string) []string {
	keptSiblings, branch := t.explorationSplit(checkpointID)
	pruned := make([]string, 0, len(branch))
	for _, id := range branch {
		if id == summaryID {
			continue
		}
		if entry, ok := t.entries[id]; ok {
			entry.prunable = true
			entry.hidden = true
		}
		pruned = append(pruned, id)
	}
	branch = pruned
	parent := checkpointID
	if len(keptSiblings) > 0 {
		last := keptSiblings[len(keptSiblings)-1]
		parent = &last
	}
	if summaryID != "" {
		if entry, ok := t.entries[summaryID]; ok {
			entry.parentID = parent
			entry.branchSummary = true
			value := summaryID
			t.currentLeaf = &value
		}
		return branch
	}
	if parent != nil {
		value := *parent
		t.currentLeaf = &value
	}
	return branch
}

func (t *SessionTreeTracker) add(id string, parentID *string, item core.ChatHistoryItem, timestamp string) {
	var parent *string
	if parentID != nil {
		value := *parentID
		parent = &value
	}
	entry := &treeEntry{
		id:         id,
		parentID:   parent,
		role:       item.Message.Role,
		preview:    PreviewOf(item),
		timestamp:  timestamp,
		compaction: IsCompactionEntry(item),
		hidden:     item.Hidden,
	}
	if t.keepItems {
		copied := item
		entry.item = &copied
	}
	t.entries[id] = entry
	t.order = append(t.order, id)
}

func (t *SessionTreeTracker) update(id string, item core.ChatHistoryItem, timestamp *string) {
	entry, ok := t.entries[id]
	if !ok {
		return
	}
	if t.keepItems {
		copied := item
		entry.item = &copied
	}
	entry.role = item.Message.Role
	entry.preview = PreviewOf(item)
	entry.compaction = IsCompactionEntry(item)
	entry.hidden = item.Hidden
	if timestamp != nil {
		entry.timestamp = *timestamp
	}
}

// Item 返回条目正文（仅 keepItems）。
func (t *SessionTreeTracker) Item(id string) *core.ChatHistoryItem {
	entry, ok := t.entries[id]
	if !ok {
		return nil
	}
	return entry.item
}

// ParentOf 返回条目父 id。
func (t *SessionTreeTracker) ParentOf(id string) (*string, bool) {
	entry, ok := t.entries[id]
	if !ok {
		return nil, false
	}
	return entry.parentID, true
}

// PathIDS 返回从根到 leafID（默认当前叶子）的 id 链。
func (t *SessionTreeTracker) PathIDS(leafID *string) ([]string, bool) {
	target := leafID
	if target == nil {
		target = t.currentLeaf
	}
	if target == nil {
		return []string{}, true
	}
	ids := []string{}
	seen := map[string]bool{}
	current := target
	for current != nil {
		if seen[*current] {
			return nil, false
		}
		seen[*current] = true
		entry, ok := t.entries[*current]
		if !ok {
			return nil, false
		}
		ids = append(ids, *current)
		current = entry.parentID
	}
	for left, right := 0, len(ids)-1; left < right; left, right = left+1, right-1 {
		ids[left], ids[right] = ids[right], ids[left]
	}
	return ids, true
}

// HistoryAt 返回当前位置应用最后一次压缩后的历史。
func (t *SessionTreeTracker) HistoryAt(leafID *string) ([]core.ChatHistoryItem, bool) {
	if !t.keepItems {
		return nil, false
	}
	ids, ok := t.PathIDS(leafID)
	if !ok {
		return nil, false
	}
	items := make([]core.ChatHistoryItem, 0, len(ids))
	for _, id := range ids {
		item := t.Item(id)
		if item == nil {
			return nil, false
		}
		items = append(items, *item)
	}
	return CollapseAtCompaction(items), true
}

// View 返回树视图。
func (t *SessionTreeTracker) View() SessionTreeView {
	nodes := make([]SessionTreeNode, 0, len(t.order))
	for _, id := range t.order {
		entry, ok := t.entries[id]
		if !ok {
			continue
		}
		nodes = append(nodes, SessionTreeNode{
			ID:            entry.id,
			ParentID:      entry.parentID,
			Role:          entry.role,
			Preview:       entry.preview,
			Timestamp:     entry.timestamp,
			Compaction:    entry.compaction,
			BranchSummary: entry.branchSummary,
			Hidden:        entry.hidden,
			Prunable:      entry.prunable,
		})
	}
	return SessionTreeView{Nodes: nodes, LeafID: t.LeafID()}
}

// CollapseAtCompaction 丢弃被压缩摘要取代的内容，保留摘要本身。
func CollapseAtCompaction(path []core.ChatHistoryItem) []core.ChatHistoryItem {
	for index := len(path) - 1; index >= 0; index-- {
		if IsCompactionEntry(path[index]) {
			return path[index:]
		}
	}
	return append([]core.ChatHistoryItem{}, path...)
}

// ParentsOf 把视图转成 id -> parentId 映射。
func ParentsOf(view SessionTreeView) map[string]*string {
	parents := make(map[string]*string, len(view.Nodes))
	for _, node := range view.Nodes {
		parents[node.ID] = node.ParentID
	}
	return parents
}

// AbandonedIDS 返回从 fromLeafID 移向 targetID 时被留下的条目（最旧在前，不含公共祖先）。
func AbandonedIDS(parents map[string]*string, fromLeafID, targetID *string) []string {
	if fromLeafID == nil || (targetID != nil && *fromLeafID == *targetID) {
		return []string{}
	}
	from := chainIDS(parents, *fromLeafID)
	if len(from) == 0 {
		return []string{}
	}
	targetSet := map[string]bool{}
	if targetID != nil {
		for _, id := range chainIDS(parents, *targetID) {
			targetSet[id] = true
		}
	}
	cut := len(from) - 1
	for cut >= 0 && !targetSet[from[cut]] {
		cut--
	}
	return from[cut+1:]
}

func chainIDS(parents map[string]*string, leafID string) []string {
	ids := []string{}
	seen := map[string]bool{}
	var current *string
	initial := leafID
	current = &initial
	for current != nil {
		if seen[*current] {
			return []string{}
		}
		seen[*current] = true
		ids = append(ids, *current)
		current = parents[*current]
	}
	for left, right := 0, len(ids)-1; left < right; left, right = left+1, right-1 {
		ids[left], ids[right] = ids[right], ids[left]
	}
	return ids
}

// SessionTreeRow 是选择器绘制的一行。
type SessionTreeRow struct {
	ID          string          `json:"id"`
	Depth       int             `json:"depth"`
	Prefix      string          `json:"prefix"`
	Node        SessionTreeNode `json:"node"`
	Current     bool            `json:"current"`
	HasChildren bool            `json:"hasChildren"`
}

// TreeRows 返回选择器绘制的行：按日志顺序的树，去掉界面不渲染的隐藏条目；
// 隐藏条目的子节点挂到最近的可见祖先。
func TreeRows(view SessionTreeView) []SessionTreeRow {
	byID := map[string]SessionTreeNode{}
	for _, node := range view.Nodes {
		byID[node.ID] = node
	}
	parents := map[string]*string{}
	children := map[string][]string{}
	rootKey := ""
	for _, node := range view.Nodes {
		if node.Hidden {
			continue
		}
		parent := nearestVisibleAncestor(byID, node.ParentID)
		parents[node.ID] = parent
		key := rootKey
		if parent != nil {
			key = *parent
		}
		children[key] = append(children[key], node.ID)
	}
	rows := []SessionTreeRow{}
	var walk func(id string, depth int, trunk []bool)
	walk = func(id string, depth int, trunk []bool) {
		node, ok := byID[id]
		if !ok {
			return
		}
		parentKey := rootKey
		if parent := parents[id]; parent != nil {
			parentKey = *parent
		}
		siblings := children[parentKey]
		last := len(siblings) > 0 && siblings[len(siblings)-1] == id
		var prefixBuilder strings.Builder
		for _, closed := range trunk {
			if closed {
				prefixBuilder.WriteString("   ")
			} else {
				prefixBuilder.WriteString("│  ")
			}
		}
		if last {
			prefixBuilder.WriteString("└─ ")
		} else {
			prefixBuilder.WriteString("├─ ")
		}
		rows = append(rows, SessionTreeRow{
			ID:          id,
			Depth:       depth,
			Prefix:      prefixBuilder.String(),
			Node:        node,
			Current:     view.LeafID != nil && *view.LeafID == id,
			HasChildren: len(children[id]) > 0,
		})
		nextTrunk := append(append([]bool{}, trunk...), last)
		for _, child := range children[id] {
			walk(child, depth+1, nextTrunk)
		}
	}
	for _, root := range children[rootKey] {
		walk(root, 0, nil)
	}
	return rows
}

func nearestVisibleAncestor(byID map[string]SessionTreeNode, parentID *string) *string {
	seen := map[string]bool{}
	current := parentID
	for current != nil {
		if seen[*current] {
			return nil
		}
		seen[*current] = true
		node, ok := byID[*current]
		if !ok {
			return nil
		}
		if !node.Hidden {
			value := node.ID
			return &value
		}
		current = node.ParentID
	}
	return nil
}
