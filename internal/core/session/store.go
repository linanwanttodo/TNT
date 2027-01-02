// 会话持久化存储：追加式 transcript（session.jsonl）+ 派生缓存 meta.json +
// 周期投影 snapshot.json，租约锁防止多进程并发写，删除进回收站可恢复。
// 来源：core/session/store.ts
package session

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

const trashKeepCount = 50
const defaultMaxTranscriptBytes int64 = 32 * 1024 * 1024
const defaultSnapshotEveryRecords = 500

// 写合并窗口：只变状态的 sync 合并这么久再记；带内容的记录（新消息、工具结果、
// 压缩）从不等待。meta.json 是列表缓存，最多每窗口原子重写一次。
const (
	StateSyncDebounceMs int64 = 200
	StateSyncMaxWaitMs  int64 = 1000
	MetaWriteThrottleMs int64 = 1000
)

const (
	DefaultSubagentRetentionDays           = 90
	DefaultSubagentRetentionMaxBytes int64 = 2 * 1024 * 1024 * 1024
)

const leaseClaimGraceMs int64 = 30_000

// SubagentRetentionOptions 是子会话保留裁剪参数。
type SubagentRetentionOptions struct {
	RetentionDays    *float64
	MaxTotalBytes    *float64
	ActiveSessionIDs []string
	DryRun           bool
	Now              int64
}

// SubagentRetentionResult 是裁剪结果。
type SubagentRetentionResult struct {
	PrunedSessionIDs []string `json:"prunedSessionIds"`
	Scanned          int      `json:"scanned"`
	RemainingBytes   int64    `json:"remainingBytes"`
}

// SessionSource 是会话来源。
type SessionSource string

const (
	SourceCLI      SessionSource = "cli"
	SourceACP      SessionSource = "acp"
	SourceServe    SessionSource = "serve"
	SourceSubagent SessionSource = "subagent"
	SourceImport   SessionSource = "import"
	SourceReview   SessionSource = "review"
)

// SessionMeta 是一个会话的持久元数据（派生自 transcript，可重建）。
type SessionMeta struct {
	core.BaseSessionMetadata
	UpdatedAt         string        `json:"updatedAt"`
	FirstUserMessage  string        `json:"firstUserMessage,omitempty"`
	Source            SessionSource `json:"source"`
	DelegationDepth   int           `json:"delegationDepth,omitempty"`
	WorkspaceIdentity string        `json:"workspaceIdentity,omitempty"`
	SchemaVersion     int           `json:"schemaVersion"`
	EntryCount        int           `json:"entryCount"`
	SizeBytes         int64         `json:"sizeBytes"`
}

// LoadedSession 是加载结果。
type LoadedSession struct {
	Session core.Session
	Meta    SessionMeta
	Origin  string
}

// SessionCheckoutOptions 是 checkout 参数。
type SessionCheckoutOptions struct {
	LeafID      *string
	SummaryItem *core.ChatHistoryItem
	SummaryOf   *SessionCheckoutBranch
}

// SessionCheckoutBranch 描述摘要覆盖的分支。
type SessionCheckoutBranch struct {
	FromLeafID *string
	Entries    int
}

// SessionCheckoutResult 是 checkout 结果。
type SessionCheckoutResult struct {
	History []core.ChatHistoryItem
	LeafID  *string
}

// SessionStoreErrorCode 是错误码。
type SessionStoreErrorCode string

const (
	StoreErrInvalidID SessionStoreErrorCode = "INVALID_ID"
	StoreErrCorrupt   SessionStoreErrorCode = "CORRUPT"
	StoreErrLeased    SessionStoreErrorCode = "LEASED"
	StoreErrNotFound  SessionStoreErrorCode = "NOT_FOUND"
	StoreErrConflict  SessionStoreErrorCode = "CONFLICT"
	StoreErrTooLarge  SessionStoreErrorCode = "TOO_LARGE"
)

// SessionStoreError 是带错误码的存储错误。
type SessionStoreError struct {
	Code    SessionStoreErrorCode
	Message string
}

func (e *SessionStoreError) Error() string     { return e.Message }
func (e *SessionStoreError) ErrorCode() string { return string(e.Code) }

// SessionLeaseHolder 是租约持有者记录。
type SessionLeaseHolder struct {
	PID       float64 `json:"pid"`
	WriterID  string  `json:"writerId"`
	StartedAt string  `json:"startedAt"`
}

// SessionLeaseError 表示会话已被其他进程打开。
type SessionLeaseError struct {
	SessionID string
	Holder    *SessionLeaseHolder
}

func (e *SessionLeaseError) Error() string {
	if e.Holder != nil {
		return i18n.T("sessionCore.alreadyOpenPid", map[string]any{"session": e.SessionID, "pid": int64(e.Holder.PID)})
	}
	return i18n.T("sessionCore.alreadyOpen", map[string]any{"session": e.SessionID})
}
func (e *SessionLeaseError) ErrorCode() string { return string(StoreErrLeased) }

// SessionStoreListOptions 是列表过滤参数。
type SessionStoreListOptions struct {
	Cwd              *string
	ParentSessionID  *string
	Limit            int
	Offset           int
	IncludeSubagents bool
	IncludeEmpty     bool
	IncludeArchived  bool
	ExcludeLeased    bool
}

type sessionScalars struct {
	chatModelTitle             *string
	usage                      *core.SessionUsage
	teamModelOverrides         map[string]string
	goalState                  *core.SessionGoalState
	title                      string
	mode                       core.MessageModes
	goal                       string
	outputStyle                string
	promptProfile              string
	fullMode                   bool
	activeTeam                 string
	teamRuns                   []core.TeamRunRecord
	pendingSubagentMessages    []string
	hasPendingSubagentMessages bool
	hasGoalState               bool
}

type boundSession struct {
	history              []map[string]any
	scalars              sessionScalars
	meta                 SessionMeta
	origin               string
	compactionIDs        map[string]bool
	recordsSinceSnapshot int
}

type pendingStateSync struct {
	session         core.Session
	firstDeferredAt int64
	timer           *time.Timer
}

type pendingMetaWrite struct {
	meta  SessionMeta
	timer *time.Timer
}

func nowISO() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
}

func messageTimestampOfMap(item map[string]any) string {
	if value, ok := item["messageTimestamp"].(string); ok && value != "" {
		return value
	}
	return ""
}

func setMessageTimestampMap(item map[string]any, iso string) {
	item["messageTimestamp"] = iso
}

func stampMissingTimestampsMap(items []map[string]any, iso string) {
	for _, item := range items {
		if messageTimestampOfMap(item) == "" {
			setMessageTimestampMap(item, iso)
		}
	}
}

func cloneValue(value any) any {
	// JSON 一轮往返等价 TS 的展开复制，也归一化数字与切片类型。
	payload, err := json.Marshal(value)
	if err != nil {
		return value
	}
	var cloned any
	if err := json.Unmarshal(payload, &cloned); err != nil {
		return value
	}
	return cloned
}

func cloneMap(source map[string]any) map[string]any {
	if source == nil {
		return nil
	}
	cloned := cloneValue(source)
	if result, ok := cloned.(map[string]any); ok {
		return result
	}
	return map[string]any{}
}

func canonicalJSON(value any) string {
	payload, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprintf("%v", value)
	}
	return string(payload)
}

func deepEqualJSON(a, b any) bool {
	return canonicalJSON(a) == canonicalJSON(b)
}

func itemToMap(item core.ChatHistoryItem) map[string]any {
	payload, err := json.Marshal(item)
	if err != nil {
		return map[string]any{}
	}
	var decoded map[string]any
	if err := json.Unmarshal(payload, &decoded); err != nil {
		return map[string]any{}
	}
	return decoded
}

func mapToItem(source map[string]any) core.ChatHistoryItem {
	payload, err := json.Marshal(source)
	if err != nil {
		return core.ChatHistoryItem{}
	}
	var item core.ChatHistoryItem
	_ = json.Unmarshal(payload, &item)
	return item
}

func mapsToItems(source []map[string]any) []core.ChatHistoryItem {
	items := make([]core.ChatHistoryItem, 0, len(source))
	for _, entry := range source {
		items = append(items, mapToItem(entry))
	}
	return items
}

func itemsToMaps(items []core.ChatHistoryItem) []map[string]any {
	result := make([]map[string]any, 0, len(items))
	for _, item := range items {
		result = append(result, itemToMap(item))
	}
	return result
}

func ensureMessageIDMap(item map[string]any) string {
	if current, ok := item["messageId"].(string); ok && current != "" {
		return current
	}
	id := "msg-" + uuid.NewString()
	item["messageId"] = id
	return id
}

// messageIdentityKey 忽略身份、时间戳与工具状态，得到"同一条消息"的内容指纹。
// Go 值拷贝无法像 TS 那样把 messageId 挂在原对象上一路传递，缺失 id 的副本靠它认回原条目。
func messageIdentityKey(item map[string]any) string {
	copied := make(map[string]any, len(item))
	for key, value := range item {
		if key == "messageId" || key == "messageTimestamp" || key == "toolCallStates" {
			continue
		}
		copied[key] = value
	}
	return canonicalJSON(copied)
}

func resolveMissingMessageIDs(next, previous []map[string]any) {
	prevIDs := make([]string, len(previous))
	prevKeys := make([]string, len(previous))
	for index, item := range previous {
		prevIDs[index] = ensureMessageIDMap(item)
		prevKeys[index] = messageIdentityKey(item)
	}
	used := make([]bool, len(previous))
	for index, item := range next {
		if current, ok := item["messageId"].(string); ok && current != "" {
			continue
		}
		key := messageIdentityKey(item)
		if index < len(previous) && !used[index] && prevKeys[index] == key {
			item["messageId"] = prevIDs[index]
			used[index] = true
			continue
		}
		for candidate := range previous {
			if used[candidate] || prevKeys[candidate] != key {
				continue
			}
			item["messageId"] = prevIDs[candidate]
			used[candidate] = true
			break
		}
	}
}

func normalizeItemForPersistMap(item map[string]any) map[string]any {
	states, ok := item["toolCallStates"].([]any)
	if !ok {
		return item
	}
	changed := false
	for _, raw := range states {
		if state, ok := raw.(map[string]any); ok {
			if status, _ := state["status"].(string); status == "calling" {
				changed = true
				break
			}
		}
	}
	if !changed {
		return item
	}
	copied := cloneMap(item)
	newStates := make([]any, 0, len(states))
	for _, raw := range states {
		if state, ok := raw.(map[string]any); ok {
			if status, _ := state["status"].(string); status == "calling" {
				next := cloneMap(state)
				next["status"] = "generated"
				newStates = append(newStates, next)
				continue
			}
		}
		newStates = append(newStates, cloneValue(raw))
	}
	copied["toolCallStates"] = newStates
	return copied
}

func normalizeHistoryForPersistMaps(history []map[string]any) []map[string]any {
	result := make([]map[string]any, 0, len(history))
	for _, item := range history {
		result = append(result, normalizeItemForPersistMap(item))
	}
	return result
}

func firstUserPreviewMaps(history []map[string]any) string {
	for _, item := range history {
		if hidden, _ := item["hidden"].(bool); hidden {
			continue
		}
		message, _ := item["message"].(map[string]any)
		if message == nil || message["role"] != "user" {
			continue
		}
		text := strings.TrimSpace(mapContentText(message["content"]))
		if text != "" {
			if len(text) > 200 {
				text = text[:200]
			}
			return text
		}
	}
	return ""
}

func mapContentText(content any) string {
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
			}
		}
		return strings.Join(parts, " ")
	}
	return ""
}

func messageCountMaps(history []map[string]any) int {
	count := 0
	for _, item := range history {
		message, _ := item["message"].(map[string]any)
		if message != nil && message["role"] == "assistant" {
			count++
		}
	}
	return count
}

func isCompactionItemMap(item map[string]any) bool {
	if _, ok := item["conversationSummary"]; ok {
		return true
	}
	if checkpoint, ok := item["compactionCheckpoint"].(map[string]any); ok {
		return checkpoint["kind"] == "compact-checkpoint"
	}
	return false
}

func workspaceIdentityOf(session core.Session) string {
	// Go Session 无 workspaceIdentity 字段：从会话目录外的额外 JSON 无从读取，视为未设置。
	return ""
}

func scalarOf(session core.Session) sessionScalars {
	scalars := sessionScalars{
		title:          session.Title,
		mode:           session.Mode,
		chatModelTitle: session.ChatModelTitle,
		usage:          session.Usage,
		goal:           session.Goal,
		outputStyle:    session.OutputStyle,
		promptProfile:  session.PromptProfile,
		fullMode:       session.FullMode,
		activeTeam:     session.ActiveTeam,
	}
	if len(session.TeamModelOverrides) > 0 {
		scalars.teamModelOverrides = session.TeamModelOverrides
	}
	if len(session.TeamRuns) > 0 {
		scalars.teamRuns = session.TeamRuns
	}
	if session.PendingSubagentMessages != nil {
		scalars.pendingSubagentMessages = session.PendingSubagentMessages
		scalars.hasPendingSubagentMessages = true
	}
	if session.GoalState != nil {
		scalars.goalState = session.GoalState
		scalars.hasGoalState = true
	}
	return scalars
}

func sameScalars(a, b sessionScalars) bool {
	return deepEqualJSON(scalarsToMap(a), scalarsToMap(b))
}

func scalarsToMap(s sessionScalars) map[string]any {
	return map[string]any{
		"title":                   s.title,
		"mode":                    s.mode,
		"chatModelTitle":          s.chatModelTitle,
		"usage":                   s.usage,
		"goal":                    s.goal,
		"outputStyle":             s.outputStyle,
		"promptProfile":           s.promptProfile,
		"fullMode":                s.fullMode,
		"activeTeam":              s.activeTeam,
		"teamModelOverrides":      s.teamModelOverrides,
		"teamRuns":                s.teamRuns,
		"pendingSubagentMessages": s.pendingSubagentMessages,
		"goalState":               s.goalState,
	}
}

func applyInfo(scalars *sessionScalars, record map[string]any) {
	if value, ok := record["title"].(string); ok {
		scalars.title = value
	}
	if value, ok := record["mode"].(string); ok {
		scalars.mode = value
	}
	if raw, ok := record["chatModelTitle"]; ok && raw != nil {
		if value, ok := raw.(string); ok {
			scalars.chatModelTitle = &value
		}
	} else if _, ok := record["chatModelTitle"]; ok {
		scalars.chatModelTitle = nil
	}
	if raw, ok := record["usage"]; ok && raw != nil {
		payload, _ := json.Marshal(raw)
		var usage core.SessionUsage
		if json.Unmarshal(payload, &usage) == nil {
			scalars.usage = &usage
		}
	} else if _, ok := record["usage"]; ok {
		scalars.usage = nil
	}
	if raw, ok := record["goal"]; ok {
		if value, ok := raw.(string); ok {
			scalars.goal = value
		} else {
			scalars.goal = ""
		}
	}
	if value, ok := record["outputStyle"].(string); ok {
		scalars.outputStyle = value
	}
	if value, ok := record["promptProfile"].(string); ok {
		scalars.promptProfile = value
	}
	if value, ok := record["fullMode"].(bool); ok {
		scalars.fullMode = value
	}
	if value, ok := record["activeTeam"].(string); ok {
		scalars.activeTeam = value
	}
	if raw, ok := record["teamModelOverrides"]; ok {
		if raw == nil {
			scalars.teamModelOverrides = nil
		} else if parsed, ok := raw.(map[string]any); ok {
			overrides := map[string]string{}
			for key, value := range parsed {
				if text, ok := value.(string); ok {
					overrides[key] = text
				}
			}
			scalars.teamModelOverrides = overrides
		}
	}
	if raw, ok := record["teamRuns"]; ok {
		if raw == nil {
			scalars.teamRuns = nil
		} else {
			payload, _ := json.Marshal(raw)
			var runs []core.TeamRunRecord
			if json.Unmarshal(payload, &runs) == nil {
				scalars.teamRuns = runs
			}
		}
	}
	if raw, ok := record["pendingSubagentMessages"]; ok {
		scalars.hasPendingSubagentMessages = true
		if raw == nil {
			scalars.pendingSubagentMessages = nil
		} else if list, ok := raw.([]any); ok {
			messages := make([]string, 0, len(list))
			for _, entry := range list {
				if text, ok := entry.(string); ok {
					messages = append(messages, text)
				}
			}
			scalars.pendingSubagentMessages = messages
		}
	}
	if raw, ok := record["goalState"]; ok {
		scalars.hasGoalState = true
		if raw == nil {
			scalars.goalState = nil
		} else {
			payload, _ := json.Marshal(raw)
			var state core.SessionGoalState
			if json.Unmarshal(payload, &state) == nil {
				scalars.goalState = &state
			}
		}
	}
}

func scalarsInfoRecord(s sessionScalars, timestamp string) map[string]any {
	record := map[string]any{
		"type":           "session-info",
		"timestamp":      timestamp,
		"title":          s.title,
		"mode":           s.mode,
		"chatModelTitle": s.chatModelTitle,
		"usage":          s.usage,
		"goal":           nil,
		"outputStyle":    s.outputStyle,
		"promptProfile":  s.promptProfile,
		"fullMode":       s.fullMode,
		"activeTeam":     s.activeTeam,
	}
	if s.goal != "" {
		record["goal"] = s.goal
	}
	if s.teamModelOverrides != nil {
		record["teamModelOverrides"] = s.teamModelOverrides
	}
	if s.teamRuns != nil {
		record["teamRuns"] = s.teamRuns
	}
	record["pendingSubagentMessages"] = nil
	if s.pendingSubagentMessages != nil {
		record["pendingSubagentMessages"] = s.pendingSubagentMessages
	}
	record["goalState"] = nil
	if s.goalState != nil {
		record["goalState"] = s.goalState
	}
	return record
}

var itemDiffExcluded = map[string]bool{"messageId": true, "messageTimestamp": true, "toolCallStates": true}
var stateDiffExcluded = map[string]bool{"toolCallId": true}

func diffFields(previous, next map[string]any, excluded map[string]bool) (map[string]any, []string) {
	keys := map[string]bool{}
	for key := range previous {
		keys[key] = true
	}
	for key := range next {
		keys[key] = true
	}
	sorted := make([]string, 0, len(keys))
	for key := range keys {
		sorted = append(sorted, key)
	}
	sort.Strings(sorted)
	fields := map[string]any{}
	removed := []string{}
	for _, key := range sorted {
		if excluded[key] {
			continue
		}
		prevValue, prevOK := previous[key]
		nextValue, nextOK := next[key]
		if prevOK == nextOK && deepEqualJSON(prevValue, nextValue) {
			continue
		}
		if !nextOK || (prevOK && nextOK && nextValue == nil && prevValue == nil) {
			removed = append(removed, key)
			continue
		}
		if !nextOK {
			removed = append(removed, key)
			continue
		}
		fields[key] = nextValue
	}
	return fields, removed
}

func statesByID(states []any) (map[string]map[string]any, bool) {
	byID := map[string]map[string]any{}
	for _, raw := range states {
		state, ok := raw.(map[string]any)
		if !ok {
			return nil, false
		}
		id, _ := state["toolCallId"].(string)
		if id == "" {
			return nil, false
		}
		if _, exists := byID[id]; exists {
			return nil, false
		}
		byID[id] = state
	}
	return byID, true
}

func buildMessagePatch(previous, next map[string]any, messageID, timestamp string) map[string]any {
	fields, removedFields := diffFields(previous, next, itemDiffExcluded)
	record := map[string]any{"type": "message-patch", "messageId": messageID, "timestamp": timestamp}
	if len(fields) > 0 {
		record["fields"] = fields
	}
	if len(removedFields) > 0 {
		record["removedFields"] = removedFields
	}
	prevRaw, prevHas := previous["toolCallStates"]
	nextRaw, nextHas := next["toolCallStates"]
	prevStates, prevOK := prevRaw.([]any)
	nextStates, nextOK := nextRaw.([]any)
	if prevHas != nextHas || !deepEqualJSON(prevRaw, nextRaw) {
		var prevByID, nextByID map[string]map[string]any
		keyable := false
		if prevHas && nextHas && prevOK && nextOK {
			prevByID, keyable = statesByID(prevStates)
			if keyable {
				nextByID, keyable = statesByID(nextStates)
			}
		}
		if !keyable {
			if !nextHas {
				removed := []any{}
				if existing, ok := record["removedFields"].([]string); ok {
					for _, item := range existing {
						removed = append(removed, item)
					}
				}
				record["removedFields"] = append(removed, "toolCallStates")
			} else {
				existing := map[string]any{}
				if current, ok := record["fields"].(map[string]any); ok {
					existing = current
				}
				if nextHas {
					existing["toolCallStates"] = nextRaw
				}
				record["fields"] = existing
			}
		} else {
			added := []any{}
			for _, raw := range nextStates {
				state := raw.(map[string]any)
				id, _ := state["toolCallId"].(string)
				if _, ok := prevByID[id]; !ok {
					added = append(added, state)
				}
			}
			removedIDs := []any{}
			for _, raw := range prevStates {
				state := raw.(map[string]any)
				id, _ := state["toolCallId"].(string)
				if _, ok := nextByID[id]; !ok {
					removedIDs = append(removedIDs, id)
				}
			}
			patches := []any{}
			for _, raw := range nextStates {
				state := raw.(map[string]any)
				id, _ := state["toolCallId"].(string)
				before := prevByID[id]
				if before == nil || deepEqualJSON(before, state) {
					continue
				}
				diffFieldsValue, diffRemoved := diffFields(before, state, stateDiffExcluded)
				if len(diffFieldsValue) == 0 && len(diffRemoved) == 0 {
					continue
				}
				patch := map[string]any{"toolCallId": id, "fields": diffFieldsValue}
				if len(diffRemoved) > 0 {
					patch["removedFields"] = diffRemoved
				}
				patches = append(patches, patch)
			}
			if len(added) > 0 {
				record["toolCallStates"] = added
			}
			if len(patches) > 0 {
				record["toolCallStatePatches"] = patches
			}
			if len(removedIDs) > 0 {
				record["removedToolCallIds"] = removedIDs
			}
			replayOrder := []string{}
			for _, raw := range prevStates {
				state := raw.(map[string]any)
				id, _ := state["toolCallId"].(string)
				if _, ok := nextByID[id]; ok {
					replayOrder = append(replayOrder, id)
				}
			}
			for _, raw := range added {
				state := raw.(map[string]any)
				id, _ := state["toolCallId"].(string)
				replayOrder = append(replayOrder, id)
			}
			nextOrder := []string{}
			for _, raw := range nextStates {
				state := raw.(map[string]any)
				id, _ := state["toolCallId"].(string)
				nextOrder = append(nextOrder, id)
			}
			if strings.Join(replayOrder, "\x00") != strings.Join(nextOrder, "\x00") {
				record["toolCallStateOrder"] = nextOrder
			}
		}
	}
	changed := false
	for _, key := range []string{"fields", "removedFields", "toolCallStates", "toolCallStatePatches", "removedToolCallIds", "toolCallStateOrder"} {
		if _, ok := record[key]; ok {
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return record
}

func applyFieldEdits(target map[string]any, removedFields any, fields any) {
	if list, ok := removedFields.([]any); ok {
		for _, raw := range list {
			if key, ok := raw.(string); ok {
				delete(target, key)
			}
		}
	}
	if source, ok := fields.(map[string]any); ok {
		for key, value := range source {
			target[key] = cloneValue(value)
		}
	}
}

func applyToolCallStatePatches(states []any, patches any) []any {
	list, ok := patches.([]any)
	if !ok {
		return states
	}
	for _, raw := range list {
		patch, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		id, _ := patch["toolCallId"].(string)
		if id == "" {
			continue
		}
		for index, candidate := range states {
			state, ok := candidate.(map[string]any)
			if !ok {
				continue
			}
			if stateID, _ := state["toolCallId"].(string); stateID != id {
				continue
			}
			merged := cloneMap(state)
			applyFieldEdits(merged, patch["removedFields"], patch["fields"])
			states[index] = merged
			break
		}
	}
	return states
}

func applyToolCallStates(states []any, incoming any) []any {
	list, ok := incoming.([]any)
	if !ok {
		return states
	}
	for _, raw := range list {
		state, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		id, _ := state["toolCallId"].(string)
		if id == "" {
			continue
		}
		replaced := false
		for index, candidate := range states {
			existing, ok := candidate.(map[string]any)
			if !ok {
				continue
			}
			if existingID, _ := existing["toolCallId"].(string); existingID == id {
				states[index] = cloneMap(state)
				replaced = true
				break
			}
		}
		if !replaced {
			states = append(states, cloneMap(state))
		}
	}
	return states
}

func applyToolCallStateOrder(states []any, order any) []any {
	list, ok := order.([]any)
	if !ok {
		return states
	}
	byID := map[string]map[string]any{}
	orderKeys := []string{}
	for _, candidate := range states {
		state, ok := candidate.(map[string]any)
		if !ok {
			continue
		}
		id, _ := state["toolCallId"].(string)
		if _, exists := byID[id]; !exists {
			orderKeys = append(orderKeys, id)
		}
		byID[id] = state
	}
	ordered := []any{}
	for _, raw := range list {
		id, ok := raw.(string)
		if !ok {
			continue
		}
		if state, exists := byID[id]; exists {
			ordered = append(ordered, state)
			delete(byID, id)
		}
	}
	for _, id := range orderKeys {
		if state, exists := byID[id]; exists {
			ordered = append(ordered, state)
			delete(byID, id)
		}
	}
	return ordered
}

func applyMessagePatch(item map[string]any, record map[string]any) map[string]any {
	if legacy, ok := record["item"].(map[string]any); ok && legacy != nil {
		return cloneMap(legacy)
	}
	next := cloneMap(item)
	applyFieldEdits(next, record["removedFields"], record["fields"])
	hasStatePatch := false
	for _, key := range []string{"toolCallStates", "toolCallStatePatches", "removedToolCallIds", "toolCallStateOrder"} {
		if _, ok := record[key]; ok {
			hasStatePatch = true
		}
	}
	if !hasStatePatch {
		return next
	}
	states := []any{}
	if existing, ok := next["toolCallStates"].([]any); ok {
		for _, raw := range existing {
			states = append(states, cloneValue(raw))
		}
	}
	if removed, ok := record["removedToolCallIds"].([]any); ok {
		removedSet := map[string]bool{}
		for _, raw := range removed {
			if id, ok := raw.(string); ok {
				removedSet[id] = true
			}
		}
		filtered := []any{}
		for _, raw := range states {
			if state, ok := raw.(map[string]any); ok {
				if id, _ := state["toolCallId"].(string); removedSet[id] {
					continue
				}
			}
			filtered = append(filtered, raw)
		}
		states = filtered
	}
	states = applyToolCallStatePatches(states, record["toolCallStatePatches"])
	states = applyToolCallStates(states, record["toolCallStates"])
	states = applyToolCallStateOrder(states, record["toolCallStateOrder"])
	next["toolCallStates"] = states
	return next
}

var deferrableItemFields = map[string]bool{
	"reasoning":          true,
	"isGatheringContext": true,
	"modifiers":          true,
	"promptLogs":         true,
	"appliedRules":       true,
}
var terminalToolStatuses = map[string]bool{"done": true, "errored": true, "canceled": true}

func isDeferrableRecord(record map[string]any) bool {
	if record["type"] == "session-info" {
		return true
	}
	if record["type"] != "message-patch" {
		return false
	}
	if _, ok := record["item"]; ok {
		return false
	}
	if fields, ok := record["fields"].(map[string]any); ok {
		for key := range fields {
			if !deferrableItemFields[key] {
				return false
			}
		}
	}
	if removed, ok := record["removedFields"].([]string); ok {
		for _, key := range removed {
			if !deferrableItemFields[key] {
				return false
			}
		}
	}
	if removed, ok := record["removedFields"].([]any); ok {
		for _, raw := range removed {
			if key, ok := raw.(string); ok && !deferrableItemFields[key] {
				return false
			}
		}
	}
	if states, ok := record["toolCallStates"].([]any); ok {
		for _, raw := range states {
			state, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if output, ok := state["output"].([]any); ok && len(output) > 0 {
				return false
			}
			if status, _ := state["status"].(string); terminalToolStatuses[status] {
				return false
			}
		}
	}
	if patches, ok := record["toolCallStatePatches"].([]any); ok {
		for _, raw := range patches {
			patch, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			fields, _ := patch["fields"].(map[string]any)
			if fields != nil {
				if _, hasOutput := fields["output"]; hasOutput {
					return false
				}
				if status, ok := fields["status"].(string); ok && terminalToolStatuses[status] {
					return false
				}
			}
			if removed, ok := patch["removedFields"].([]any); ok {
				for _, item := range removed {
					if item == "output" {
						return false
					}
				}
			}
			if removed, ok := patch["removedFields"].([]string); ok {
				for _, item := range removed {
					if item == "output" {
						return false
					}
				}
			}
		}
	}
	return true
}

func isHeaderRecord(value any) bool {
	record, ok := value.(map[string]any)
	if !ok {
		return false
	}
	version, _ := record["version"].(float64)
	return record["type"] == "session" && version == 2
}

type projectionResult struct {
	header        map[string]any
	history       []map[string]any
	scalars       sessionScalars
	compactionIDs map[string]bool
	lastTimestamp string
}

func projectRecords(records []map[string]any, base *snapshotFile) (projectionResult, error) {
	var header map[string]any
	history := []map[string]any{}
	if base != nil {
		header = cloneMap(base.Header)
		history = make([]map[string]any, 0, len(base.History))
		for _, item := range base.History {
			history = append(history, cloneMap(item))
		}
	}
	byID := map[string]int{}
	compactionIDs := map[string]bool{}
	timestamps := map[string]string{}
	scalars := sessionScalars{title: config.DefaultSessionTitle}
	lastTimestamp := nowISO()
	if base != nil {
		applyInfo(&scalars, base.Info)
		if title, ok := base.Info["title"].(string); ok && title != "" {
			scalars.title = title
		} else if title, ok := base.Header["title"].(string); ok {
			scalars.title = title
		}
		if base.Timestamp != "" {
			lastTimestamp = base.Timestamp
		}
	}
	rebuildIndex := func() {
		byID = map[string]int{}
		for index, item := range history {
			byID[ensureMessageIDMap(item)] = index
		}
	}
	noteCompactions := func(items []map[string]any) {
		for _, item := range items {
			if isCompactionItemMap(item) {
				compactionIDs[ensureMessageIDMap(item)] = true
			}
		}
	}
	tree := NewSessionTreeTracker(true)
	if base != nil {
		for _, item := range base.History {
			id := ensureMessageIDMap(item)
			if stamp := messageTimestampOfMap(item); stamp != "" {
				timestamps[id] = stamp
			} else {
				timestamps[id] = base.Timestamp
			}
			if isCompactionItemMap(item) {
				compactionIDs[id] = true
			}
		}
		tree.Seed(mapsToItems(base.History), base.Timestamp)
	}
	rebuildIndex()
	for _, record := range records {
		recordType, _ := record["type"].(string)
		if recordType == "session" {
			header = record
			scalars.title, _ = record["title"].(string)
			if created, _ := record["createdAt"].(string); created != "" {
				lastTimestamp = created
			}
			continue
		}
		if stamp, _ := record["timestamp"].(string); stamp != "" {
			lastTimestamp = stamp
		}
		switch recordType {
		case "message":
			item, _ := record["item"].(map[string]any)
			if item == nil {
				continue
			}
			item = cloneMap(item)
			messageID, _ := record["messageId"].(string)
			item["messageId"] = messageID
			stamp, _ := record["timestamp"].(string)
			timestamps[messageID] = stamp
			if messageTimestampOfMap(item) == "" {
				setMessageTimestampMap(item, stamp)
			}
			history = append(history, item)
			byID[messageID] = len(history) - 1
			var parentID *string
			if parent, ok := record["parentId"].(string); ok && parent != "" {
				parentID = &parent
			}
			tree.Message(messageID, parentID, mapToItem(item), stamp)
		case "message-patch":
			messageID, _ := record["messageId"].(string)
			index, ok := byID[messageID]
			if !ok {
				continue
			}
			patched := applyMessagePatch(history[index], record)
			patched["messageId"] = messageID
			stamp, _ := record["timestamp"].(string)
			timestamps[messageID] = stamp
			if messageTimestampOfMap(patched) == "" {
				setMessageTimestampMap(patched, stamp)
			}
			history[index] = patched
			tree.Patch(messageID, mapToItem(patched))
		case "compaction":
			stamp, _ := record["timestamp"].(string)
			rawHistory, _ := record["history"].([]any)
			nextHistory := make([]map[string]any, 0, len(rawHistory))
			ids := []string{}
			for _, raw := range rawHistory {
				item, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				item = cloneMap(item)
				messageID := ensureMessageIDMap(item)
				if existing, ok := timestamps[messageID]; ok {
					setMessageTimestampMap(item, existing)
				} else {
					setMessageTimestampMap(item, stamp)
				}
				nextHistory = append(nextHistory, item)
				ids = append(ids, messageID)
			}
			history = nextHistory
			if firstKept, ok := record["firstKeptMessageId"].(string); ok {
				compactionIDs[firstKept] = true
			}
			items := mapsToItems(history)
			tree.Replace(items, stamp, ids)
			rebuildIndex()
		case "rewind":
			var messageID *string
			if value, ok := record["messageId"].(string); ok && value != "" {
				messageID = &value
			}
			tree.Rewind(messageID)
			if messageID == nil {
				history = []map[string]any{}
				byID = map[string]int{}
			} else if index, ok := byID[*messageID]; ok {
				history = history[:index+1]
				rebuildIndex()
			}
		case "snapshot":
			stamp, _ := record["timestamp"].(string)
			rawHistory, _ := record["history"].([]any)
			nextHistory := make([]map[string]any, 0, len(rawHistory))
			ids := []string{}
			for _, raw := range rawHistory {
				item, ok := raw.(map[string]any)
				if !ok {
					continue
				}
				item = cloneMap(item)
				messageID := ensureMessageIDMap(item)
				if existing, ok := timestamps[messageID]; ok {
					setMessageTimestampMap(item, existing)
				} else {
					setMessageTimestampMap(item, stamp)
				}
				nextHistory = append(nextHistory, item)
				ids = append(ids, messageID)
			}
			history = nextHistory
			noteCompactions(history)
			tree.Replace(mapsToItems(history), stamp, ids)
			rebuildIndex()
		case "checkout":
			var leafID *string
			if value, ok := record["leafId"].(string); ok && value != "" {
				leafID = &value
			}
			tree.Checkout(leafID)
			if branch, ok := record["branch"].(map[string]any); ok {
				if messageID, ok := branch["messageId"].(string); ok {
					tree.MarkBranchSummary(messageID)
				}
			}
			path, ok := tree.HistoryAt(nil)
			if !ok {
				continue
			}
			history = itemsToMaps(path)
			for index, item := range history {
				if existing := ensureMessageIDMap(item); existing == "" {
					history[index] = item
				}
			}
			noteCompactions(history)
			rebuildIndex()
		case "session-info":
			applyInfo(&scalars, record)
		}
	}
	if header == nil {
		return projectionResult{}, &SessionStoreError{Code: StoreErrCorrupt, Message: "Session transcript has no header record"}
	}
	history = normalizeHistoryForPersistMaps(history)
	return projectionResult{header: header, history: history, scalars: scalars, compactionIDs: compactionIDs, lastTimestamp: lastTimestamp}, nil
}

func applyTreeRecord(tree *SessionTreeTracker, record map[string]any) {
	recordType, _ := record["type"].(string)
	timestamp, _ := record["timestamp"].(string)
	switch recordType {
	case "message":
		item, _ := record["item"].(map[string]any)
		messageID, _ := record["messageId"].(string)
		if messageID != "" && item != nil {
			var parentID *string
			if parent, ok := record["parentId"].(string); ok && parent != "" {
				parentID = &parent
			}
			tree.Message(messageID, parentID, mapToItem(item), timestamp)
		}
	case "message-patch":
		item, _ := record["item"].(map[string]any)
		messageID, _ := record["messageId"].(string)
		if messageID != "" && item != nil {
			tree.Patch(messageID, mapToItem(item))
		}
	case "compaction", "snapshot":
		if history, ok := record["history"].([]any); ok {
			items := []map[string]any{}
			for _, raw := range history {
				if item, ok := raw.(map[string]any); ok {
					items = append(items, cloneMap(item))
				}
			}
			ids := make([]string, 0, len(items))
			for _, item := range items {
				ids = append(ids, ensureMessageIDMap(item))
			}
			tree.Replace(mapsToItems(items), timestamp, ids)
		}
	case "rewind":
		var messageID *string
		if value, ok := record["messageId"].(string); ok && value != "" {
			messageID = &value
		}
		tree.Rewind(messageID)
	case "checkout":
		var leafID *string
		if value, ok := record["leafId"].(string); ok && value != "" {
			leafID = &value
		}
		tree.Checkout(leafID)
		if branch, ok := record["branch"].(map[string]any); ok {
			if messageID, ok := branch["messageId"].(string); ok {
				tree.MarkBranchSummary(messageID)
			}
		}
	}
}

func legacyMeta(sessionID string, session core.Session, file string) SessionMeta {
	stat, err := os.Stat(file)
	size := int64(0)
	updated := nowISO()
	created := nowISO()
	if err == nil {
		size = stat.Size()
		updated = stat.ModTime().UTC().Format("2006-01-02T15:04:05.000Z")
		created = updated
	}
	title := session.Title
	if title == "" {
		title = config.DefaultSessionTitle
	}
	history := itemsToMaps(session.History)
	return SessionMeta{
		BaseSessionMetadata: core.BaseSessionMetadata{
			SessionID:          sessionID,
			Title:              title,
			DateCreated:        created,
			WorkspaceDirectory: session.WorkspaceDirectory,
			MessageCount:       messageCountMaps(history),
			ParentSessionID:    session.ParentSessionID,
			SubagentType:       session.SubagentType,
		},
		UpdatedAt:        updated,
		FirstUserMessage: firstUserPreviewMaps(history),
		Source:           SourceCLI,
		DelegationDepth:  session.DelegationDepth,
		SchemaVersion:    2,
		EntryCount:       len(history),
		SizeBytes:        size,
	}
}

func buildHistoryRecords(next []map[string]any, previous *boundSession, timestamp string) []map[string]any {
	prev := previous.history
	prevIDs := make([]string, len(prev))
	for index, item := range prev {
		prevIDs[index] = ensureMessageIDMap(item)
	}
	nextIDs := make([]string, len(next))
	for index, item := range next {
		nextIDs[index] = ensureMessageIDMap(item)
	}
	records := []map[string]any{}
	compactionIndex := -1
	for index, item := range next {
		if isCompactionItemMap(item) {
			compactionIndex = index
			break
		}
	}
	compactionChanged := false
	if compactionIndex >= 0 {
		summaryID := nextIDs[compactionIndex]
		if !previous.compactionIDs[summaryID] || summaryID != prevIDs[compactionIndex] || len(next) < len(prev) {
			compactionChanged = true
		}
	}
	if compactionChanged {
		summaryID := nextIDs[compactionIndex]
		stampMissingTimestampsMap(next, timestamp)
		history := make([]any, len(next))
		for index, item := range next {
			history[index] = item
		}
		record := map[string]any{
			"type":               "compaction",
			"timestamp":          timestamp,
			"firstKeptMessageId": summaryID,
			"history":            history,
		}
		if summary, ok := next[compactionIndex]["conversationSummary"].(string); ok && summary != "" {
			record["summary"] = summary
		}
		records = append(records, record)
		previous.compactionIDs[summaryID] = true
		return records
	}
	common := 0
	for common < len(prevIDs) && common < len(nextIDs) && prevIDs[common] == nextIDs[common] {
		common++
	}
	isPrefixExtension := common == len(prevIDs) && len(nextIDs) >= len(prevIDs)
	isSimpleRewind := common == len(nextIDs)
	if isSimpleRewind {
		for index := range nextIDs {
			if index >= len(prevIDs) || nextIDs[index] != prevIDs[index] {
				isSimpleRewind = false
				break
			}
		}
	}
	collectPatches := func(upto int) {
		for index := 0; index < upto; index++ {
			if deepEqualJSON(prev[index], next[index]) {
				continue
			}
			itemTimestamp := messageTimestampOfMap(next[index])
			if itemTimestamp == "" {
				itemTimestamp = timestamp
			}
			setMessageTimestampMap(next[index], itemTimestamp)
			if patch := buildMessagePatch(prev[index], next[index], nextIDs[index], itemTimestamp); patch != nil {
				records = append(records, patch)
			}
		}
	}
	appendMessages := func(from int) {
		for index := from; index < len(next); index++ {
			itemTimestamp := messageTimestampOfMap(next[index])
			if itemTimestamp == "" {
				itemTimestamp = timestamp
			}
			setMessageTimestampMap(next[index], itemTimestamp)
			var parentID any
			if index > 0 {
				parentID = nextIDs[index-1]
			}
			records = append(records, map[string]any{
				"type":      "message",
				"messageId": nextIDs[index],
				"parentId":  parentID,
				"timestamp": itemTimestamp,
				"item":      next[index],
			})
		}
	}
	if isPrefixExtension {
		collectPatches(common)
		appendMessages(common)
	} else if isSimpleRewind {
		collectPatches(common)
		var messageID any
		if len(nextIDs) > 0 {
			messageID = nextIDs[len(nextIDs)-1]
		}
		records = append(records, map[string]any{"type": "rewind", "timestamp": timestamp, "messageId": messageID})
	} else {
		collectPatches(common)
		var messageID any
		if common > 0 {
			messageID = nextIDs[common-1]
		}
		records = append(records, map[string]any{"type": "rewind", "timestamp": timestamp, "messageId": messageID})
		appendMessages(common)
	}
	return records
}

type snapshotFile struct {
	Version         int              `json:"version"`
	Timestamp       string           `json:"timestamp"`
	TranscriptBytes int64            `json:"transcriptBytes"`
	Generation      string           `json:"generation,omitempty"`
	Header          map[string]any   `json:"header"`
	Info            map[string]any   `json:"info"`
	History         []map[string]any `json:"history"`
}

// EnsureSessionOptions 是绑定会话的参数。
type EnsureSessionOptions struct {
	Source       SessionSource
	PersistEmpty bool
}

// SessionStore 是会话存储。
type SessionStore struct {
	writerID              string
	mu                    sync.Mutex
	bound                 map[string]*boundSession
	leases                map[string]*SessionLeaseHolder
	pendingSyncs          map[string]*pendingStateSync
	pendingMeta           map[string]*pendingMetaWrite
	lastMetaWriteAt       map[string]int64
	exitHookInstalled     bool
	legacyImportAttempted bool
}

// NewSessionStore 创建存储实例。
func NewSessionStore() *SessionStore {
	return &SessionStore{
		writerID:        fmt.Sprintf("%d-%s", os.Getpid(), shortUUID(8)),
		bound:           map[string]*boundSession{},
		leases:          map[string]*SessionLeaseHolder{},
		pendingSyncs:    map[string]*pendingStateSync{},
		pendingMeta:     map[string]*pendingMetaWrite{},
		lastMetaWriteAt: map[string]int64{},
	}
}

func shortUUID(length int) string {
	id := uuid.NewString()
	if len(id) > length {
		return id[:length]
	}
	return id
}

func maxTranscriptBytes() int64 {
	if raw := os.Getenv("TNT_SESSION_MAX_BYTES"); raw != "" {
		if parsed, err := strconv.ParseFloat(raw, 64); err == nil && parsed > 0 {
			return int64(parsed)
		}
	}
	return defaultMaxTranscriptBytes
}

func snapshotEveryRecords() int {
	if raw := os.Getenv("TNT_SESSION_SNAPSHOT_EVERY"); raw != "" {
		if parsed, err := strconv.ParseFloat(raw, 64); err == nil && parsed > 0 {
			return int(parsed)
		}
	}
	return defaultSnapshotEveryRecords
}

func (s *SessionStore) importLegacySessions() {
	if s.legacyImportAttempted {
		return
	}
	s.legacyImportAttempted = true
	if coreutil.GlobalDirOverride() != "" {
		return
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	roots := []string{}
	entries, err := os.ReadDir(home)
	if err == nil {
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), "tnt-state-backup-") {
				roots = append(roots, filepath.Join(home, entry.Name(), "sessions"))
			}
		}
	}
	for _, root := range roots {
		files, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, file := range files {
			name := file.Name()
			if !strings.HasSuffix(name, ".json") || name == "sessions.json" {
				continue
			}
			full := filepath.Join(root, name)
			data, err := os.ReadFile(full)
			if err != nil {
				continue
			}
			var parsed map[string]any
			if json.Unmarshal(data, &parsed) != nil || parsed == nil {
				continue
			}
			if _, ok := parsed["history"].([]any); !ok {
				continue
			}
			sessionID, _ := parsed["sessionId"].(string)
			if sessionID == "" {
				sessionID = strings.TrimSuffix(name, ".json")
			}
			if AssertSessionID(sessionID) != nil {
				continue
			}
			if _, err := os.Stat(GetTranscriptPath(sessionID)); err == nil {
				continue
			}
			legacy, err := s.readLegacy(sessionID, full)
			if err != nil {
				continue
			}
			s.createFromSession(legacy, SourceImport)
		}
	}
}

// EnsureSession 把新会话绑定到存储。
func (s *SessionStore) EnsureSession(session core.Session, options EnsureSessionOptions) error {
	if err := AssertSessionID(session.SessionID); err != nil {
		return err
	}
	if already := s.Load(session.SessionID); already != nil {
		return nil
	}
	source := options.Source
	if source == "" {
		source = SourceCLI
	}
	if options.PersistEmpty || len(session.History) > 0 {
		s.withWriteLease(session.SessionID, func() error {
			if _, err := os.Stat(GetTranscriptPath(session.SessionID)); err == nil {
				return nil
			}
			s.createFromSession(session, source)
			return nil
		})
		return nil
	}
	meta := s.buildMeta(session, source, nil, metaOverrides{})
	bound := normalizeHistoryForPersistMaps(itemsToMaps(session.History))
	for _, item := range bound {
		ensureMessageIDMap(item)
	}
	s.mu.Lock()
	s.bound[session.SessionID] = &boundSession{
		history:              bound,
		scalars:              scalarOf(session),
		meta:                 meta,
		origin:               "v2",
		compactionIDs:        map[string]bool{},
		recordsSinceSnapshot: 0,
	}
	s.mu.Unlock()
	return nil
}

// AcquireLease 为会话加文件租约。
func (s *SessionStore) AcquireLease(sessionID string) error {
	if err := AssertSessionID(sessionID); err != nil {
		return err
	}
	s.installExitHook()
	s.mu.Lock()
	if _, ok := s.leases[sessionID]; ok {
		s.mu.Unlock()
		return s.verifyLeaseOwnership(sessionID)
	}
	s.mu.Unlock()
	_ = EnsureSessionRoot(sessionID)
	lockPath := GetSessionLeasePath(sessionID)
	holder := &SessionLeaseHolder{PID: float64(os.Getpid()), WriterID: s.writerID, StartedAt: nowISO()}
	for attempt := 0; attempt < 3; attempt++ {
		if s.claimLeaseFile(lockPath, holder) {
			_ = os.MkdirAll(GetSessionRoot(sessionID), 0o700)
			s.mu.Lock()
			s.leases[sessionID] = holder
			s.mu.Unlock()
			return nil
		}
		observed := s.readLease(lockPath)
		if observed != nil && s.isLiveHolder(observed) {
			return &SessionLeaseError{SessionID: sessionID, Holder: observed}
		}
		if observed == nil {
			info, err := os.Stat(lockPath)
			if err != nil {
				continue
			}
			if time.Now().UnixMilli()-info.ModTime().UnixMilli() < leaseClaimGraceMs {
				return &SessionLeaseError{SessionID: sessionID}
			}
		}
		if err := s.stealStaleLease(sessionID, lockPath, observed); err != nil {
			return err
		}
	}
	return &SessionLeaseError{SessionID: sessionID, Holder: s.readLease(lockPath)}
}

func (s *SessionStore) claimLeaseFile(lockPath string, holder *SessionLeaseHolder) bool {
	staging := fmt.Sprintf("%s.claim-%s-%s", lockPath, s.writerID, shortUUID(8))
	payload, _ := json.Marshal(holder)
	defer os.Remove(staging)
	if err := os.WriteFile(staging, payload, 0o600); err != nil {
		return false
	}
	if err := os.Link(staging, lockPath); err == nil {
		return true
	} else if errors.Is(err, os.ErrExist) {
		return false
	}
	file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return false
	}
	_, writeErr := file.Write(payload)
	_ = file.Close()
	return writeErr == nil
}

func (s *SessionStore) stealStaleLease(sessionID, lockPath string, observed *SessionLeaseHolder) error {
	displaced := fmt.Sprintf("%s.stale-%s-%s", lockPath, s.writerID, shortUUID(8))
	if err := os.Rename(lockPath, displaced); err != nil {
		return nil
	}
	actual := s.readLease(displaced)
	sameClaim := false
	if actual == nil {
		sameClaim = observed == nil
	} else if observed != nil {
		sameClaim = actual.WriterID == observed.WriterID && actual.StartedAt == observed.StartedAt
	}
	if sameClaim || (actual != nil && !s.isLiveHolder(actual)) {
		_ = os.Remove(displaced)
		return nil
	}
	if err := os.Link(displaced, lockPath); err == nil {
		_ = os.Remove(displaced)
	}
	return &SessionLeaseError{SessionID: sessionID, Holder: actual}
}

func (s *SessionStore) isLiveHolder(holder *SessionLeaseHolder) bool {
	if holder.WriterID == s.writerID {
		return false
	}
	pid := int(holder.PID)
	return pid == os.Getpid() || isProcessAlive(pid)
}

func isProcessAlive(pid int) bool {
	return pid > 0 && coreutil.IsProcessAlive(pid)
}

func (s *SessionStore) verifyLeaseOwnership(sessionID string) error {
	s.mu.Lock()
	held := s.leases[sessionID]
	s.mu.Unlock()
	if held == nil {
		return nil
	}
	current := s.readLease(GetSessionLeasePath(sessionID))
	if current == nil || current.WriterID != held.WriterID {
		s.mu.Lock()
		delete(s.leases, sessionID)
		s.mu.Unlock()
		return &SessionLeaseError{SessionID: sessionID, Holder: current}
	}
	return nil
}

func (s *SessionStore) withWriteLease(sessionID string, write func() error) error {
	s.mu.Lock()
	_, leased := s.leases[sessionID]
	s.mu.Unlock()
	if leased {
		if err := s.verifyLeaseOwnership(sessionID); err != nil {
			return err
		}
		return write()
	}
	if err := s.AcquireLease(sessionID); err != nil {
		return err
	}
	defer s.releaseLeaseLock(sessionID)
	return write()
}

// ReleaseLease 释放租约（会话切换边界：先刷出延迟状态与限流 meta）。
func (s *SessionStore) ReleaseLease(sessionID string) {
	s.FlushPending(sessionID)
	s.releaseLeaseLock(sessionID)
}

func (s *SessionStore) releaseLeaseLock(sessionID string) {
	s.mu.Lock()
	holder := s.leases[sessionID]
	if holder == nil {
		s.mu.Unlock()
		return
	}
	delete(s.leases, sessionID)
	s.mu.Unlock()
	lockPath := GetSessionLeasePath(sessionID)
	current := s.readLease(lockPath)
	if current != nil && current.WriterID == holder.WriterID {
		_ = os.Remove(lockPath)
	}
}

// ReleaseAll 释放全部租约。
func (s *SessionStore) ReleaseAll() {
	s.FlushPending("")
	s.mu.Lock()
	ids := make([]string, 0, len(s.leases))
	for id := range s.leases {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	for _, id := range ids {
		s.ReleaseLease(id)
	}
}

// IsLeasedByAnotherProcess 报告会话是否被其他活进程持有。
func (s *SessionStore) IsLeasedByAnotherProcess(sessionID string) bool {
	holder := s.readLease(GetSessionLeasePath(sessionID))
	return holder != nil && s.isLiveHolder(holder)
}

// Load 加载一个会话（先刷出本进程延迟状态）。
func (s *SessionStore) Load(sessionID string) *LoadedSession {
	if err := AssertSessionID(sessionID); err != nil {
		return nil
	}
	s.FlushPending(sessionID)
	transcript := GetTranscriptPath(sessionID)
	if _, err := os.Stat(transcript); err == nil {
		loaded, err := s.loadTranscript(sessionID, transcript)
		if err != nil {
			return nil
		}
		return &loaded
	}
	legacyPath := GetLegacySessionPath(sessionID)
	if _, err := os.Stat(legacyPath); err != nil {
		return nil
	}
	session, err := s.readLegacy(sessionID, legacyPath)
	if err != nil {
		return nil
	}
	meta := legacyMeta(sessionID, session, legacyPath)
	s.mu.Lock()
	s.bound[sessionID] = &boundSession{
		history:              normalizeHistoryForPersistMaps(itemsToMaps(session.History)),
		scalars:              scalarOf(session),
		meta:                 meta,
		origin:               "legacy",
		compactionIDs:        map[string]bool{},
		recordsSinceSnapshot: 0,
	}
	s.mu.Unlock()
	return &LoadedSession{Session: session, Meta: meta, Origin: "legacy"}
}

func (s *SessionStore) replayTree(transcriptPath string, keepItems bool) *SessionTreeTracker {
	tree := NewSessionTreeTracker(keepItems)
	data, err := os.ReadFile(transcriptPath)
	if err != nil {
		return tree
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		var record map[string]any
		if json.Unmarshal([]byte(trimmed), &record) != nil {
			continue
		}
		if _, ok := record["type"].(string); ok {
			applyTreeRecord(tree, record)
		}
	}
	return tree
}

// ReadTree 把会话读成树视图。
func (s *SessionStore) ReadTree(sessionID string) *SessionTreeView {
	if err := AssertSessionID(sessionID); err != nil {
		return nil
	}
	s.FlushPending(sessionID)
	transcript := GetTranscriptPath(sessionID)
	if _, err := os.Stat(transcript); err == nil {
		view := s.replayTree(transcript, false).View()
		return &view
	}
	legacyPath := GetLegacySessionPath(sessionID)
	if _, err := os.Stat(legacyPath); err != nil {
		return nil
	}
	legacy, err := s.readLegacy(sessionID, legacyPath)
	if err != nil {
		return nil
	}
	view := legacyTree(legacy.History, nowISO()).View()
	return &view
}

func legacyTree(history []core.ChatHistoryItem, timestamp string) *SessionTreeTracker {
	tree := NewSessionTreeTracker(true)
	normalized := normalizeHistoryForPersistMaps(itemsToMaps(history))
	ids := make([]string, len(normalized))
	for index, item := range normalized {
		ids[index] = fmt.Sprintf("msg-legacy-%d", index)
		item["messageId"] = ids[index]
		setMessageTimestampMap(item, timestamp)
	}
	tree.Replace(mapsToItems(normalized), timestamp, ids)
	return tree
}

const legacyEntryPrefix = "msg-legacy-"

func migratedTarget(tree *SessionTreeTracker, leafID *string) *string {
	if leafID == nil || !strings.HasPrefix(*leafID, legacyEntryPrefix) {
		return leafID
	}
	index, err := strconv.Atoi(strings.TrimPrefix(*leafID, legacyEntryPrefix))
	if err != nil || index < 0 {
		return leafID
	}
	view := tree.View()
	if index < len(view.Nodes) {
		id := view.Nodes[index].ID
		return &id
	}
	return leafID
}

// PathTo 返回指定条目链上的历史（应用最后一次压缩）。
func (s *SessionStore) PathTo(sessionID string, entryID *string) ([]core.ChatHistoryItem, bool) {
	if err := AssertSessionID(sessionID); err != nil {
		return nil, false
	}
	s.FlushPending(sessionID)
	transcript := GetTranscriptPath(sessionID)
	if _, err := os.Stat(transcript); err == nil {
		return s.replayTree(transcript, true).HistoryAt(entryID)
	}
	legacyPath := GetLegacySessionPath(sessionID)
	if _, err := os.Stat(legacyPath); err != nil {
		return nil, false
	}
	legacy, err := s.readLegacy(sessionID, legacyPath)
	if err != nil {
		return nil, false
	}
	return legacyTree(legacy.History, nowISO()).HistoryAt(entryID)
}

// Checkout 把对话移动到会话树的另一个条目。
func (s *SessionStore) Checkout(session core.Session, options SessionCheckoutOptions) (*SessionCheckoutResult, error) {
	if err := AssertSessionID(session.SessionID); err != nil {
		return nil, err
	}
	s.FlushPending(session.SessionID)
	var result *SessionCheckoutResult
	err := s.withWriteLease(session.SessionID, func() error {
		var err error
		result, err = s.checkoutLocked(session, options)
		return err
	})
	return result, err
}

func (s *SessionStore) checkoutLocked(session core.Session, options SessionCheckoutOptions) (*SessionCheckoutResult, error) {
	s.mu.Lock()
	previous := s.bound[session.SessionID]
	s.mu.Unlock()
	notFound := &SessionStoreError{Code: StoreErrNotFound, Message: fmt.Sprintf("Session %s has no transcript to branch from", session.SessionID)}
	if previous == nil {
		return nil, notFound
	}
	if previous.origin == "legacy" {
		loaded := s.Load(session.SessionID)
		if loaded == nil {
			return nil, notFound
		}
		if loaded.Origin == "legacy" {
			s.migrateLegacy(loaded.Session, loaded.Meta)
		}
		s.mu.Lock()
		previous = s.bound[session.SessionID]
		s.mu.Unlock()
	}
	if previous == nil || previous.origin != "v2" {
		return nil, notFound
	}
	transcriptPath := GetTranscriptPath(session.SessionID)
	info, err := os.Stat(transcriptPath)
	if err != nil {
		return nil, &SessionStoreError{Code: StoreErrNotFound, Message: fmt.Sprintf("Session %s transcript is gone", session.SessionID)}
	}
	if info.Size() != previous.meta.SizeBytes {
		return nil, &SessionStoreError{Code: StoreErrConflict, Message: i18n.T("sessionCore.changedOnDisk", map[string]any{"session": session.SessionID})}
	}
	tree := s.replayTree(transcriptPath, true)
	leafID := migratedTarget(tree, options.LeafID)
	var path []core.ChatHistoryItem
	ok := true
	if leafID == nil {
		// leafId:null 是"清空可见历史"的显式请求，不是"当前位置"。
		path = []core.ChatHistoryItem{}
	} else {
		path, ok = tree.HistoryAt(leafID)
	}
	if !ok {
		label := "(empty)"
		if options.LeafID != nil {
			label = *options.LeafID
		}
		return nil, &SessionStoreError{Code: StoreErrNotFound, Message: fmt.Sprintf("Session %s has no entry %s to continue from", session.SessionID, label)}
	}
	timestamp := nowISO()
	records := []map[string]any{}
	history := make([]map[string]any, len(path))
	for index, item := range path {
		history[index] = itemToMap(item)
	}
	nextLeafID := leafID
	if options.SummaryItem != nil {
		item := itemToMap(*options.SummaryItem)
		messageID := ensureMessageIDMap(item)
		if messageTimestampOfMap(item) == "" {
			setMessageTimestampMap(item, timestamp)
		}
		records = append(records, map[string]any{
			"type":      "message",
			"messageId": messageID,
			"parentId":  nextLeafID,
			"timestamp": timestamp,
			"item":      item,
		})
		history = append(history, item)
		nextLeafID = &messageID
	}
	checkoutRecord := map[string]any{"type": "checkout", "timestamp": timestamp, "leafId": nextLeafID}
	if options.SummaryItem != nil && nextLeafID != nil {
		branch := map[string]any{"messageId": *nextLeafID, "fromLeafId": nil, "entries": 0}
		if options.SummaryOf != nil {
			branch["fromLeafId"] = options.SummaryOf.FromLeafID
			branch["entries"] = options.SummaryOf.Entries
		}
		checkoutRecord["branch"] = branch
	}
	records = append(records, checkoutRecord)
	if err := s.appendRecords(session.SessionID, records); err != nil {
		return nil, err
	}
	next := normalizeHistoryForPersistMaps(history)
	scalars := scalarOf(session)
	updatedSession := session
	updatedSession.History = mapsToItems(next)
	meta := s.buildMeta(updatedSession, previous.meta.Source, &previous.meta, metaOverrides{})
	compactionIDs := map[string]bool{}
	for _, item := range next {
		if isCompactionItemMap(item) {
			compactionIDs[ensureMessageIDMap(item)] = true
		}
	}
	s.mu.Lock()
	s.bound[session.SessionID] = &boundSession{
		history:              next,
		scalars:              scalars,
		meta:                 meta,
		origin:               "v2",
		compactionIDs:        compactionIDs,
		recordsSinceSnapshot: previous.recordsSinceSnapshot + len(records),
	}
	s.mu.Unlock()
	s.writeMeta(session.SessionID, meta)
	return &SessionCheckoutResult{History: mapValues(history), LeafID: nextLeafID}, nil
}

func mapValues(history []map[string]any) []core.ChatHistoryItem {
	items := make([]core.ChatHistoryItem, 0, len(history))
	for _, item := range history {
		items = append(items, mapToItem(item))
	}
	return items
}

// Sync 持久化一个活动会话；租约冲突、过期快照与超限都会作为错误返回给调用方。
func (s *SessionStore) Sync(session core.Session) error {
	return s.syncInternal(session, false)
}

// FlushPending 立即写出指定会话（空串表示全部）的延迟状态与限流 meta。
func (s *SessionStore) FlushPending(sessionID string) {
	ids := []string{}
	if sessionID == "" {
		s.mu.Lock()
		seen := map[string]bool{}
		for id := range s.pendingSyncs {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
		for id := range s.pendingMeta {
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
		s.mu.Unlock()
	} else {
		ids = []string{sessionID}
	}
	for _, id := range ids {
		s.mu.Lock()
		pending := s.pendingSyncs[id]
		s.mu.Unlock()
		if pending != nil {
			if _, err := os.Stat(GetTranscriptPath(id)); err != nil {
				// transcript 已被删：延迟快照复活它会撤销删除。
				s.discardPending(id)
				continue
			}
			if err := s.syncInternal(pending.session, true); err != nil {
				coreutil.Logger.Warn("Could not flush deferred session state", map[string]any{"sessionId": id, "error": err.Error()})
			}
		}
		s.flushMeta(id)
	}
}

func (s *SessionStore) syncInternal(session core.Session, force bool) error {
	if err := AssertSessionID(session.SessionID); err != nil {
		return err
	}
	return s.withWriteLease(session.SessionID, func() error {
		return s.syncLocked(session, force)
	})
}

func (s *SessionStore) syncLocked(session core.Session, force bool) error {
	s.mu.Lock()
	previous := s.bound[session.SessionID]
	s.mu.Unlock()
	if previous == nil {
		loaded := s.Load(session.SessionID)
		if loaded == nil {
			s.createFromSession(session, SourceCLI)
			return nil
		}
		if loaded.Origin == "legacy" {
			s.migrateLegacy(session, loaded.Meta)
			return nil
		}
		return s.syncInternal(session, force)
	}
	if previous.origin == "legacy" {
		if _, err := os.Stat(GetTranscriptPath(session.SessionID)); err == nil {
			return &SessionStoreError{Code: StoreErrConflict, Message: fmt.Sprintf("Session %s was already migrated by another writer", session.SessionID)}
		}
		s.migrateLegacy(session, previous.meta)
		return nil
	}
	transcriptPath := GetTranscriptPath(session.SessionID)
	if info, err := os.Stat(transcriptPath); err == nil && info.Size() != previous.meta.SizeBytes {
		return &SessionStoreError{Code: StoreErrConflict, Message: i18n.T("sessionCore.changedOnDisk", map[string]any{"session": session.SessionID})}
	}
	if _, err := os.Stat(transcriptPath); err != nil {
		s.createFromSession(session, previous.meta.Source)
		return nil
	}
	timestamp := nowISO()
	live := itemsToMaps(session.History)
	resolveMissingMessageIDs(live, previous.history)
	for _, item := range live {
		ensureMessageIDMap(item)
	}
	stampMissingTimestampsMap(live, timestamp)
	next := normalizeHistoryForPersistMaps(live)
	previousCopy := *previous
	records := buildHistoryRecords(next, &previousCopy, timestamp)
	scalars := scalarOf(session)
	if !sameScalars(previous.scalars, scalars) {
		records = append(records, scalarsInfoRecord(scalars, timestamp))
	}
	if len(records) == 0 {
		s.discardPendingSync(session.SessionID)
		return nil
	}
	if !force {
		allDeferrable := true
		for _, record := range records {
			if !isDeferrableRecord(record) {
				allDeferrable = false
				break
			}
		}
		if allDeferrable {
			s.deferSync(session)
			return nil
		}
	}
	compacted := false
	for _, record := range records {
		if record["type"] == "compaction" {
			compacted = true
			break
		}
	}
	if compacted {
		// 压缩落盘即原子重写：只留最新 checkpoint + 摘要 + 尾部保留轮次，旧内容进归档。
		if err := s.compactTranscript(session, next, scalars, timestamp); err != nil {
			return err
		}
		s.discardPendingSync(session.SessionID)
		meta := s.buildMeta(session, previous.meta.Source, &previous.meta, metaOverrides{})
		compactionIDs := map[string]bool{}
		for _, item := range next {
			if isCompactionItemMap(item) {
				compactionIDs[ensureMessageIDMap(item)] = true
			}
		}
		s.mu.Lock()
		s.bound[session.SessionID] = &boundSession{
			history:              next,
			scalars:              scalars,
			meta:                 meta,
			origin:               "v2",
			compactionIDs:        compactionIDs,
			recordsSinceSnapshot: 0,
		}
		s.mu.Unlock()
		s.scheduleMetaWrite(session.SessionID, meta)
		return nil
	}
	if err := s.appendRecords(session.SessionID, records); err != nil {
		return err
	}
	s.discardPendingSync(session.SessionID)
	projection, err := s.maintainProjection(session, next, scalars, timestamp, previous.recordsSinceSnapshot+len(records))
	if err != nil {
		return err
	}
	meta := s.buildMeta(session, previous.meta.Source, &previous.meta, metaOverrides{})
	s.mu.Lock()
	s.bound[session.SessionID] = &boundSession{
		history:              next,
		scalars:              scalars,
		meta:                 meta,
		origin:               "v2",
		compactionIDs:        previous.compactionIDs,
		recordsSinceSnapshot: projection.recordsSinceSnapshot,
	}
	s.mu.Unlock()
	s.scheduleMetaWrite(session.SessionID, meta)
	if projection.tooLarge {
		return &SessionStoreError{Code: StoreErrTooLarge, Message: i18n.T("sessionCore.sessionTooLarge", map[string]any{"session": session.SessionID, "size": projection.sizeBytes, "limit": maxTranscriptBytes()})}
	}
	return nil
}

type projectionState struct {
	recordsSinceSnapshot int
	sizeBytes            int64
	tooLarge             bool
}

func (s *SessionStore) maintainProjection(session core.Session, history []map[string]any, scalars sessionScalars, timestamp string, pendingRecords int) (projectionState, error) {
	transcriptPath := GetTranscriptPath(session.SessionID)
	info, err := os.Stat(transcriptPath)
	if err != nil {
		return projectionState{}, err
	}
	sizeBytes := info.Size()
	if sizeBytes > maxTranscriptBytes() {
		if err := s.compactTranscript(session, history, scalars, timestamp); err != nil {
			return projectionState{}, err
		}
		compacted, err := os.Stat(transcriptPath)
		if err != nil {
			return projectionState{}, err
		}
		return projectionState{recordsSinceSnapshot: 0, sizeBytes: compacted.Size(), tooLarge: compacted.Size() > maxTranscriptBytes()}, nil
	}
	if pendingRecords >= snapshotEveryRecords() {
		if err := s.writeSnapshot(session, history, scalars, timestamp); err == nil {
			return projectionState{recordsSinceSnapshot: 0, sizeBytes: sizeBytes}, nil
		} else {
			// 日志是事实来源；投影失败只让下次加载慢一些。
			coreutil.Logger.Warn("Could not write the session snapshot", map[string]any{"sessionId": session.SessionID, "error": err.Error()})
		}
	}
	return projectionState{recordsSinceSnapshot: pendingRecords, sizeBytes: sizeBytes}, nil
}

func (s *SessionStore) infoFields(sessionID string, scalars sessionScalars) map[string]any {
	previousMeta := s.readMeta(sessionID)
	title := scalars.title
	if title == "" && previousMeta != nil {
		title = previousMeta.Title
	}
	record := map[string]any{
		"title":                   title,
		"mode":                    scalars.mode,
		"chatModelTitle":          scalars.chatModelTitle,
		"usage":                   scalars.usage,
		"goal":                    nil,
		"outputStyle":             scalars.outputStyle,
		"promptProfile":           scalars.promptProfile,
		"fullMode":                scalars.fullMode,
		"activeTeam":              scalars.activeTeam,
		"pendingSubagentMessages": nil,
		"goalState":               nil,
	}
	if scalars.goal != "" {
		record["goal"] = scalars.goal
	}
	if scalars.teamModelOverrides != nil {
		record["teamModelOverrides"] = scalars.teamModelOverrides
	}
	if scalars.teamRuns != nil {
		record["teamRuns"] = scalars.teamRuns
	}
	if scalars.pendingSubagentMessages != nil {
		record["pendingSubagentMessages"] = scalars.pendingSubagentMessages
	}
	if scalars.goalState != nil {
		record["goalState"] = scalars.goalState
	}
	return record
}

func (s *SessionStore) writeSnapshot(session core.Session, history []map[string]any, scalars sessionScalars, timestamp string) error {
	transcriptPath := GetTranscriptPath(session.SessionID)
	info, err := os.Stat(transcriptPath)
	if err != nil {
		return err
	}
	header := s.headerFromDisk(session, scalars)
	snapshot := snapshotFile{
		Version:         1,
		Timestamp:       timestamp,
		TranscriptBytes: info.Size(),
		Header:          header,
		Info:            s.infoFields(session.SessionID, scalars),
		History:         history,
	}
	if generation, ok := header["generation"].(string); ok {
		snapshot.Generation = generation
	}
	payload, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	return coreutil.WriteFileAtomically(GetSessionSnapshotPath(session.SessionID), string(payload))
}

func (s *SessionStore) headerFromDisk(session core.Session, scalars sessionScalars) map[string]any {
	if header, ok := s.readFirstHeader(GetTranscriptPath(session.SessionID)); ok {
		return header
	}
	header := map[string]any{
		"type":            "session",
		"version":         2,
		"sessionId":       session.SessionID,
		"createdAt":       nowISO(),
		"cwd":             session.WorkspaceDirectory,
		"title":           scalars.title,
		"source":          "cli",
		"parentSessionId": session.ParentSessionID,
		"subagentType":    session.SubagentType,
		"delegationDepth": session.DelegationDepth,
	}
	if identity := workspaceIdentityOf(session); identity != "" {
		header["workspaceIdentity"] = identity
	}
	return header
}

func (s *SessionStore) readFirstHeader(transcriptPath string) (map[string]any, bool) {
	file, err := os.Open(transcriptPath)
	if err != nil {
		return nil, false
	}
	defer file.Close()
	buffer := make([]byte, 64*1024)
	n, _ := file.Read(buffer)
	firstLine := strings.Split(strings.ReplaceAll(string(buffer[:n]), "\r\n", "\n"), "\n")[0]
	firstLine = strings.TrimSpace(firstLine)
	if firstLine == "" {
		return nil, false
	}
	var header map[string]any
	if json.Unmarshal([]byte(firstLine), &header) != nil {
		return nil, false
	}
	if !isHeaderRecord(header) {
		return nil, false
	}
	return header, true
}

const maxTranscriptArchives = 2

// archiveTranscript 把旧 transcript 压缩归档，只保留最近 maxTranscriptArchives 份；
// 归档失败只告警，不阻断主文件重写。
func (s *SessionStore) archiveTranscript(sessionID, transcriptPath string) {
	data, err := os.ReadFile(transcriptPath)
	if err != nil || len(data) == 0 {
		return
	}
	var buffer bytes.Buffer
	writer := gzip.NewWriter(&buffer)
	if _, err := writer.Write(data); err != nil {
		coreutil.Logger.Warn("Could not gzip the session archive", map[string]any{"sessionId": sessionID, "error": err.Error()})
		return
	}
	if err := writer.Close(); err != nil {
		coreutil.Logger.Warn("Could not gzip the session archive", map[string]any{"sessionId": sessionID, "error": err.Error()})
		return
	}
	stamp := time.Now().UTC().Format("20060102T150405.000000000")
	archivePath := GetSessionArchivePath(sessionID, stamp)
	if err := coreutil.WriteFileAtomically(archivePath, buffer.String()); err != nil {
		coreutil.Logger.Warn("Could not write the session archive", map[string]any{"sessionId": sessionID, "error": err.Error()})
		return
	}
	chmodFile(archivePath)
	entries, err := os.ReadDir(GetSessionRoot(sessionID))
	if err != nil {
		return
	}
	archives := []string{}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() && strings.HasPrefix(name, "session.") && strings.HasSuffix(name, ".archive.jsonl.gz") {
			archives = append(archives, name)
		}
	}
	sort.Strings(archives)
	for len(archives) > maxTranscriptArchives {
		_ = os.Remove(filepath.Join(GetSessionRoot(sessionID), archives[0]))
		archives = archives[1:]
	}
}

func (s *SessionStore) compactTranscript(session core.Session, history []map[string]any, scalars sessionScalars, timestamp string) error {
	transcriptPath := GetTranscriptPath(session.SessionID)
	s.archiveTranscript(session.SessionID, transcriptPath)
	header := s.headerFromDisk(session, scalars)
	header["generation"] = uuid.NewString()
	historyAny := make([]any, len(history))
	for index, item := range history {
		historyAny[index] = item
	}
	records := []map[string]any{
		header,
		{"type": "snapshot", "timestamp": timestamp, "history": historyAny},
		s.infoFieldsWithTimestamp(session.SessionID, scalars, timestamp),
	}
	_ = os.Remove(GetSessionSnapshotPath(session.SessionID))
	lines := make([]string, 0, len(records))
	for _, record := range records {
		payload, _ := json.Marshal(record)
		lines = append(lines, string(payload))
	}
	return coreutil.WriteFileAtomically(transcriptPath, strings.Join(lines, "\n")+"\n")
}

func (s *SessionStore) infoFieldsWithTimestamp(sessionID string, scalars sessionScalars, timestamp string) map[string]any {
	info := s.infoFields(sessionID, scalars)
	info["type"] = "session-info"
	info["timestamp"] = timestamp
	return info
}

func (s *SessionStore) deferSync(session core.Session) {
	s.installExitHook()
	s.mu.Lock()
	existing := s.pendingSyncs[session.SessionID]
	if existing != nil && existing.timer != nil {
		existing.timer.Stop()
	}
	now := time.Now().UnixMilli()
	firstDeferredAt := now
	if existing != nil {
		firstDeferredAt = existing.firstDeferredAt
	}
	delay := minInt64(StateSyncDebounceMs, maxInt64(0, firstDeferredAt+StateSyncMaxWaitMs-now))
	pending := &pendingStateSync{session: session, firstDeferredAt: firstDeferredAt}
	pending.timer = time.AfterFunc(time.Duration(delay)*time.Millisecond, func() {
		s.FlushPending(session.SessionID)
	})
	s.pendingSyncs[session.SessionID] = pending
	s.mu.Unlock()
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}
func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func (s *SessionStore) discardPendingSync(sessionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if pending := s.pendingSyncs[sessionID]; pending != nil && pending.timer != nil {
		pending.timer.Stop()
	}
	delete(s.pendingSyncs, sessionID)
}

func (s *SessionStore) discardPending(sessionID string) {
	s.discardPendingSync(sessionID)
	s.mu.Lock()
	if pending := s.pendingMeta[sessionID]; pending != nil && pending.timer != nil {
		pending.timer.Stop()
	}
	delete(s.pendingMeta, sessionID)
	s.mu.Unlock()
}

func (s *SessionStore) scheduleMetaWrite(sessionID string, meta SessionMeta) {
	now := time.Now().UnixMilli()
	s.mu.Lock()
	last := s.lastMetaWriteAt[sessionID]
	s.mu.Unlock()
	if now-last >= MetaWriteThrottleMs {
		s.writeMeta(sessionID, meta)
		return
	}
	s.installExitHook()
	s.mu.Lock()
	if existing := s.pendingMeta[sessionID]; existing != nil && existing.timer != nil {
		existing.timer.Stop()
	}
	pending := &pendingMetaWrite{meta: meta}
	pending.timer = time.AfterFunc(time.Duration(MetaWriteThrottleMs-(now-last))*time.Millisecond, func() {
		s.flushMeta(sessionID)
	})
	s.pendingMeta[sessionID] = pending
	s.mu.Unlock()
}

func (s *SessionStore) flushMeta(sessionID string) {
	s.mu.Lock()
	pending := s.pendingMeta[sessionID]
	s.mu.Unlock()
	if pending == nil {
		return
	}
	if _, err := os.Stat(GetTranscriptPath(sessionID)); err != nil {
		s.discardPending(sessionID)
		return
	}
	if err := s.writeMeta(sessionID, pending.meta); err != nil {
		coreutil.Logger.Warn("Could not flush session metadata", map[string]any{"sessionId": sessionID, "error": err.Error()})
	}
}

// List 列出会话元数据。
func (s *SessionStore) List(options SessionStoreListOptions) []SessionMeta {
	s.FlushPending("")
	s.mu.Lock()
	s.importLegacySessions()
	s.mu.Unlock()
	sessions := map[string]SessionMeta{}
	root := GetSessionDir()
	var targetCwd *string
	if options.Cwd != nil {
		value := strings.ToLower(coreutil.CanonicalPath(*options.Cwd))
		targetCwd = &value
	}
	entries, err := os.ReadDir(root)
	if err == nil {
		for _, entry := range entries {
			if !entry.IsDir() || entry.Name() == "tool-results" {
				continue
			}
			dirPath, err := utils.ResolveWithin(root, entry.Name())
			if err != nil {
				continue
			}
			transcriptPath, err := utils.ResolveWithin(dirPath, "session.jsonl")
			if err != nil {
				continue
			}
			metaPath, err := utils.ResolveWithin(dirPath, "meta.json")
			if err != nil {
				continue
			}
			if _, err := os.Stat(metaPath); err != nil {
				if rebuilt := s.refreshMetaFromTranscript(transcriptPath); rebuilt != nil {
					sessions[rebuilt.SessionID] = *rebuilt
				}
				continue
			}
			data, err := os.ReadFile(metaPath)
			if err != nil {
				continue
			}
			var meta SessionMeta
			if json.Unmarshal(data, &meta) != nil {
				coreutil.Logger.Warn("Skipping unreadable session metadata", map[string]any{"path": metaPath})
				continue
			}
			if meta.SessionID == "" {
				continue
			}
			if info, err := os.Stat(transcriptPath); err == nil {
				metaTime, parseErr := time.Parse(time.RFC3339Nano, meta.UpdatedAt)
				if parseErr != nil || info.ModTime().UnixMilli() > metaTime.UnixMilli()+1000 {
					if rebuilt := s.refreshMetaFromTranscript(transcriptPath); rebuilt != nil {
						sessions[rebuilt.SessionID] = *rebuilt
						continue
					}
				}
			}
			sessions[meta.SessionID] = meta
		}
	}
	legacyList := GetLegacySessionsListPath()
	if data, err := os.ReadFile(legacyList); err == nil {
		var rows []map[string]any
		if json.Unmarshal(data, &rows) == nil {
			for _, row := range rows {
				sessionID, _ := row["sessionId"].(string)
				if sessionID == "" {
					continue
				}
				if _, exists := sessions[sessionID]; exists {
					continue
				}
				legacyPath := GetLegacySessionPath(sessionID)
				if _, err := os.Stat(legacyPath); err != nil {
					continue
				}
				legacy, err := s.readLegacy(sessionID, legacyPath)
				if err != nil {
					continue
				}
				sessions[sessionID] = legacyMeta(sessionID, legacy, legacyPath)
			}
		}
	}
	filtered := make([]SessionMeta, 0, len(sessions))
	for _, meta := range sessions {
		if !options.IncludeArchived && meta.Archived {
			continue
		}
		if !options.IncludeSubagents && meta.ParentSessionID != "" {
			continue
		}
		if options.ParentSessionID != nil && meta.ParentSessionID != *options.ParentSessionID {
			continue
		}
		if !options.IncludeEmpty && meta.EntryCount == 0 {
			continue
		}
		if options.ExcludeLeased && s.IsLeasedByAnotherProcess(meta.SessionID) {
			continue
		}
		if targetCwd != nil {
			cwd := ""
			if meta.WorkspaceDirectory != "" {
				cwd = strings.ToLower(coreutil.CanonicalPath(meta.WorkspaceDirectory))
			}
			if cwd == "" || cwd != *targetCwd {
				continue
			}
		}
		filtered = append(filtered, meta)
	}
	sort.SliceStable(filtered, func(left, right int) bool {
		return parseTimeOrZero(filtered[left]) > parseTimeOrZero(filtered[right])
	})
	if options.Offset > 0 {
		if options.Offset >= len(filtered) {
			filtered = nil
		} else {
			filtered = filtered[options.Offset:]
		}
	}
	if options.Limit > 0 && options.Limit < len(filtered) {
		filtered = filtered[:options.Limit]
	}
	return filtered
}

func parseTimeOrZero(meta SessionMeta) int64 {
	stamp := meta.UpdatedAt
	if stamp == "" {
		stamp = meta.DateCreated
	}
	parsed, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		if ms, convErr := strconv.ParseInt(stamp, 10, 64); convErr == nil {
			return ms
		}
		return 0
	}
	return parsed.UnixMilli()
}

// GetMeta 返回一个会话的元数据。
func (s *SessionStore) GetMeta(sessionID string) *SessionMeta {
	s.FlushPending(sessionID)
	metaPath := GetSessionMetaPath(sessionID)
	if data, err := os.ReadFile(metaPath); err == nil {
		var meta SessionMeta
		if json.Unmarshal(data, &meta) == nil {
			return &meta
		}
	}
	loaded := s.Load(sessionID)
	if loaded == nil {
		return nil
	}
	meta := loaded.Meta
	return &meta
}

// SetArchived 标记归档（不删除）。
func (s *SessionStore) SetArchived(sessionID string, archived bool) bool {
	meta := s.GetMeta(sessionID)
	if meta == nil {
		return false
	}
	if s.IsLeasedByAnotherProcess(sessionID) {
		return false
	}
	ok := false
	_ = s.withWriteLease(sessionID, func() error {
		next := *meta
		next.Archived = archived
		if err := s.writeMeta(sessionID, next); err != nil {
			return err
		}
		s.mu.Lock()
		if bound, ok := s.bound[sessionID]; ok {
			bound.meta = next
		}
		s.mu.Unlock()
		ok = true
		return nil
	})
	return ok
}

// Delete 删除会话（移入回收站）。
func (s *SessionStore) Delete(sessionID string, force bool) {
	_ = AssertSessionID(sessionID)
	if !force {
		_ = s.withWriteLease(sessionID, func() error {
			s.deleteLocked(sessionID)
			return nil
		})
		s.ReleaseLease(sessionID)
		return
	}
	s.deleteLocked(sessionID)
	s.ReleaseLease(sessionID)
}

func (s *SessionStore) deleteLocked(sessionID string) {
	s.discardPending(sessionID)
	s.moveToTrash(sessionID)
	legacyPath := GetLegacySessionPath(sessionID)
	for _, file := range []string{legacyPath, legacyPath + ".legacy"} {
		s.moveToTrashPath(file)
	}
	for _, kind := range []string{"tool-results", "cache-breaks", "block-overflow"} {
		s.moveToTrashPath(GetLegacySessionScopedDir(kind, sessionID))
	}
	s.removeLegacyIndexRow(sessionID)
	s.mu.Lock()
	delete(s.bound, sessionID)
	s.mu.Unlock()
}

func trashTimestampName() string {
	stamp := strings.ReplaceAll(nowISO(), ":", "-")
	return strings.ReplaceAll(stamp, ".", "-")
}

func (s *SessionStore) moveToTrash(sessionID string) {
	root := GetSessionRoot(sessionID)
	if _, err := os.Lstat(root); err != nil {
		return
	}
	name, _ := FsSessionName(sessionID)
	stamped := trashTimestampName() + "-" + name
	destination, err := utils.ResolveWithin(GetSessionsTrashDir(), stamped)
	if err == nil {
		err = os.Rename(root, destination)
	}
	if err != nil {
		_ = os.RemoveAll(root)
	}
	s.pruneTrash()
}

func (s *SessionStore) moveToTrashPath(pathName string) {
	if _, err := os.Lstat(pathName); err != nil {
		return
	}
	stamped := trashTimestampName() + "-" + filepath.Base(pathName)
	destination, err := utils.ResolveWithin(GetSessionsTrashDir(), stamped)
	if err == nil {
		err = os.Rename(pathName, destination)
	}
	if err != nil {
		_ = os.RemoveAll(pathName)
	}
}

func (s *SessionStore) pruneTrash() {
	trashDir := GetSessionsTrashDir()
	entries, err := os.ReadDir(trashDir)
	if err != nil {
		return
	}
	type trashed struct {
		full string
		time int64
	}
	dirs := []trashed{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		full, err := utils.ResolveWithin(trashDir, entry.Name())
		if err != nil {
			continue
		}
		info, err := os.Stat(full)
		if err != nil {
			continue
		}
		dirs = append(dirs, trashed{full: full, time: info.ModTime().UnixMilli()})
	}
	sort.SliceStable(dirs, func(left, right int) bool { return dirs[left].time > dirs[right].time })
	for index, entry := range dirs {
		if index >= trashKeepCount {
			_ = os.RemoveAll(entry.full)
		}
	}
}

// PruneSubagentSessions 按保留界裁剪已完成的子会话（最旧优先）。
func (s *SessionStore) PruneSubagentSessions(options SubagentRetentionOptions) (SubagentRetentionResult, error) {
	retentionDays := float64(DefaultSubagentRetentionDays)
	if options.RetentionDays != nil {
		retentionDays = *options.RetentionDays
	}
	maxTotalBytes := float64(DefaultSubagentRetentionMaxBytes)
	if options.MaxTotalBytes != nil {
		maxTotalBytes = *options.MaxTotalBytes
	}
	if math.IsNaN(retentionDays) || math.IsInf(retentionDays, 0) || retentionDays < 0 {
		return SubagentRetentionResult{}, errors.New("retentionDays must be a non-negative number.")
	}
	if math.IsNaN(maxTotalBytes) || math.IsInf(maxTotalBytes, 0) || maxTotalBytes < 0 {
		return SubagentRetentionResult{}, errors.New("maxTotalBytes must be a non-negative number.")
	}
	now := options.Now
	if now == 0 {
		now = time.Now().UnixMilli()
	}
	maxAgeMs := int64(retentionDays * 24 * 60 * 60 * 1000)
	active := map[string]bool{}
	for _, id := range options.ActiveSessionIDs {
		active[id] = true
	}
	listed := s.List(SessionStoreListOptions{IncludeSubagents: true, IncludeEmpty: true, IncludeArchived: true})
	type childInfo struct {
		sessionID   string
		updatedAtMs int64
		hasTime     bool
		sizeBytes   int64
	}
	children := []childInfo{}
	for _, meta := range listed {
		if meta.ParentSessionID == "" {
			continue
		}
		info := childInfo{sessionID: meta.SessionID, sizeBytes: meta.SizeBytes}
		stamp := meta.UpdatedAt
		if stamp == "" {
			stamp = meta.DateCreated
		}
		if parsed, err := time.Parse(time.RFC3339Nano, stamp); err == nil {
			info.updatedAtMs = parsed.UnixMilli()
			info.hasTime = true
		} else if ms, err := strconv.ParseInt(stamp, 10, 64); err == nil {
			info.updatedAtMs = ms
			info.hasTime = true
		}
		if info.sizeBytes <= 0 {
			info.sizeBytes = 0
		}
		children = append(children, info)
	}
	sort.SliceStable(children, func(left, right int) bool {
		leftTime := int64(0)
		if children[left].hasTime {
			leftTime = children[left].updatedAtMs
		}
		rightTime := int64(0)
		if children[right].hasTime {
			rightTime = children[right].updatedAtMs
		}
		if leftTime != rightTime {
			return leftTime < rightTime
		}
		return children[left].sessionID < children[right].sessionID
	})
	var remainingBytes int64
	for _, child := range children {
		remainingBytes += child.sizeBytes
	}
	pruned := []string{}
	for _, child := range children {
		expired := child.hasTime && now-child.updatedAtMs > maxAgeMs
		if !expired && remainingBytes <= int64(maxTotalBytes) {
			continue
		}
		if active[child.sessionID] || s.isLeasedLocally(child.sessionID) || s.IsLeasedByAnotherProcess(child.sessionID) {
			continue
		}
		if !options.DryRun {
			func() {
				defer func() {
					if recover() != nil {
						coreutil.Logger.Warn("Could not prune subagent session", map[string]any{"sessionId": child.sessionID})
					}
				}()
				s.Delete(child.sessionID, false)
			}()
		}
		pruned = append(pruned, child.sessionID)
		remainingBytes -= child.sizeBytes
	}
	return SubagentRetentionResult{PrunedSessionIDs: pruned, Scanned: len(children), RemainingBytes: remainingBytes}, nil
}

func (s *SessionStore) isLeasedLocally(sessionID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.leases[sessionID]
	return ok
}

// ClearAll 清空本进程状态并删除会话目录内容。
func (s *SessionStore) ClearAll() {
	s.mu.Lock()
	ids := []string{}
	for id := range s.pendingSyncs {
		ids = append(ids, id)
	}
	for id := range s.pendingMeta {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	for _, id := range ids {
		s.discardPending(id)
	}
	s.mu.Lock()
	s.lastMetaWriteAt = map[string]int64{}
	s.mu.Unlock()
	s.ReleaseAll()
	s.mu.Lock()
	s.bound = map[string]*boundSession{}
	s.mu.Unlock()
	_ = os.RemoveAll(GetSessionDir())
	_ = os.MkdirAll(GetSessionDir(), 0o700)
}

func (s *SessionStore) refreshMetaFromTranscript(transcriptPath string) *SessionMeta {
	if _, err := os.Stat(transcriptPath); err != nil {
		return nil
	}
	data, err := os.ReadFile(transcriptPath)
	if err != nil {
		return nil
	}
	firstLine := strings.TrimSpace(strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")[0])
	if firstLine == "" {
		return nil
	}
	var header map[string]any
	if json.Unmarshal([]byte(firstLine), &header) != nil || !isHeaderRecord(header) {
		return nil
	}
	sessionID, _ := header["sessionId"].(string)
	loaded, err := s.loadTranscript(sessionID, transcriptPath)
	if err != nil {
		return nil
	}
	info, err := os.Stat(transcriptPath)
	if err != nil {
		return nil
	}
	meta := loaded.Meta
	meta.UpdatedAt = info.ModTime().UTC().Format("2006-01-02T15:04:05.000Z")
	meta.SizeBytes = info.Size()
	s.writeMeta(sessionID, meta)
	return &meta
}

func (s *SessionStore) readTranscriptGeneration(transcriptPath string) string {
	header, ok := s.readFirstHeader(transcriptPath)
	if !ok {
		return ""
	}
	generation, _ := header["generation"].(string)
	return generation
}

func (s *SessionStore) readSnapshotFile(sessionID, transcriptPath string, transcriptSize int64) *snapshotFile {
	snapshotPath := GetSessionSnapshotPath(sessionID)
	data, err := os.ReadFile(snapshotPath)
	if err != nil {
		return nil
	}
	var parsed snapshotFile
	if json.Unmarshal(data, &parsed) != nil {
		return nil
	}
	if parsed.Version != 1 || parsed.Timestamp == "" || parsed.TranscriptBytes < 0 || parsed.TranscriptBytes > transcriptSize ||
		parsed.History == nil || parsed.Info == nil || parsed.Header == nil || !isHeaderRecord(parsed.Header) {
		return nil
	}
	if headerSessionID, _ := parsed.Header["sessionId"].(string); headerSessionID != sessionID {
		return nil
	}
	if parsed.Generation != s.readTranscriptGeneration(transcriptPath) {
		return nil
	}
	return &parsed
}

func (s *SessionStore) readTranscriptTail(transcriptPath string, offset int64) string {
	file, err := os.Open(transcriptPath)
	if err != nil {
		return ""
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || offset >= info.Size() {
		return ""
	}
	buffer := make([]byte, info.Size()-offset)
	if _, err := file.ReadAt(buffer, offset); err != nil {
		return ""
	}
	return string(buffer)
}

func (s *SessionStore) loadTranscript(sessionID, transcriptPath string) (LoadedSession, error) {
	info, err := os.Stat(transcriptPath)
	if err != nil {
		return LoadedSession{}, err
	}
	transcriptSize := info.Size()
	snapshot := s.readSnapshotFile(sessionID, transcriptPath, transcriptSize)
	var raw string
	if snapshot != nil {
		raw = s.readTranscriptTail(transcriptPath, snapshot.TranscriptBytes)
	} else {
		data, err := os.ReadFile(transcriptPath)
		if err != nil {
			return LoadedSession{}, err
		}
		raw = string(data)
	}
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	records := []map[string]any{}
	var header map[string]any
	if snapshot != nil {
		header = snapshot.Header
	}
	for index, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		var parsed map[string]any
		if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
			atEnd := true
			for _, rest := range lines[index+1:] {
				if strings.TrimSpace(rest) != "" {
					atEnd = false
					break
				}
			}
			coreutil.Logger.Warn("Skipping malformed session record", map[string]any{"sessionId": sessionID, "line": index + 1, "atEnd": atEnd, "error": err.Error()})
			if atEnd {
				break
			}
			continue
		}
		if header == nil {
			if !isHeaderRecord(parsed) {
				return LoadedSession{}, &SessionStoreError{Code: StoreErrCorrupt, Message: fmt.Sprintf("Session %s has no valid header", sessionID)}
			}
			header = parsed
			records = append(records, parsed)
			continue
		}
		if snapshot != nil && index == 0 && isHeaderRecord(parsed) {
			continue
		}
		records = append(records, parsed)
	}
	if header == nil {
		return LoadedSession{}, &SessionStoreError{Code: StoreErrCorrupt, Message: fmt.Sprintf("Session %s has no valid header", sessionID)}
	}
	projected, err := projectRecords(records, snapshot)
	if err != nil {
		return LoadedSession{}, err
	}
	stat, err := os.Stat(transcriptPath)
	if err != nil {
		return LoadedSession{}, err
	}
	metaFromDisk := s.readMeta(sessionID)
	title, _ := projected.scalars.title, true
	if title == "" {
		if headerTitle, ok := projected.header["title"].(string); ok {
			title = headerTitle
		}
	}
	cwd, _ := projected.header["cwd"].(string)
	parentSessionID, _ := projected.header["parentSessionId"].(string)
	subagentType, _ := projected.header["subagentType"].(string)
	delegationDepth := 0
	if depth, ok := projected.header["delegationDepth"].(float64); ok {
		delegationDepth = int(depth)
	}
	source := SessionSource("cli")
	if value, ok := projected.header["source"].(string); ok && value != "" {
		source = SessionSource(value)
	}
	session := core.Session{
		SessionID:               sessionID,
		Title:                   title,
		WorkspaceDirectory:      cwd,
		History:                 mapsToItems(projected.history),
		Mode:                    projected.scalars.mode,
		ChatModelTitle:          projected.scalars.chatModelTitle,
		Usage:                   projected.scalars.usage,
		Goal:                    projected.scalars.goal,
		OutputStyle:             projected.scalars.outputStyle,
		PromptProfile:           projected.scalars.promptProfile,
		FullMode:                projected.scalars.fullMode,
		ActiveTeam:              projected.scalars.activeTeam,
		TeamModelOverrides:      projected.scalars.teamModelOverrides,
		TeamRuns:                projected.scalars.teamRuns,
		PendingSubagentMessages: projected.scalars.pendingSubagentMessages,
		GoalState:               projected.scalars.goalState,
		ParentSessionID:         parentSessionID,
		SubagentType:            subagentType,
		DelegationDepth:         delegationDepth,
	}
	transcriptSizeOnDisk := stat.Size()
	overrides := metaOverrides{sizeBytes: &transcriptSizeOnDisk}
	if createdAt, ok := projected.header["createdAt"].(string); ok && createdAt != "" {
		overrides.createdAt = &createdAt
	}
	updatedAt := projected.lastTimestamp
	if metaFromDisk != nil && metaFromDisk.UpdatedAt != "" {
		updatedAt = metaFromDisk.UpdatedAt
	}
	overrides.updatedAt = &updatedAt
	meta := s.buildMeta(session, source, metaFromDisk, overrides)
	if meta.WorkspaceIdentity == "" {
		if identity, ok := projected.header["workspaceIdentity"].(string); ok {
			meta.WorkspaceIdentity = identity
		}
	}
	s.mu.Lock()
	s.bound[sessionID] = &boundSession{
		history:              projected.history,
		scalars:              projected.scalars,
		meta:                 meta,
		origin:               "v2",
		compactionIDs:        projected.compactionIDs,
		recordsSinceSnapshot: 0,
	}
	s.mu.Unlock()
	return LoadedSession{Session: session, Meta: meta, Origin: "v2"}, nil
}

func (s *SessionStore) createFromSession(session core.Session, source SessionSource) {
	sessionID := session.SessionID
	s.discardPending(sessionID)
	EnsureSessionRoot(sessionID)
	timestamp := nowISO()
	header := map[string]any{
		"type":            "session",
		"version":         2,
		"sessionId":       sessionID,
		"createdAt":       timestamp,
		"cwd":             session.WorkspaceDirectory,
		"title":           session.Title,
		"source":          source,
		"parentSessionId": session.ParentSessionID,
		"subagentType":    session.SubagentType,
		"delegationDepth": session.DelegationDepth,
	}
	if identity := workspaceIdentityOf(session); identity != "" {
		header["workspaceIdentity"] = identity
	}
	records := []map[string]any{header}
	var parentID any
	compactionIDs := map[string]bool{}
	for index := range session.History {
		if session.History[index].MessageID == "" {
			session.History[index].MessageID = "msg-" + uuid.NewString()
		}
		if session.History[index].MessageTimestamp == "" {
			session.History[index].MessageTimestamp = timestamp
		}
	}
	history := itemsToMaps(session.History)
	for _, item := range history {
		ensureMessageIDMap(item)
		if messageTimestampOfMap(item) == "" {
			setMessageTimestampMap(item, timestamp)
		}
	}
	persistedHistory := normalizeHistoryForPersistMaps(history)
	for _, item := range persistedHistory {
		messageID := ensureMessageIDMap(item)
		itemTimestamp := messageTimestampOfMap(item)
		if itemTimestamp == "" {
			itemTimestamp = timestamp
		}
		records = append(records, map[string]any{
			"type":      "message",
			"messageId": messageID,
			"parentId":  parentID,
			"timestamp": itemTimestamp,
			"item":      item,
		})
		parentID = messageID
		if isCompactionItemMap(item) {
			compactionIDs[messageID] = true
		}
	}
	scalars := scalarOf(session)
	records = append(records, scalarsInfoRecord(scalars, timestamp))
	s.writeTranscript(sessionID, records)
	meta := s.buildMeta(session, source, nil, metaOverrides{})
	s.writeMeta(sessionID, meta)
	s.mu.Lock()
	s.bound[sessionID] = &boundSession{
		history:              persistedHistory,
		scalars:              scalars,
		meta:                 meta,
		origin:               "v2",
		compactionIDs:        compactionIDs,
		recordsSinceSnapshot: 0,
	}
	s.mu.Unlock()
}

func (s *SessionStore) migrateLegacy(session core.Session, meta SessionMeta) {
	legacyPath := GetLegacySessionPath(session.SessionID)
	s.createFromSession(session, meta.Source)
	if _, err := os.Stat(legacyPath); err == nil {
		if err := os.Rename(legacyPath, legacyPath+".legacy"); err != nil {
			coreutil.Logger.Warn("Could not archive the legacy session file", map[string]any{"sessionId": session.SessionID, "error": err.Error()})
		}
	}
}

func (s *SessionStore) readLegacy(sessionID, file string) (core.Session, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return core.Session{}, &SessionStoreError{Code: StoreErrCorrupt, Message: fmt.Sprintf("Legacy session %s has no history array", sessionID)}
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil || raw == nil {
		return core.Session{}, &SessionStoreError{Code: StoreErrCorrupt, Message: fmt.Sprintf("Legacy session %s has no history array", sessionID)}
	}
	if _, ok := raw["history"].([]any); !ok {
		return core.Session{}, &SessionStoreError{Code: StoreErrCorrupt, Message: fmt.Sprintf("Legacy session %s has no history array", sessionID)}
	}
	var session core.Session
	if err := json.Unmarshal(data, &session); err != nil {
		return core.Session{}, &SessionStoreError{Code: StoreErrCorrupt, Message: fmt.Sprintf("Legacy session %s has no history array", sessionID)}
	}
	session.SessionID = sessionID
	if session.Title == "" {
		session.Title = config.DefaultSessionTitle
	}
	return session, nil
}

func (s *SessionStore) writeTranscript(sessionID string, records []map[string]any) {
	file := GetTranscriptPath(sessionID)
	lines := make([]string, 0, len(records))
	for _, record := range records {
		payload, _ := json.Marshal(record)
		lines = append(lines, string(payload))
	}
	_ = coreutil.WriteFileAtomically(file, strings.Join(lines, "\n")+"\n")
	chmodFile(file)
}

func chmodFile(file string) {
	_ = os.Chmod(file, 0o600)
}

func (s *SessionStore) appendRecords(sessionID string, records []map[string]any) error {
	if len(records) == 0 {
		return nil
	}
	file := GetTranscriptPath(sessionID)
	if _, err := os.Stat(file); err != nil {
		return &SessionStoreError{Code: StoreErrCorrupt, Message: fmt.Sprintf("Cannot append to missing transcript %s", file)}
	}
	var builder strings.Builder
	for _, record := range records {
		payload, _ := json.Marshal(record)
		builder.Write(payload)
		builder.WriteString("\n")
	}
	existing, err := os.Stat(file)
	mode := os.FileMode(0o600)
	if err == nil {
		mode = existing.Mode().Perm()
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_WRONLY|os.O_CREATE, mode)
	if err != nil {
		return err
	}
	_, writeErr := f.WriteString(builder.String())
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

func (s *SessionStore) readMeta(sessionID string) *SessionMeta {
	metaPath := GetSessionMetaPath(sessionID)
	data, err := os.ReadFile(metaPath)
	if err != nil {
		return nil
	}
	var meta SessionMeta
	if json.Unmarshal(data, &meta) != nil {
		return nil
	}
	return &meta
}

func (s *SessionStore) writeMeta(sessionID string, meta SessionMeta) error {
	EnsureSessionRoot(sessionID)
	metaPath := GetSessionMetaPath(sessionID)
	payload, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	if err := coreutil.WriteFileAtomically(metaPath, string(payload)); err != nil {
		return err
	}
	chmodFile(metaPath)
	s.mu.Lock()
	s.lastMetaWriteAt[sessionID] = time.Now().UnixMilli()
	if pending := s.pendingMeta[sessionID]; pending != nil {
		if pending.timer != nil {
			pending.timer.Stop()
		}
		delete(s.pendingMeta, sessionID)
	}
	s.mu.Unlock()
	return nil
}

type metaOverrides struct {
	createdAt *string
	updatedAt *string
	sizeBytes *int64
}

func (s *SessionStore) buildMeta(session core.Session, source SessionSource, previous *SessionMeta, overrides metaOverrides) SessionMeta {
	transcript := GetTranscriptPath(session.SessionID)
	var sizeBytes int64
	if info, err := os.Stat(transcript); err == nil {
		sizeBytes = info.Size()
	}
	history := itemsToMaps(session.History)
	title := session.Title
	if title == "" && previous != nil {
		title = previous.Title
	}
	if title == "" {
		title = config.DefaultSessionTitle
	}
	dateCreated := nowISO()
	if previous != nil && previous.DateCreated != "" {
		dateCreated = previous.DateCreated
	}
	if overrides.createdAt != nil {
		dateCreated = *overrides.createdAt
	}
	updatedAt := nowISO()
	if overrides.updatedAt != nil {
		updatedAt = *overrides.updatedAt
	}
	metaSource := source
	if previous != nil && previous.Source != "" {
		metaSource = previous.Source
	}
	workspaceIdentity := ""
	if previous != nil {
		workspaceIdentity = previous.WorkspaceIdentity
	}
	if workspaceIdentity == "" {
		workspaceIdentity = workspaceIdentityOf(session)
	}
	finalSize := sizeBytes
	if overrides.sizeBytes != nil {
		finalSize = *overrides.sizeBytes
	}
	meta := SessionMeta{
		BaseSessionMetadata: core.BaseSessionMetadata{
			SessionID:          session.SessionID,
			Title:              title,
			DateCreated:        dateCreated,
			WorkspaceDirectory: session.WorkspaceDirectory,
			MessageCount:       messageCountMaps(history),
			ParentSessionID:    session.ParentSessionID,
			SubagentType:       session.SubagentType,
		},
		UpdatedAt:         updatedAt,
		FirstUserMessage:  firstUserPreviewMaps(history),
		Source:            metaSource,
		DelegationDepth:   session.DelegationDepth,
		WorkspaceIdentity: workspaceIdentity,
		SchemaVersion:     2,
		EntryCount:        len(history),
		SizeBytes:         finalSize,
	}
	if previous != nil {
		meta.Archived = previous.Archived
	}
	return meta
}

func (s *SessionStore) readLease(lockPath string) *SessionLeaseHolder {
	data, err := os.ReadFile(lockPath)
	if err != nil {
		return nil
	}
	var holder SessionLeaseHolder
	if json.Unmarshal(data, &holder) != nil {
		return nil
	}
	if holder.WriterID == "" {
		return nil
	}
	return &holder
}

func (s *SessionStore) removeLegacyIndexRow(sessionID string) {
	listPath := GetLegacySessionsListPath()
	data, err := os.ReadFile(listPath)
	if err != nil {
		return
	}
	var rows []any
	if json.Unmarshal(data, &rows) != nil {
		return
	}
	filtered := make([]any, 0, len(rows))
	for _, row := range rows {
		if record, ok := row.(map[string]any); ok {
			if id, _ := record["sessionId"].(string); id == sessionID {
				continue
			}
		}
		filtered = append(filtered, row)
	}
	if len(filtered) == len(rows) {
		return
	}
	payload, _ := json.MarshalIndent(filtered, "", "  ")
	_ = coreutil.WriteFileAtomically(listPath, string(payload))
}

func (s *SessionStore) installExitHook() {
	s.mu.Lock()
	if s.exitHookInstalled {
		s.mu.Unlock()
		return
	}
	s.exitHookInstalled = true
	s.mu.Unlock()
	InstallSignalFlush(SignalFlushOptions{
		Flush:   func() { s.FlushPending("") },
		Release: func() { s.ReleaseAll() },
	})
}

// SessionStoreSingleton 是进程级单例，对应 TS 的 sessionStore。
var SessionStoreSingleton = NewSessionStore()
