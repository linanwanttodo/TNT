// 共享看板：peer 复制体之间只同步结论，过程输出留在各自子会话。
// 两条上限让上下文成本可预测：单条消息按字节截断，快照只带每个复制体的最新结论。
// 来源：core/peer/board.ts
package peer

import (
	"sort"
	"strconv"
	"strings"
)

// PeerBoardEntryKind 是看板条目类型。
type PeerBoardEntryKind string

const (
	PeerBoardEntryConclusion PeerBoardEntryKind = "conclusion"
	PeerBoardEntryFailure    PeerBoardEntryKind = "failure"
)

// PeerBoardEntry 是一条看板条目。
type PeerBoardEntry struct {
	From      int                `json:"from"`
	Round     int                `json:"round"`
	Kind      PeerBoardEntryKind `json:"kind"`
	Content   string             `json:"content"`
	Bytes     int                `json:"bytes"`
	Truncated bool               `json:"truncated"`
}

// PeerBoardPostInput 是投递到看板的输入。
type PeerBoardPostInput struct {
	From    int
	Round   int
	Kind    PeerBoardEntryKind
	Content string
}

// PeerBoardPostResult 是投递结果。
type PeerBoardPostResult struct {
	Accepted  bool   `json:"accepted"`
	Truncated bool   `json:"truncated"`
	Reason    string `json:"reason,omitempty"` // empty | board-full
}

// PeerBoardStats 是看板统计。
type PeerBoardStats struct {
	Messages          int `json:"messages"`
	StoredBytes       int `json:"storedBytes"`
	TruncatedMessages int `json:"truncatedMessages"`
	DroppedMessages   int `json:"droppedMessages"`
	MessageCapBytes   int `json:"messageCapBytes"`
	SnapshotByteBound int `json:"snapshotByteBound"`
}

const truncationMarker = "\n[truncated at the board message cap]"

// UTF8Bytes 返回文本的 UTF-8 字节数。Go 字符串本身即 UTF-8 字节序列，O(1)。
func UTF8Bytes(text string) int { return len(text) }

// TruncateToBytes 按字节预算在码点边界截断文本，避免拆开代理对/多字节字符。
func TruncateToBytes(text string, maxBytes int) (string, bool) {
	if len(text) <= maxBytes {
		return text, false
	}
	budget := maxBytes - len(truncationMarker)
	if budget < 0 {
		budget = 0
	}
	used := 0
	cut := 0
	for _, r := range text {
		size := len(string(r))
		if used+size > budget {
			break
		}
		used += size
		cut += size
	}
	return text[:cut] + truncationMarker, true
}

// PeerBoard 是复制体同步用的共享看板。
type PeerBoard struct {
	replicas        int
	messageCapBytes int
	maxMessages     int
	entries         []PeerBoardEntry
	dropped         int
}

// NewPeerBoard 创建看板。
func NewPeerBoard(replicas, messageCapBytes, maxMessages int) *PeerBoard {
	return &PeerBoard{
		replicas:        replicas,
		messageCapBytes: messageCapBytes,
		maxMessages:     maxMessages,
	}
}

// Post 投递一条结论或失败通知；空内容或超过总条数上限时拒绝并计数。
func (b *PeerBoard) Post(entry PeerBoardPostInput) PeerBoardPostResult {
	content := strings.TrimSpace(entry.Content)
	if content == "" {
		b.dropped++
		return PeerBoardPostResult{Accepted: false, Truncated: false, Reason: "empty"}
	}
	if len(b.entries) >= b.maxMessages {
		b.dropped++
		return PeerBoardPostResult{Accepted: false, Truncated: false, Reason: "board-full"}
	}
	cappedText, truncated := TruncateToBytes(content, b.messageCapBytes)
	b.entries = append(b.entries, PeerBoardEntry{
		From:      entry.From,
		Round:     entry.Round,
		Kind:      entry.Kind,
		Content:   cappedText,
		Bytes:     UTF8Bytes(cappedText),
		Truncated: truncated,
	})
	return PeerBoardPostResult{Accepted: true, Truncated: truncated}
}

// All 返回全部条目（最旧在前）的副本。
func (b *PeerBoard) All() []PeerBoardEntry {
	return append([]PeerBoardEntry(nil), b.entries...)
}

// LatestByReplica 返回每个复制体最新一条条目。
func (b *PeerBoard) LatestByReplica() map[int]PeerBoardEntry {
	latest := make(map[int]PeerBoardEntry)
	for _, entry := range b.entries {
		latest[entry.From] = entry
	}
	return latest
}

func (b *PeerBoard) sortedLatestKeys() []int {
	latest := b.LatestByReplica()
	keys := make([]int, 0, len(latest))
	for from := range latest {
		keys = append(keys, from)
	}
	sort.Ints(keys)
	return keys
}

func snapshotLabel(from int, entry PeerBoardEntry) string {
	if entry.Kind == PeerBoardEntryFailure {
		return "peer-" + strconv.Itoa(from+1) + " failed in round " + strconv.Itoa(entry.Round)
	}
	return "peer-" + strconv.Itoa(from+1) + " conclusion (round " + strconv.Itoa(entry.Round) + ")"
}

// SnapshotFor 返回一个复制体下一轮读到的内容：其他复制体最新的结论/失败通知，绝不含自己。
func (b *PeerBoard) SnapshotFor(replica int) string {
	latest := b.LatestByReplica()
	keys := b.sortedLatestKeys()
	lines := make([]string, 0, len(keys))
	for _, from := range keys {
		if from == replica {
			continue
		}
		entry := latest[from]
		lines = append(lines, "["+snapshotLabel(from, entry)+"]\n"+entry.Content)
	}
	return strings.Join(lines, "\n\n")
}

// SnapshotForLead 返回 lead 读到的内容：每个复制体的最新消息。
func (b *PeerBoard) SnapshotForLead() string {
	latest := b.LatestByReplica()
	keys := b.sortedLatestKeys()
	lines := make([]string, 0, len(keys))
	for _, from := range keys {
		entry := latest[from]
		lines = append(lines, "["+snapshotLabel(from, entry)+"]\n"+entry.Content)
	}
	return strings.Join(lines, "\n\n")
}

// Stats 返回看板统计。
func (b *PeerBoard) Stats() PeerBoardStats {
	storedBytes := 0
	truncated := 0
	for _, entry := range b.entries {
		storedBytes += entry.Bytes
		if entry.Truncated {
			truncated++
		}
	}
	boundFactor := b.replicas - 1
	if boundFactor < 0 {
		boundFactor = 0
	}
	return PeerBoardStats{
		Messages:          len(b.entries),
		StoredBytes:       storedBytes,
		TruncatedMessages: truncated,
		DroppedMessages:   b.dropped,
		MessageCapBytes:   b.messageCapBytes,
		SnapshotByteBound: boundFactor * b.messageCapBytes,
	}
}
