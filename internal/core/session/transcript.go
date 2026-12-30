// 会话 transcript：有序消息 + 稳定 id、追加路径，以及助手消息与其工具结果的
// 暂存批（stage/commit），使失败的轮次不留下半截记录。
// 来源：core/session/transcript.ts
package session

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
)

// MessageID 是消息在会话中的稳定标识。
type MessageID = string

// TranscriptEntry 是一条带 id 的转录条目。
type TranscriptEntry struct {
	ID   MessageID
	Item core.ChatHistoryItem
}

// ReplaceReason 是整表替换的原因（load/rewind/compaction/sync）。
type ReplaceReason string

// SnapshotOptions 是快照选项。
type SnapshotOptions struct {
	// IncludeStaged 包含尚未与工具一起提交的暂存助手消息（默认包含）。
	IncludeStaged *bool
}

// Transcript 是有序转录与暂存批。
// 条目 id 存在 core.ChatHistoryItem.MessageID 上（TS 里是对象运行时属性），
// 复制出来的条目因此能带着 id 回到 replace。
type Transcript struct {
	mu               sync.Mutex
	entries          []TranscriptEntry
	staged           []TranscriptEntry
	usedIDs          map[MessageID]bool
	counter          int
	compactionMarkID *MessageID
}

// NewTranscript 创建空转录。
func NewTranscript() *Transcript {
	return &Transcript{usedIDs: map[MessageID]bool{}}
}

var messageIDNumberPattern = regexp.MustCompile("^msg-(\\d+)$")

func (t *Transcript) adoptCounter(id string) {
	if match := messageIDNumberPattern.FindStringSubmatch(id); match != nil {
		if number, err := strconv.Atoi(match[1]); err == nil && number > t.counter {
			t.counter = number
		}
	}
}

func (t *Transcript) idFor(item core.ChatHistoryItem) MessageID {
	carried := item.MessageID
	t.adoptCounter(carried)
	if carried != "" && !t.usedIDs[carried] {
		t.usedIDs[carried] = true
		return carried
	}
	id := fmt.Sprintf("msg-%d", t.counter+1)
	t.counter++
	for t.usedIDs[id] {
		id = fmt.Sprintf("msg-%d", t.counter+1)
		t.counter++
	}
	t.usedIDs[id] = true
	return id
}

// Append 追加一条消息并返回条目。
func (t *Transcript) Append(item core.ChatHistoryItem) TranscriptEntry {
	t.mu.Lock()
	defer t.mu.Unlock()
	id := t.idFor(item)
	item.MessageID = id
	entry := TranscriptEntry{ID: id, Item: item}
	t.entries = append(t.entries, entry)
	return entry
}

// AppendBatch 依次追加多条消息。
func (t *Transcript) AppendBatch(items []core.ChatHistoryItem) []TranscriptEntry {
	result := make([]TranscriptEntry, 0, len(items))
	for _, item := range items {
		result = append(result, t.Append(item))
	}
	return result
}

// Stage 暂存一批消息，直到 CommitStaged。
func (t *Transcript) Stage(items []core.ChatHistoryItem) []TranscriptEntry {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.staged = make([]TranscriptEntry, 0, len(items))
	for _, item := range items {
		id := t.idFor(item)
		item.MessageID = id
		t.staged = append(t.staged, TranscriptEntry{ID: id, Item: item})
	}
	result := make([]TranscriptEntry, len(t.staged))
	copy(result, t.staged)
	return result
}

// CommitStaged 把暂存批提交到正式转录。
func (t *Transcript) CommitStaged() []TranscriptEntry {
	t.mu.Lock()
	defer t.mu.Unlock()
	committed := make([]TranscriptEntry, len(t.staged))
	copy(committed, t.staged)
	t.entries = append(t.entries, committed...)
	t.staged = nil
	return committed
}

// DiscardStaged 丢弃暂存批。
func (t *Transcript) DiscardStaged() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.staged = nil
}

// Replace 用一份一致的对话视图替换整条转录（load/rewind/compaction/sync）。
func (t *Transcript) Replace(items []core.ChatHistoryItem, reason ReplaceReason) {
	t.mu.Lock()
	defer t.mu.Unlock()
	previous := t.entries
	taken := map[MessageID]bool{}
	t.entries = make([]TranscriptEntry, 0, len(items))
	for _, item := range items {
		id := MessageID("")
		if carried := item.MessageID; carried != "" && !taken[carried] {
			id = carried
			t.adoptCounter(carried)
		}
		if id == "" {
			key := canonicalItemKey(item)
			for _, entry := range previous {
				if !taken[entry.ID] && canonicalItemKey(entry.Item) == key {
					id = entry.ID
					break
				}
			}
		}
		if id == "" {
			id = t.idFor(item)
		} else {
			t.usedIDs[id] = true
		}
		taken[id] = true
		item.MessageID = id
		t.entries = append(t.entries, TranscriptEntry{ID: id, Item: item})
	}
	t.staged = nil
	if t.compactionMarkID != nil {
		found := false
		for _, entry := range t.entries {
			if entry.ID == *t.compactionMarkID {
				found = true
				break
			}
		}
		if !found {
			t.compactionMarkID = nil
		}
	}
}

// MarkCompaction 标记压缩视图保留的第一条消息。
func (t *Transcript) MarkCompaction(index int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if index >= 0 && index < len(t.entries) {
		id := t.entries[index].ID
		t.compactionMarkID = &id
	} else {
		t.compactionMarkID = nil
	}
}

// GetCompactionMarkID 返回压缩标记 id。
func (t *Transcript) GetCompactionMarkID() *MessageID {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.compactionMarkID == nil {
		return nil
	}
	id := *t.compactionMarkID
	return &id
}

// GetCompactionIndex 返回压缩标记在转录中的位置。
func (t *Transcript) GetCompactionIndex() *int {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.compactionMarkID == nil {
		return nil
	}
	for index, entry := range t.entries {
		if entry.ID == *t.compactionMarkID {
			value := index
			return &value
		}
	}
	return nil
}

// GetMessageID 先按条目携带的 id 查找，再回退到内容相等。
func (t *Transcript) GetMessageID(item core.ChatHistoryItem) *MessageID {
	t.mu.Lock()
	defer t.mu.Unlock()
	if carried := item.MessageID; carried != "" {
		for _, entry := range t.entries {
			if entry.ID == carried {
				id := entry.ID
				return &id
			}
		}
		for _, entry := range t.staged {
			if entry.ID == carried {
				id := entry.ID
				return &id
			}
		}
	}
	needle := canonicalItemKey(item)
	for _, entry := range t.entries {
		if canonicalItemKey(entry.Item) == needle {
			id := entry.ID
			return &id
		}
	}
	for _, entry := range t.staged {
		if canonicalItemKey(entry.Item) == needle {
			id := entry.ID
			return &id
		}
	}
	return nil
}

// canonicalItemKey 忽略 messageId/messageTimestamp，只比较消息内容。
func canonicalItemKey(item core.ChatHistoryItem) string {
	copied := item
	copied.MessageID = ""
	copied.MessageTimestamp = ""
	payload, _ := json.Marshal(copied)
	return string(payload)
}

// EntriesSnapshot 返回正式条目的副本。
func (t *Transcript) EntriesSnapshot() []TranscriptEntry {
	t.mu.Lock()
	defer t.mu.Unlock()
	result := make([]TranscriptEntry, len(t.entries))
	copy(result, t.entries)
	return result
}

// StagedSnapshot 返回暂存条目的副本。
func (t *Transcript) StagedSnapshot() []TranscriptEntry {
	t.mu.Lock()
	defer t.mu.Unlock()
	result := make([]TranscriptEntry, len(t.staged))
	copy(result, t.staged)
	return result
}

// Snapshot 返回消息视图。
func (t *Transcript) Snapshot(options SnapshotOptions) []core.ChatHistoryItem {
	t.mu.Lock()
	defer t.mu.Unlock()
	includeStaged := true
	if options.IncludeStaged != nil {
		includeStaged = *options.IncludeStaged
	}
	items := make([]core.ChatHistoryItem, 0, len(t.entries)+len(t.staged))
	for _, entry := range t.entries {
		items = append(items, entry.Item)
	}
	if includeStaged {
		for _, entry := range t.staged {
			items = append(items, entry.Item)
		}
	}
	return items
}

// Length 返回正式条目数。
func (t *Transcript) Length() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.entries)
}
