// 会话历史管理：会话文件原子写入、sessions.json 索引防抖合并、列表/删除/旗标/fork/load，
// 以及图片附件的落盘外置与加载时编辑器缩略图回填。
//
// 来源：core/util/history.ts
package util

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/linanwanttodo/TNT/internal/core"
)

// SESSIONS_LIST_DEBOUNCE_MS 是 sessions.json 索引更新的合并窗口（毫秒）。
const SESSIONS_LIST_DEBOUNCE_MS = 500

// ListHistoryOptions 是列会话的过滤/分页选项（对应 protocol/core 的 ListHistoryOptions）。
type ListHistoryOptions struct {
	WorkspaceDirectory string
	Limit              int
	Offset             int
}

// SessionFlags 是会话在侧栏的旗标；nil 表示不修改该字段。
type SessionFlags struct {
	Pinned   *bool
	Archived *bool
	Unread   *bool
}

// HistoryManager 管理会话文件与 sessions.json 索引。
type HistoryManager struct {
	mu                  sync.Mutex
	pendingIndexUpdates map[string]core.BaseSessionMetadata
	// pendingOrder 记录待写行的先后顺序（对应 JS Map 的插入顺序），
	// 索引按创建顺序追加，倒序列表才保持“最新在前”。
	pendingOrder      []string
	sessionsListTimer *time.Timer
}

// NewHistoryManager 创建新的历史管理器。
func NewHistoryManager() *HistoryManager {
	return &HistoryManager{pendingIndexUpdates: map[string]core.BaseSessionMetadata{}}
}

// DefaultHistoryManager 是进程级单例（对应 TS 默认导出的 historyManager）。
var DefaultHistoryManager = NewHistoryManager()

// 测试可替换的原子写入口，用来模拟磁盘写入失败。
var historyWriteFile = WriteFileAtomically

func writeJSONAtomically(filePath string, data any) error {
	encoded, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	return historyWriteFile(filePath, string(encoded))
}

var historySessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// historyGlobalPath 是 getTntGlobalPath 的内联版本。
// shortcut: 待 batch 02.3 的 paths.go 落盘后改为调用 GetTntGlobalPath()。
func historyGlobalPath() string {
	dir := GlobalDir("")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

// historySessionsFolderPath 是 getSessionsFolderPath 的内联版本。
func historySessionsFolderPath() string {
	folder := filepath.Join(historyGlobalPath(), "sessions")
	_ = os.MkdirAll(folder, 0o755)
	return folder
}

// historySessionFilePath 是 getSessionFilePath 的内联版本：sessionId 只允许字母数字/下划线/连字符。
func historySessionFilePath(sessionID string) (string, error) {
	if !historySessionIDPattern.MatchString(sessionID) {
		return "", fmt.Errorf("Invalid session id: %s", sessionID)
	}
	return filepath.Join(historySessionsFolderPath(), sessionID+".json"), nil
}

// historySessionsListPath 是 getSessionsListPath 的内联版本；文件不存在时创建空数组。
func historySessionsListPath() string {
	filepath := filepath.Join(historySessionsFolderPath(), "sessions.json")
	if _, err := os.Stat(filepath); err != nil {
		_ = os.WriteFile(filepath, []byte("[]"), 0o644)
	}
	return filepath
}

func readSessionsListFromDisk() ([]core.BaseSessionMetadata, error) {
	raw, err := os.ReadFile(historySessionsListPath())
	if err != nil {
		if os.IsNotExist(err) {
			return []core.BaseSessionMetadata{}, nil
		}
		return nil, err
	}
	if strings.TrimSpace(string(raw)) == "" {
		return []core.BaseSessionMetadata{}, nil
	}
	var rows []map[string]any
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	list := make([]core.BaseSessionMetadata, 0, len(rows))
	for _, row := range rows {
		meta, ok, err := decodeSessionMetadata(row)
		if err != nil {
			return nil, err
		}
		if ok {
			list = append(list, meta)
		}
	}
	return list, nil
}

// decodeSessionMetadata 把索引行转成 BaseSessionMetadata；兼容 TS 写入的数字型 dateCreated，
// 并过滤带旧版 session_id 字段的行。ok=false 表示旧格式行。
func decodeSessionMetadata(row map[string]any) (core.BaseSessionMetadata, bool, error) {
	if _, legacy := row["session_id"].(string); legacy {
		return core.BaseSessionMetadata{}, false, nil
	}
	if created, exists := row["dateCreated"]; exists {
		if _, isString := created.(string); !isString {
			row["dateCreated"] = fmt.Sprint(created)
		}
	}
	encoded, err := json.Marshal(row)
	if err != nil {
		return core.BaseSessionMetadata{}, false, err
	}
	var meta core.BaseSessionMetadata
	if err := json.Unmarshal(encoded, &meta); err != nil {
		return core.BaseSessionMetadata{}, false, err
	}
	return meta, true, nil
}

// FlushSessionsList 立即写出待合并的 sessions.json 索引更新。
func (h *HistoryManager) FlushSessionsList() {
	h.mu.Lock()
	if h.sessionsListTimer != nil {
		h.sessionsListTimer.Stop()
		h.sessionsListTimer = nil
	}
	if len(h.pendingIndexUpdates) == 0 {
		h.mu.Unlock()
		return
	}
	updates := h.pendingIndexUpdates
	order := h.pendingOrder
	h.pendingIndexUpdates = map[string]core.BaseSessionMetadata{}
	h.pendingOrder = nil
	h.mu.Unlock()

	listPath := historySessionsListPath()
	_, err := WithSessionsListLock(listPath, func() (struct{}, error) {
		list, err := readSessionsListFromDisk()
		if err != nil {
			return struct{}{}, err
		}
		for _, id := range order {
			update := updates[id]
			found := false
			for i := range list {
				if list[i].SessionID == update.SessionID {
					list[i].Title = update.Title
					list[i].WorkspaceDirectory = update.WorkspaceDirectory
					list[i].MessageCount = update.MessageCount
					// 镜像 /resume、/subagents 过滤用到的字段。
					list[i].ParentSessionID = update.ParentSessionID
					list[i].SubagentType = update.SubagentType
					list[i].ChatModelTitle = update.ChatModelTitle
					found = true
					break
				}
			}
			if !found {
				list = append(list, update)
			}
		}
		return struct{}{}, writeJSONAtomically(listPath, list)
	})
	if err != nil {
		// 失败的更新放回待写集合，后续 flush 还能重试；不向上抛，列表/删除调用方不能因此失败。
		h.mu.Lock()
		for _, id := range order {
			if _, exists := h.pendingIndexUpdates[id]; !exists {
				h.pendingIndexUpdates[id] = updates[id]
				h.pendingOrder = append(h.pendingOrder, id)
			}
		}
		h.mu.Unlock()
		Logger.Error(fmt.Errorf("Error flushing sessions.json index: %w", err))
	}
}

func (h *HistoryManager) scheduleSessionsListWrite(update core.BaseSessionMetadata) {
	h.mu.Lock()
	if _, exists := h.pendingIndexUpdates[update.SessionID]; !exists {
		h.pendingOrder = append(h.pendingOrder, update.SessionID)
	}
	h.pendingIndexUpdates[update.SessionID] = update
	if h.sessionsListTimer != nil {
		h.mu.Unlock()
		return
	}
	h.sessionsListTimer = time.AfterFunc(SESSIONS_LIST_DEBOUNCE_MS*time.Millisecond, func() {
		h.mu.Lock()
		h.sessionsListTimer = nil
		h.mu.Unlock()
		h.FlushSessionsList()
	})
	h.mu.Unlock()
}

// List 返回会话元数据（新会话在前），可按工作区目录过滤并分页。
func (h *HistoryManager) List(options ListHistoryOptions) []core.BaseSessionMetadata {
	h.FlushSessionsList()
	listPath := historySessionsListPath()
	raw, err := os.ReadFile(listPath)
	if err != nil {
		return []core.BaseSessionMetadata{}
	}
	var rawList []map[string]any
	if err := json.Unmarshal(raw, &rawList); err != nil {
		Logger.Warn(fmt.Sprintf("Error parsing array: %v", err))
		return []core.BaseSessionMetadata{}
	}

	sessions := make([]core.BaseSessionMetadata, 0, len(rawList))
	for _, entry := range rawList {
		meta, ok, err := decodeSessionMetadata(entry)
		if err != nil || !ok {
			continue
		}
		sessions = append(sessions, meta)
	}
	// sessions.json 按创建时间顺序写入，倒序即最新在前。
	for i, j := 0, len(sessions)-1; i < j; i, j = i+1, j-1 {
		sessions[i], sessions[j] = sessions[j], sessions[i]
	}

	if options.WorkspaceDirectory != "" {
		target := strings.ToLower(options.WorkspaceDirectory)
		filtered := make([]core.BaseSessionMetadata, 0, len(sessions))
		for _, session := range sessions {
			if strings.ToLower(session.WorkspaceDirectory) == target {
				filtered = append(filtered, session)
			}
		}
		sessions = filtered
	}

	if options.Limit > 0 {
		offset := options.Offset
		if offset < 0 {
			offset = 0
		}
		if offset >= len(sessions) {
			return []core.BaseSessionMetadata{}
		}
		end := offset + options.Limit
		if end > len(sessions) {
			end = len(sessions)
		}
		sessions = sessions[offset:end]
	}
	return sessions
}

// Delete 删除会话文件与 sessions.json 里对应的行。
func (h *HistoryManager) Delete(sessionID string) error {
	// 先把防抖中的更新落盘，避免它把即将删除的行又写回来。
	h.FlushSessionsList()
	sessionFile, err := historySessionFilePath(sessionID)
	if err != nil {
		return err
	}
	if _, err := os.Stat(sessionFile); err != nil {
		return fmt.Errorf("Session file %s does not exist", sessionFile)
	}
	listPath := historySessionsListPath()
	_, err = WithSessionsListLock(listPath, func() (struct{}, error) {
		if err := os.Remove(sessionFile); err != nil {
			return struct{}{}, err
		}
		list, err := readSessionsListFromDisk()
		if err != nil {
			return struct{}{}, err
		}
		filtered := make([]core.BaseSessionMetadata, 0, len(list))
		for _, session := range list {
			if session.SessionID != sessionID {
				filtered = append(filtered, session)
			}
		}
		if err := writeJSONAtomically(listPath, filtered); err != nil {
			return struct{}{}, err
		}
		h.mu.Lock()
		delete(h.pendingIndexUpdates, sessionID)
		h.mu.Unlock()
		return struct{}{}, nil
	})
	return err
}

// SetFlags 更新 sessions.json 里会话的 pinned/archived/unread 旗标。
func (h *HistoryManager) SetFlags(sessionID string, flags SessionFlags) (core.BaseSessionMetadata, error) {
	h.FlushSessionsList()
	listPath := historySessionsListPath()
	return WithSessionsListLock(listPath, func() (core.BaseSessionMetadata, error) {
		list, err := readSessionsListFromDisk()
		if err != nil {
			return core.BaseSessionMetadata{}, err
		}
		for i := range list {
			if list[i].SessionID != sessionID {
				continue
			}
			if flags.Pinned != nil {
				list[i].Pinned = *flags.Pinned
			}
			if flags.Archived != nil {
				list[i].Archived = *flags.Archived
			}
			if flags.Unread != nil {
				list[i].Unread = *flags.Unread
			}
			if err := writeJSONAtomically(listPath, list); err != nil {
				return core.BaseSessionMetadata{}, err
			}
			return list[i], nil
		}
		return core.BaseSessionMetadata{}, fmt.Errorf("Session %s not found in sessions list", sessionID)
	})
}

// Fork 把会话完整复制成一个新会话文件（新 id），原会话不动。
func (h *HistoryManager) Fork(sessionID string) (core.BaseSessionMetadata, error) {
	sessionFile, err := historySessionFilePath(sessionID)
	if err != nil {
		return core.BaseSessionMetadata{}, err
	}
	if _, err := os.Stat(sessionFile); err != nil {
		return core.BaseSessionMetadata{}, fmt.Errorf("Session file for %s does not exist", sessionID)
	}
	raw, err := os.ReadFile(sessionFile)
	if err != nil {
		return core.BaseSessionMetadata{}, err
	}
	var original map[string]any
	if err := json.Unmarshal(raw, &original); err != nil {
		return core.BaseSessionMetadata{}, fmt.Errorf("Cannot fork session %s: its file is corrupt (%v)", sessionID, err)
	}
	history, ok := original["history"].([]any)
	if !ok {
		return core.BaseSessionMetadata{}, fmt.Errorf("Cannot fork session %s: its file is corrupt (no history array)", sessionID)
	}

	forked := make(map[string]any, len(original))
	for key, value := range original {
		forked[key] = value
	}
	forkedID := uuid.NewString()
	forked["sessionId"] = forkedID
	title, _ := original["title"].(string)
	if title == "" {
		title = NewSessionTitle
	}
	forked["title"] = title + " (fork)"
	forked["history"] = deepCopyJSON(history)
	// 会话级用量、排队消息与目标生命周期不继承；fork 是顶层会话。
	delete(forked, "usage")
	delete(forked, "pendingSubagentMessages")
	delete(forked, "goalState")
	delete(forked, "parentSessionId")

	if err := h.SaveFields(forked); err != nil {
		return core.BaseSessionMetadata{}, err
	}
	for _, meta := range h.List(ListHistoryOptions{}) {
		if meta.SessionID == forkedID {
			return meta, nil
		}
	}
	return core.BaseSessionMetadata{}, errors.New("Forked session was not recorded in sessions list")
}

// ClearAll 清空整个 sessions 目录与待写索引。
func (h *HistoryManager) ClearAll() {
	h.mu.Lock()
	if h.sessionsListTimer != nil {
		h.sessionsListTimer.Stop()
		h.sessionsListTimer = nil
	}
	h.pendingIndexUpdates = map[string]core.BaseSessionMetadata{}
	h.pendingOrder = nil
	h.mu.Unlock()
	_ = os.RemoveAll(historySessionsFolderPath())
}

// Exists 报告会话文件是否存在。
func (h *HistoryManager) Exists(sessionID string) bool {
	sessionFile, err := historySessionFilePath(sessionID)
	if err != nil {
		return false
	}
	_, err = os.Stat(sessionFile)
	return err == nil
}

// Load 加载会话；不存在时返回默认空会话，文件损坏时先备份再报错。
func (h *HistoryManager) Load(sessionID string) (*core.Session, error) {
	sessionFile, err := historySessionFilePath(sessionID)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(sessionFile)
	if err != nil {
		if os.IsNotExist(err) {
			return &core.Session{
				History:            []core.ChatHistoryItem{},
				Title:              NewSessionTitle,
				WorkspaceDirectory: "",
				SessionID:          sessionID,
			}, nil
		}
		return nil, err
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		backup := fmt.Sprintf("%s.corrupt-%d", sessionFile, time.Now().UnixMilli())
		_ = copyFileBestEffort(sessionFile, backup)
		return nil, fmt.Errorf("Session file %s is corrupt (backup at %s): %v", sessionFile, backup, err)
	}
	doc["sessionId"] = sessionID
	if history, ok := doc["history"].([]any); ok {
		if rehydrated, err := rehydrateEditorStateAttachments(history); err == nil {
			doc["history"] = rehydrated
		} else {
			Logger.Warn(fmt.Sprintf("Failed to rehydrate editor attachments: %v", err))
		}
	}
	encoded, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	var session core.Session
	if err := json.Unmarshal(encoded, &session); err != nil {
		return nil, err
	}
	return &session, nil
}

func copyFileBestEffort(from, to string) error {
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	return os.WriteFile(to, data, 0o644)
}

// Save 保存会话：与磁盘上已有字段合并后原子写入，并防抖更新 sessions.json 索引。
func (h *HistoryManager) Save(session *core.Session) error {
	encoded, err := json.Marshal(session)
	if err != nil {
		return err
	}
	var fields map[string]any
	if err := json.Unmarshal(encoded, &fields); err != nil {
		return err
	}
	return h.SaveFields(fields)
}

// SaveFields 以字段表保存会话；值为 nil 表示显式清除该字段（对应 TS 的 undefined）。
func (h *HistoryManager) SaveFields(fields map[string]any) error {
	sessionID, _ := fields["sessionId"].(string)
	sessionFilePath, err := historySessionFilePath(sessionID)
	if err != nil {
		return err
	}

	// 先与磁盘上的会话合并：调用方没带的字段保留磁盘值，显式 nil 才删除。
	merged := map[string]any{}
	if raw, err := os.ReadFile(sessionFilePath); err == nil {
		var existing map[string]any
		if json.Unmarshal(raw, &existing) == nil && existing != nil {
			for key, value := range existing {
				merged[key] = value
			}
		}
	}
	for key, value := range fields {
		if value == nil {
			delete(merged, key)
		} else {
			merged[key] = value
		}
	}

	historyToWrite := merged["history"]
	if history, ok := historyToWrite.([]any); ok {
		if externalized, err := externalizeHistoryAttachments(history); err == nil {
			historyToWrite = externalized
		} else {
			Logger.Warn(fmt.Sprintf("Failed to externalize attachments, saving session inline: %v", err))
		}
	}

	// 固定写出字段顺序：sessionId、title、workspaceDirectory、history 打头，便于人工阅读。
	ordered := newOrderedJSONObject()
	for _, key := range []string{"sessionId", "title", "workspaceDirectory"} {
		ordered.set(key, merged[key])
	}
	ordered.set("history", historyToWrite)
	if value, ok := merged["mode"]; ok && value != nil {
		ordered.set("mode", value)
	}
	if value, ok := merged["chatModelTitle"]; ok && value != nil {
		ordered.set("chatModelTitle", value)
	}
	if value, ok := merged["usage"]; ok && value != nil {
		ordered.set("usage", value)
	}
	// 其余可选字段（goal、outputStyle、parentSessionId…）原样保留。
	remaining := make([]string, 0, len(merged))
	for key := range merged {
		if !ordered.has(key) {
			remaining = append(remaining, key)
		}
	}
	sort.Strings(remaining)
	for _, key := range remaining {
		if value := merged[key]; value != nil {
			ordered.set(key, value)
		}
	}

	if err := writeJSONAtomically(sessionFilePath, ordered); err != nil {
		return err
	}

	// 更新 sessions.json 索引（防抖合并，见 pendingIndexUpdates）。
	sessionsListFilePath := historySessionsListPath()
	list, err := readSessionsListFromDisk()
	if err != nil {
		var syntaxErr *json.SyntaxError
		if errors.As(err, &syntaxErr) {
			return fmt.Errorf("It looks like there is a JSON formatting error in your sessions.json file (%s). Please fix this before creating a new session.", sessionsListFilePath)
		}
		return fmt.Errorf("It looks like there is a validation error in your sessions.json file (%s). Please fix this before creating a new session. Error: %v", sessionsListFilePath, err)
	}

	var existing *core.BaseSessionMetadata
	for i := range list {
		if list[i].SessionID == sessionID {
			existing = &list[i]
			break
		}
	}
	h.mu.Lock()
	pendingExisting, hasPending := h.pendingIndexUpdates[sessionID]
	h.mu.Unlock()

	messageCount := 0
	if history, ok := merged["history"].([]any); ok {
		for _, entry := range history {
			item, ok := entry.(map[string]any)
			if !ok {
				continue
			}
			message, ok := item["message"].(map[string]any)
			if !ok {
				continue
			}
			if role, _ := message["role"].(string); role == "assistant" {
				messageCount++
			}
		}
	}

	dateCreated := strconv.FormatInt(time.Now().UnixMilli(), 10)
	if existing != nil && existing.DateCreated != "" {
		dateCreated = existing.DateCreated
	} else if hasPending && pendingExisting.DateCreated != "" {
		dateCreated = pendingExisting.DateCreated
	}

	title, _ := sessionTitleFromMerged(merged)
	var chatModelTitle *string
	if value, ok := merged["chatModelTitle"].(string); ok {
		chatModelTitle = &value
	}
	h.scheduleSessionsListWrite(core.BaseSessionMetadata{
		SessionID:          sessionID,
		Title:              title,
		DateCreated:        dateCreated,
		WorkspaceDirectory: stringField(merged, "workspaceDirectory"),
		MessageCount:       messageCount,
		ParentSessionID:    stringField(merged, "parentSessionId"),
		SubagentType:       stringField(merged, "subagentType"),
		ChatModelTitle:     chatModelTitle,
	})
	return nil
}

func sessionTitleFromMerged(merged map[string]any) (string, bool) {
	title, ok := merged["title"].(string)
	return title, ok
}

func stringField(values map[string]any, key string) string {
	value, _ := values[key].(string)
	return value
}

// orderedJSONObject 按插入顺序序列化字段（Go 的 map 默认按 key 排序）。
type orderedJSONObject struct {
	keys   []string
	values map[string]any
}

func newOrderedJSONObject() *orderedJSONObject {
	return &orderedJSONObject{values: map[string]any{}}
}

func (o *orderedJSONObject) set(key string, value any) {
	if _, exists := o.values[key]; !exists {
		o.keys = append(o.keys, key)
	}
	o.values[key] = value
}

func (o *orderedJSONObject) has(key string) bool {
	_, exists := o.values[key]
	return exists
}

func (o *orderedJSONObject) MarshalJSON() ([]byte, error) {
	var builder strings.Builder
	builder.WriteByte('{')
	for i, key := range o.keys {
		if i > 0 {
			builder.WriteByte(',')
		}
		encodedKey, err := json.Marshal(key)
		if err != nil {
			return nil, err
		}
		encodedValue, err := json.Marshal(o.values[key])
		if err != nil {
			return nil, err
		}
		builder.Write(encodedKey)
		builder.WriteByte(':')
		builder.Write(encodedValue)
	}
	builder.WriteByte('}')
	return []byte(builder.String()), nil
}

// ---- 图片附件外置/回填（对应 core/attachments/materialize.ts + attachmentStore.ts 的会话部分） ----

// shortcut: 附件存储与 materialize 模块属其它批次尚未落盘；先内联历史持久化需要的
// 最小实现（sha256 内容寻址、分片目录、data URL 往返），后续替换为 attachments 包。

var mimeToExt = map[string]string{
	"image/png":                "png",
	"image/jpeg":               "jpg",
	"image/gif":                "gif",
	"image/webp":               "webp",
	"image/bmp":                "bmp",
	"image/svg+xml":            "svg",
	"image/tiff":               "tiff",
	"image/avif":               "avif",
	"image/heic":               "heic",
	"image/heif":               "heif",
	"application/pdf":          "pdf",
	"application/json":         "json",
	"application/zip":          "zip",
	"application/gzip":         "gz",
	"application/octet-stream": "bin",
	"text/plain":               "txt",
	"text/markdown":            "md",
	"text/csv":                 "csv",
	"text/html":                "html",
	"audio/wav":                "wav",
	"audio/mpeg":               "mp3",
	"audio/ogg":                "ogg",
	"video/mp4":                "mp4",
	"video/webm":               "webm",
}

var extToMime = map[string]string{
	"png":  "image/png",
	"jpg":  "image/jpeg",
	"jpeg": "image/jpeg",
	"gif":  "image/gif",
	"webp": "image/webp",
	"bmp":  "image/bmp",
	"svg":  "image/svg+xml",
	"tiff": "image/tiff",
	"tif":  "image/tiff",
	"avif": "image/avif",
	"heic": "image/heic",
	"heif": "image/heif",
	"pdf":  "application/pdf",
	"json": "application/json",
	"zip":  "application/zip",
	"gz":   "application/gzip",
	"txt":  "text/plain",
	"md":   "text/markdown",
	"csv":  "text/csv",
	"html": "text/html",
	"wav":  "audio/wav",
	"mp3":  "audio/mpeg",
	"ogg":  "audio/ogg",
	"mp4":  "video/mp4",
	"webm": "video/webm",
}

const (
	maxImageAttachmentBytes = 10 * 1024 * 1024
	maxFileAttachmentBytes  = 25 * 1024 * 1024
	attachmentURIScheme     = "tnt-attachment://"
)

var attachmentHashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

func attachmentsRoot() string {
	if override := os.Getenv("TNT_ATTACHMENTS_DIR"); override != "" {
		if filepath.IsAbs(override) {
			return override
		}
		if abs, err := filepath.Abs(override); err == nil {
			return abs
		}
		return override
	}
	base := GlobalDir("")
	if !filepath.IsAbs(base) {
		if abs, err := filepath.Abs(base); err == nil {
			base = abs
		}
	}
	return filepath.Join(base, "attachments")
}

func extForMime(mime string) string {
	if ext, ok := mimeToExt[strings.ToLower(mime)]; ok {
		return ext
	}
	if idx := strings.Index(mime, "/"); idx >= 0 {
		subtype := mime[idx+1:]
		if plus := strings.Index(subtype, "+"); plus >= 0 {
			subtype = subtype[:plus]
		}
		cleaned := strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				return r
			}
			return -1
		}, strings.ToLower(subtype))
		if cleaned != "" && len(cleaned) <= 10 {
			return cleaned
		}
	}
	return "bin"
}

func mimeForAttachmentExtension(ext string) string {
	if mime, ok := extToMime[strings.ToLower(strings.TrimPrefix(ext, "."))]; ok {
		return mime
	}
	return "application/octet-stream"
}

// putAttachmentDataURL 把 data URL 内容存入附件目录并返回 AttachmentRef 字段表。
func putAttachmentDataURL(dataURL string) (map[string]any, error) {
	if !strings.HasPrefix(dataURL, "data:") {
		return nil, errors.New("not a data URL")
	}
	comma := strings.Index(dataURL, ",")
	if comma < 0 {
		return nil, errors.New("malformed data URL")
	}
	header := dataURL[len("data:"):comma]
	payload := dataURL[comma+1:]
	parts := strings.Split(header, ";")
	mime := parts[0]
	if mime == "" {
		mime = "text/plain"
	}
	isBase64 := false
	for _, part := range parts[1:] {
		if strings.EqualFold(strings.TrimSpace(part), "base64") {
			isBase64 = true
		}
	}
	var data []byte
	if isBase64 {
		decoded, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			return nil, err
		}
		data = decoded
	} else {
		decoded, err := url.PathUnescape(payload)
		if err != nil {
			return nil, err
		}
		data = []byte(decoded)
	}

	kind := "file"
	if strings.HasPrefix(strings.ToLower(mime), "image/") {
		kind = "image"
	}
	limit := maxFileAttachmentBytes
	if kind == "image" {
		limit = maxImageAttachmentBytes
	}
	if len(data) > limit {
		return nil, fmt.Errorf("attachment exceeds %d bytes", limit)
	}

	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	root := attachmentsRoot()
	dir := filepath.Join(root, hash[:2])
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	finalPath := filepath.Join(dir, hash+"."+extForMime(mime))
	if _, err := os.Stat(finalPath); err != nil {
		if err := os.WriteFile(finalPath, data, 0o600); err != nil {
			return nil, err
		}
	}
	return map[string]any{
		"kind": kind,
		"ref":  hash,
		"mime": mime,
		"size": len(data),
	}, nil
}

// locateAttachmentByHash 在分片目录里查找 "<hash>.<ext>" 文件。
func locateAttachmentByHash(hash string) (string, bool) {
	if !attachmentHashPattern.MatchString(hash) {
		return "", false
	}
	dir := filepath.Join(attachmentsRoot(), hash[:2])
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	prefix := hash + "."
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, prefix) && !strings.HasSuffix(name, ".tmp") {
			return filepath.Join(dir, name), true
		}
	}
	return "", false
}

func readAttachmentAsDataURL(hash string) (string, bool) {
	file, ok := locateAttachmentByHash(hash)
	if !ok {
		return "", false
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", false
	}
	ext := strings.TrimPrefix(filepath.Ext(file), ".")
	mime := mimeForAttachmentExtension(ext)
	return fmt.Sprintf("data:%s;base64,%s", mime, base64.StdEncoding.EncodeToString(data)), true
}

func parseAttachmentURI(uri string) (string, bool) {
	if !strings.HasPrefix(uri, attachmentURIScheme) {
		return "", false
	}
	hash := strings.TrimSpace(strings.TrimPrefix(uri, attachmentURIScheme))
	if !attachmentHashPattern.MatchString(hash) {
		return "", false
	}
	return hash, true
}

// rewriteEditorImageSrcs 递归重写 editorState 树里 image 节点的 attrs.src。
func rewriteEditorImageSrcs(node any, rewrite func(string) string) {
	switch typed := node.(type) {
	case map[string]any:
		if nodeType, _ := typed["type"].(string); nodeType == "image" {
			if attrs, ok := typed["attrs"].(map[string]any); ok {
				if src, ok := attrs["src"].(string); ok {
					attrs["src"] = rewrite(src)
				}
			}
		}
		for _, value := range typed {
			rewriteEditorImageSrcs(value, rewrite)
		}
	case []any:
		for _, item := range typed {
			rewriteEditorImageSrcs(item, rewrite)
		}
	}
}

func deepCopyJSON(value any) any {
	encoded, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var copied any
	if err := json.Unmarshal(encoded, &copied); err != nil {
		return value
	}
	return copied
}

// externalizeHistoryAttachments 返回历史副本：内联 base64 图片变成附件引用。
func externalizeHistoryAttachments(history []any) ([]any, error) {
	copied, _ := deepCopyJSON(history).([]any)
	if copied == nil {
		return history, nil
	}
	for _, entry := range copied {
		item, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if message, ok := item["message"].(map[string]any); ok {
			if content, ok := message["content"].([]any); ok {
				parts := make([]any, 0, len(content))
				for _, rawPart := range content {
					part, ok := rawPart.(map[string]any)
					if !ok {
						parts = append(parts, rawPart)
						continue
					}
					if partType, _ := part["type"].(string); partType == "imageUrl" {
						if imageURL, ok := part["imageUrl"].(map[string]any); ok {
							if urlString, ok := imageURL["url"].(string); ok && strings.HasPrefix(urlString, "data:") {
								ref, err := putAttachmentDataURL(urlString)
								if err != nil {
									Logger.Warn(fmt.Sprintf("Failed to externalize image attachment, keeping it inline: %v", err))
									parts = append(parts, part)
									continue
								}
								parts = append(parts, map[string]any{"type": "attachment", "attachment": ref})
								continue
							}
						}
					}
					parts = append(parts, part)
				}
				message["content"] = parts
			}
		}
		if editorState, ok := item["editorState"]; ok && editorState != nil {
			rewriteEditorImageSrcs(editorState, func(src string) string {
				if !strings.HasPrefix(src, "data:") {
					return src
				}
				ref, err := putAttachmentDataURL(src)
				if err != nil {
					Logger.Warn(fmt.Sprintf("Failed to externalize editor image, keeping it inline: %v", err))
					return src
				}
				hash, _ := ref["ref"].(string)
				if hash == "" {
					return src
				}
				return attachmentURIScheme + hash
			})
		}
	}
	return copied, nil
}

// rehydrateEditorStateAttachments 返回历史副本：editorState 的 tnt-attachment:// 还原为 data URL。
func rehydrateEditorStateAttachments(history []any) ([]any, error) {
	copied, _ := deepCopyJSON(history).([]any)
	if copied == nil {
		return history, nil
	}
	for _, entry := range copied {
		item, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		editorState, ok := item["editorState"]
		if !ok || editorState == nil {
			continue
		}
		rewriteEditorImageSrcs(editorState, func(src string) string {
			hash, ok := parseAttachmentURI(src)
			if !ok {
				return src
			}
			if dataURL, ok := readAttachmentAsDataURL(hash); ok {
				return dataURL
			}
			return src
		})
	}
	return copied, nil
}
