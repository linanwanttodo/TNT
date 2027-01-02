// 权限审计日志：把每次权限决定追加写入 `<global>/audit/permissions.jsonl`。
//
// 来源：core/permissions/auditLog.ts
package permissions

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// PermissionAuditDecision 是审计决定。
type PermissionAuditDecision string

const (
	AuditApproved PermissionAuditDecision = "approved"
	AuditDenied   PermissionAuditDecision = "denied"
	AuditTimedOut PermissionAuditDecision = "timed_out"
)

// PermissionAuditSource 是谁做出的决定。
type PermissionAuditSource string

const (
	AuditSourceManual PermissionAuditSource = "manual"
	AuditSourceAuto   PermissionAuditSource = "auto"
	AuditSourcePolicy PermissionAuditSource = "policy"
	AuditSourceHook   PermissionAuditSource = "hook"
)

// PermissionAuditEntry 是审计日志里的一行记录。
type PermissionAuditEntry struct {
	Timestamp string                  `json:"timestamp"`
	SessionID string                  `json:"sessionId"`
	ToolName  string                  `json:"toolName"`
	Decision  PermissionAuditDecision `json:"decision"`
	Source    PermissionAuditSource   `json:"source,omitempty"`
	Remember  bool                    `json:"remember,omitempty"`
	Mode      string                  `json:"mode,omitempty"`
	Reason    string                  `json:"reason,omitempty"`
	Arguments string                  `json:"arguments,omitempty"`
	// Event 标明非普通决定的审计事件，如 writable-root（沙箱可写根扩张）。
	Event string `json:"event,omitempty"`
}

const (
	maxAuditArgumentChars = 4000
	maxAuditReasonChars   = 1000
	// 审计日志每次工具调用都可能追加一行，按大小轮转避免无上限增长。
	auditLogMaxBytes = 10 * 1024 * 1024
	auditLogMaxFiles = 3
)

func truncateWithMarker(value string, limit int) string {
	if utf8.RuneCountInString(value) > limit {
		runes := []rune(value)
		return string(runes[:limit]) + "... [truncated]"
	}
	return value
}

func capAuditReason(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return ""
	}
	return truncateWithMarker(trimmed, maxAuditReasonChars)
}

// auditRoot 返回审计根目录；每次调用读取，使测试与 TNT_GLOBAL_DIR 覆盖立即生效。
func auditRoot() string {
	if override := os.Getenv("TNT_GLOBAL_DIR"); override != "" {
		if filepath.IsAbs(override) {
			return override
		}
		if cwd, err := os.Getwd(); err == nil {
			return filepath.Join(cwd, override)
		}
		return override
	}
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".tnt")
	}
	return ".tnt"
}

// PermissionAuditPath 返回 `<global>/audit/permissions.jsonl`。
func PermissionAuditPath() string {
	return filepath.Join(auditRoot(), "audit", "permissions.jsonl")
}

func redactArgumentValues(value any, seen map[uintptr]any) any {
	if text, ok := value.(string); ok {
		return util.RedactSecretsForModel(text, nil).Text
	}
	if value == nil {
		return nil
	}
	rv := reflect.ValueOf(value)
	switch rv.Kind() {
	case reflect.Slice:
		if rv.IsNil() {
			return value
		}
		ptr := rv.Pointer()
		if existing, ok := seen[ptr]; ok {
			return existing
		}
		if items, ok := value.([]any); ok {
			copyList := make([]any, 0, len(items))
			seen[ptr] = copyList
			for _, item := range items {
				copyList = append(copyList, redactArgumentValues(item, seen))
			}
			seen[ptr] = copyList
			return copyList
		}
		return value
	case reflect.Map:
		record, ok := value.(map[string]any)
		if !ok || rv.IsNil() {
			return value
		}
		ptr := rv.Pointer()
		if existing, ok := seen[ptr]; ok {
			return existing
		}
		copyMap := make(map[string]any, len(record))
		seen[ptr] = copyMap
		for key, item := range record {
			copyMap[key] = redactArgumentValues(item, seen)
		}
		return copyMap
	default:
		return value
	}
}

func capAuditArguments(value any) string {
	text := ""
	redacted := redactArgumentValues(value, map[uintptr]any{})
	if encoded, err := json.Marshal(redacted); err == nil {
		text = string(encoded)
	} else {
		text = fmt.Sprint(value)
	}
	return truncateWithMarker(text, maxAuditArgumentChars)
}

// RecordPermissionDecisionInput 是追加一条审计记录所需的输入。
type RecordPermissionDecisionInput struct {
	SessionID string
	ToolName  string
	Decision  PermissionAuditDecision
	Source    PermissionAuditSource
	Remember  bool
	Mode      string
	Reason    string
	ToolArgs  any
}

// EventWritableRoot 是可写根扩张审计事件名。
const EventWritableRoot = "writable-root"

// RecordPermissionDecision 追加一条决定到审计日志。
// 审计是证据而不是第二套权限系统：写入失败只打印警告，不改变已给出的答案。
func RecordPermissionDecision(input RecordPermissionDecisionInput) {
	record := PermissionAuditEntry{
		Timestamp: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		SessionID: input.SessionID,
		ToolName:  input.ToolName,
		Decision:  input.Decision,
	}
	if input.Source != "" {
		record.Source = input.Source
	}
	if input.Remember {
		record.Remember = true
	}
	if input.Mode != "" {
		record.Mode = input.Mode
	}
	if reason := capAuditReason(input.Reason); reason != "" {
		record.Reason = reason
	}
	if input.ToolArgs != nil {
		record.Arguments = capAuditArguments(input.ToolArgs)
	}
	appendAuditEntry(record)
}

// RecordWritableRootExpansion 记录一次沙箱可写根扩张。
func RecordWritableRootExpansion(sessionID, root, reason string) {
	record := PermissionAuditEntry{
		Timestamp: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
		SessionID: sessionID,
		ToolName:  "Write",
		Decision:  AuditApproved,
		Source:    AuditSourcePolicy,
		Reason:    capAuditReason(reason),
		Arguments: capAuditArguments([]string{root}),
		Event:     EventWritableRoot,
	}
	appendAuditEntry(record)
}

func appendAuditEntry(record PermissionAuditEntry) {
	line, err := json.Marshal(record)
	if err != nil {
		return
	}
	func() {
		defer func() { _ = recover() }()
		_ = util.AppendRotatingFile(PermissionAuditPath(), append(line, '\n'), auditLogMaxBytes, auditLogMaxFiles, 0o600)
	}()
}

// PermissionAuditQuery 是读取审计日志的过滤条件。
type PermissionAuditQuery struct {
	Limit     *int
	SessionID string
	Since     *int64
	Until     *int64
}

var multipleLineBreak = strings.NewReplacer("\r\n", "\n")

// ReadPermissionAudit 读取审计日志，按从旧到新返回，可按会话与闭区间时间戳过滤。
func ReadPermissionAudit(query PermissionAuditQuery) []PermissionAuditEntry {
	file := PermissionAuditPath()
	data := []byte{}
	// 轮转后的旧文件先读，保持从旧到新的顺序。
	for i := auditLogMaxFiles - 1; i >= 1; i-- {
		if part, err := os.ReadFile(fmt.Sprintf("%s.%d", file, i)); err == nil {
			data = append(data, part...)
		}
	}
	if part, err := os.ReadFile(file); err == nil {
		data = append(data, part...)
	}
	if len(data) == 0 {
		return []PermissionAuditEntry{}
	}
	entries := []PermissionAuditEntry{}
	for _, line := range strings.Split(multipleLineBreak.Replace(string(data)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var raw any
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			continue
		}
		record, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		toolName, toolOK := record["toolName"].(string)
		decision, decisionOK := record["decision"].(string)
		if !toolOK || !decisionOK {
			continue
		}
		entry := PermissionAuditEntry{
			ToolName: toolName,
			Decision: PermissionAuditDecision(decision),
		}
		if value, ok := record["timestamp"].(string); ok {
			entry.Timestamp = value
		}
		if value, ok := record["sessionId"].(string); ok {
			entry.SessionID = value
		}
		if value, ok := record["source"].(string); ok {
			entry.Source = PermissionAuditSource(value)
		}
		if value, ok := record["remember"].(bool); ok {
			entry.Remember = value
		}
		if value, ok := record["mode"].(string); ok {
			entry.Mode = value
		}
		if value, ok := record["reason"].(string); ok {
			entry.Reason = value
		}
		if value, ok := record["arguments"].(string); ok {
			entry.Arguments = value
		}
		if value, ok := record["event"].(string); ok {
			entry.Event = value
		}
		if query.SessionID != "" && entry.SessionID != query.SessionID {
			continue
		}
		if query.Since != nil || query.Until != nil {
			parsed, err := time.Parse(time.RFC3339Nano, entry.Timestamp)
			if err != nil {
				continue
			}
			ms := parsed.UnixMilli()
			if query.Since != nil && ms < *query.Since {
				continue
			}
			if query.Until != nil && ms > *query.Until {
				continue
			}
		}
		entries = append(entries, entry)
	}
	if query.Limit == nil {
		return entries
	}
	if *query.Limit <= 0 {
		return []PermissionAuditEntry{}
	}
	limit := *query.Limit
	if limit >= len(entries) {
		return entries
	}
	return entries[len(entries)-limit:]
}
