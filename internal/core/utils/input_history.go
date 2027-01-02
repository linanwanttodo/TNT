// 输入历史：内存中最新在前，磁盘上是追加式 JSONL 日志，并兼容旧的 JSON 数组文件。
//
// 来源：core/utils/inputHistory.ts
package utils

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	maxHistorySize       = 100
	compactLineThreshold = maxHistorySize * 2
)

// resolveHistoryFile 返回本进程记录提交行的文件。
// 测试可按用例设置 TNT_INPUT_HISTORY_DIR；未设置时用用户全局目录。
func resolveHistoryFile() string {
	if dir := os.Getenv("TNT_INPUT_HISTORY_DIR"); dir != "" {
		return filepath.Join(dir, "input_history.json")
	}
	return filepath.Join(util.Env.ContinueHome(), "input_history.json")
}

// InputHistoryEntry 是一条已提交的输入。
type InputHistoryEntry struct {
	Text      string `json:"text"`
	Timestamp int64  `json:"timestamp"`
}

func parseInputHistoryEntry(value any) (InputHistoryEntry, bool) {
	m, ok := value.(map[string]any)
	if !ok || m == nil {
		return InputHistoryEntry{}, false
	}
	text, ok := m["text"].(string)
	if !ok {
		return InputHistoryEntry{}, false
	}
	var timestamp int64
	switch ts := m["timestamp"].(type) {
	case float64:
		timestamp = int64(ts)
	case int64:
		timestamp = ts
	case int:
		timestamp = int64(ts)
	default:
		return InputHistoryEntry{}, false
	}
	return InputHistoryEntry{Text: text, Timestamp: timestamp}, true
}

// InputHistory 持有提交行历史与导航状态。
// 磁盘为追加式 JSONL（input_history.jsonl）；旧的 JSON 数组文件仍会被读取并合并，
// 下一次压缩时把旧条目折叠进日志并删除旧文件。
type InputHistory struct {
	mu                   sync.Mutex
	history              []InputHistoryEntry
	currentIndex         int
	originalInput        string
	historyFile          string
	legacyFile           string
	logLineCount         int
	knownLogSize         int64
	knownLegacySignature string
	logEndsWithNewline   bool
}

// NewInputHistory 创建历史实例；不传路径时使用 resolveHistoryFile()。
func NewInputHistory(historyFile ...string) *InputHistory {
	file := resolveHistoryFile()
	if len(historyFile) > 0 && historyFile[0] != "" {
		file = historyFile[0]
	}
	h := &InputHistory{currentIndex: -1, logEndsWithNewline: true}
	if strings.HasSuffix(file, ".jsonl") {
		h.historyFile = file
		h.legacyFile = strings.TrimSuffix(file, ".jsonl") + ".json"
	} else {
		h.legacyFile = file
		if strings.HasSuffix(file, ".json") {
			h.historyFile = strings.TrimSuffix(file, ".json") + ".jsonl"
		} else {
			h.historyFile = file + ".jsonl"
		}
	}
	h.loadHistory()
	return h
}

func (h *InputHistory) loadHistory() {
	if dir := filepath.Dir(h.historyFile); dir != "" {
		if _, err := os.Stat(dir); err != nil {
			_ = os.MkdirAll(dir, 0o755)
		}
	}
	h.history = h.readMergedFromDisk()
	h.refreshDiskState()
}

func (h *InputHistory) readLegacyEntries() []InputHistoryEntry {
	raw, err := os.ReadFile(h.legacyFile)
	if err != nil {
		return nil
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil
	}
	list, ok := parsed.([]any)
	if !ok {
		return nil
	}
	// 旧数组是新的在前；倒序遍历让序号跟随写入顺序。
	entries := make([]InputHistoryEntry, 0, len(list))
	for i := len(list) - 1; i >= 0; i-- {
		if entry, ok := parseInputHistoryEntry(list[i]); ok {
			entries = append(entries, entry)
		}
	}
	return entries
}

func parseLogEntry(line string) (InputHistoryEntry, bool) {
	var parsed any
	if err := json.Unmarshal([]byte(line), &parsed); err != nil {
		return InputHistoryEntry{}, false
	}
	return parseInputHistoryEntry(parsed)
}

type sequencedEntry struct {
	entry InputHistoryEntry
	seq   int
}

func (h *InputHistory) readMergedFromDisk() []InputHistoryEntry {
	sequenced := make([]sequencedEntry, 0)
	seq := 0
	for _, entry := range h.readLegacyEntries() {
		sequenced = append(sequenced, sequencedEntry{entry: entry, seq: seq})
		seq++
	}

	h.logLineCount = 0
	h.logEndsWithNewline = true
	if raw, err := os.ReadFile(h.historyFile); err == nil {
		text := string(raw)
		h.logEndsWithNewline = len(text) == 0 || strings.HasSuffix(text, "\n")
		for _, line := range strings.Split(text, "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			h.logLineCount++
			if entry, ok := parseLogEntry(line); ok {
				sequenced = append(sequenced, sequencedEntry{entry: entry, seq: seq})
				seq++
			}
		}
	}

	sort.SliceStable(sequenced, func(i, j int) bool {
		a, b := sequenced[i], sequenced[j]
		if a.entry.Timestamp != b.entry.Timestamp {
			return a.entry.Timestamp > b.entry.Timestamp
		}
		return a.seq > b.seq
	})
	seen := make(map[string]bool, len(sequenced))
	merged := make([]InputHistoryEntry, 0, min(len(sequenced), maxHistorySize))
	for _, item := range sequenced {
		if seen[item.entry.Text] {
			continue
		}
		seen[item.entry.Text] = true
		merged = append(merged, item.entry)
		if len(merged) >= maxHistorySize {
			break
		}
	}
	return merged
}

func (h *InputHistory) logSizeOnDisk() int64 {
	info, err := os.Stat(h.historyFile)
	if err != nil {
		return 0
	}
	return info.Size()
}

func (h *InputHistory) legacySignatureOnDisk() string {
	info, err := os.Stat(h.legacyFile)
	if err != nil {
		return "absent"
	}
	return fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixMilli())
}

func (h *InputHistory) refreshDiskState() {
	h.knownLogSize = h.logSizeOnDisk()
	h.knownLegacySignature = h.legacySignatureOnDisk()
}

// diskChangedUnderUs 判断另一个实例是否在本次合并后写过两个文件之一。
func (h *InputHistory) diskChangedUnderUs() bool {
	return h.logSizeOnDisk() != h.knownLogSize || h.legacySignatureOnDisk() != h.knownLegacySignature
}

// compact 把合并、截断后的历史以原子重写方式写回日志（旧的在前），并删掉被吸收的旧文件。
func (h *InputHistory) compact() {
	h.history = h.readMergedFromDisk()
	var builder strings.Builder
	for i := len(h.history) - 1; i >= 0; i-- {
		encoded, err := json.Marshal(h.history[i])
		if err != nil {
			continue
		}
		if builder.Len() > 0 {
			builder.WriteByte('\n')
		}
		builder.Write(encoded)
	}
	body := builder.String()
	if body != "" {
		body += "\n"
	}
	_ = util.WriteFileAtomically(h.historyFile, body)
	h.logEndsWithNewline = true
	h.logLineCount = len(h.history)
	_ = os.Remove(h.legacyFile)
	h.refreshDiskState()
}

// AddEntry 追加一条提交行；空白输入忽略。
func (h *InputHistory) AddEntry(text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()

	entry := InputHistoryEntry{Text: text, Timestamp: time.Now().UnixMilli()}
	deduped := make([]InputHistoryEntry, 0, len(h.history)+1)
	deduped = append(deduped, entry)
	for _, existing := range h.history {
		if existing.Text != text {
			deduped = append(deduped, existing)
		}
	}
	if len(deduped) > maxHistorySize {
		deduped = deduped[:maxHistorySize]
	}
	h.history = deduped

	dir := filepath.Dir(h.historyFile)
	if _, err := os.Stat(dir); err != nil {
		_ = os.MkdirAll(dir, 0o755)
	}

	_, err := util.WithFileMutexSync(h.historyFile+".lock", func() (struct{}, error) {
		otherWriter := h.diskChangedUnderUs()
		encoded, err := json.Marshal(entry)
		if err != nil {
			return struct{}{}, err
		}
		prefix := ""
		if !h.logEndsWithNewline {
			prefix = "\n"
		}
		line := prefix + string(encoded) + "\n"
		file, err := os.OpenFile(h.historyFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			return struct{}{}, err
		}
		if _, err := file.WriteString(line); err != nil {
			_ = file.Close()
			return struct{}{}, err
		}
		if err := file.Close(); err != nil {
			return struct{}{}, err
		}
		h.logEndsWithNewline = true
		h.logLineCount++
		h.knownLogSize += int64(len(line))

		if h.logLineCount > compactLineThreshold {
			h.compact()
		} else if otherWriter {
			// 另一个实例写过：它的条目也应进入内存列表，而不只在文件里。
			h.history = h.readMergedFromDisk()
			h.refreshDiskState()
		}
		return struct{}{}, nil
	}, nil)

	if err != nil {
		Error(fmt.Sprintf("Failed to save input history: %v", err))
		// 追加可能已在失败前落盘（压缩阶段）；同步已知大小让下次提交对当前数据合并。
		h.refreshDiskState()
		if h.logLineCount > compactLineThreshold {
			h.logLineCount = compactLineThreshold - 100
		}
	}
	h.resetNavigationLocked()
}

// NavigateUp 在历史中向上（更旧）导航；首次导航记住用户正在输入的内容。
func (h *InputHistory) NavigateUp(currentInput string) *string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.history) == 0 {
		return nil
	}
	if h.currentIndex == -1 {
		h.originalInput = currentInput
		h.currentIndex = 0
	} else if h.currentIndex < len(h.history)-1 {
		h.currentIndex++
	}
	if h.history[h.currentIndex].Text == "" {
		return nil
	}
	text := h.history[h.currentIndex].Text
	return &text
}

// NavigateDown 在历史中向下（更新）导航；越过最新一条时返回原始输入。
func (h *InputHistory) NavigateDown() *string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.currentIndex == -1 {
		return nil
	}
	if h.currentIndex > 0 {
		h.currentIndex--
		if h.history[h.currentIndex].Text == "" {
			return nil
		}
		text := h.history[h.currentIndex].Text
		return &text
	}
	original := h.originalInput
	h.resetNavigationLocked()
	return &original
}

// NavigationPosition 返回当前历史导航位置：index 从 0（最新）起，total 是条目总数。
func (h *InputHistory) NavigationPosition() (index, total int, active bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.currentIndex, len(h.history), h.currentIndex >= 0
}

// ResetNavigation 清空导航位置与原始输入。
func (h *InputHistory) ResetNavigation() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.resetNavigationLocked()
}

func (h *InputHistory) resetNavigationLocked() {
	h.currentIndex = -1
	h.originalInput = ""
}

// SearchMatches 返回包含 query 的条目（大小写不敏感，最新在前）。
func (h *InputHistory) SearchMatches(query string) []InputHistoryEntry {
	h.mu.Lock()
	defer h.mu.Unlock()
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return []InputHistoryEntry{}
	}
	matches := make([]InputHistoryEntry, 0)
	for _, entry := range h.history {
		if strings.Contains(strings.ToLower(entry.Text), needle) {
			matches = append(matches, entry)
		}
	}
	return matches
}

// GetHistory 返回内存历史的副本。
func (h *InputHistory) GetHistory() []InputHistoryEntry {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]InputHistoryEntry{}, h.history...)
}

// ClearHistory 清空内存与磁盘历史。
func (h *InputHistory) ClearHistory() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.history = []InputHistoryEntry{}
	h.resetNavigationLocked()
	dir := filepath.Dir(h.historyFile)
	if _, err := os.Stat(dir); err != nil {
		_ = os.MkdirAll(dir, 0o755)
	}
	if err := util.WriteFileAtomically(h.historyFile, ""); err != nil {
		Error(fmt.Sprintf("Failed to save input history: %v", err))
		return
	}
	_ = os.Remove(h.legacyFile)
	h.logEndsWithNewline = true
	h.logLineCount = 0
	h.refreshDiskState()
}
