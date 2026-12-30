// 引擎事件到 ACP session/update 的映射、计划更新、用量更新与编辑分段更新。
//
// 来源：extensions/cli/src/acp/updates.ts
package acp

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/linanwanttodo/TNT/internal/cli/protocol"
)

var toolKinds = map[string]string{
	"Read": "read", "View": "read", "Edit": "edit", "MultiEdit": "edit",
	"Write": "edit", "ApplyPatch": "edit", "CreateNewFile": "edit",
	"Bash": "execute", "RunTerminalCommand": "execute",
	"Search": "search", "Glob": "search", "Grep": "search",
	"CodebaseSearch": "search", "AstSearch": "search", "ListFiles": "search",
	"FindSymbol": "search", "Fetch": "fetch", "WebSearch": "fetch",
	"Delete": "delete", "Move": "move", "Task": "think", "Think": "think",
}

// ToolKind 返回工具在 ACP 里的类别。
func ToolKind(toolName string) string {
	if kind, ok := toolKinds[toolName]; ok {
		return kind
	}
	return "other"
}

var toolTitleKeys = []string{"file_path", "filepath", "path", "pattern", "command"}

// ToolTitle 返回工具调用的标题：<工具名>: <前 120 字符的目标>。
func ToolTitle(toolName string, args any) string {
	record, ok := args.(map[string]any)
	if ok && record != nil {
		for _, key := range toolTitleKeys {
			if value, ok := record[key].(string); ok && strings.TrimSpace(value) != "" {
				trimmed := strings.TrimSpace(value)
				runes := []rune(trimmed)
				if len(runes) > 120 {
					runes = runes[:120]
				}
				return toolName + ": " + string(runes)
			}
		}
	}
	return toolName
}

func toolStatus(status string) string {
	switch status {
	case "done":
		return "completed"
	case "errored", "canceled":
		return "failed"
	case "generated", "generating", "calling":
		return "in_progress"
	default:
		return "pending"
	}
}

func resultContent(result string) []any {
	text := result
	runes := []rune(result)
	if len(runes) > 20_000 {
		text = string(runes[:20_000]) + "\n…"
	}
	return []any{
		map[string]any{
			"type":    "content",
			"content": map[string]any{"type": "text", "text": text},
		},
	}
}

// PlanTodo 是计划列表里的一项。
type PlanTodo struct {
	Text string
	Done bool
}

// PlanUpdateFromTodos 把待办列表映射为整份计划更新。
func PlanUpdateFromTodos(todos []PlanTodo) map[string]any {
	entries := make([]any, 0, len(todos))
	for _, todo := range todos {
		status := "pending"
		if todo.Done {
			status = "completed"
		}
		entries = append(entries, map[string]any{
			"content":  todo.Text,
			"priority": "medium",
			"status":   status,
		})
	}
	return map[string]any{"sessionUpdate": "plan", "entries": entries}
}

const todoMarker = "tnt-todo:"

// PlanUpdateFromTodoResult 从 Todo 工具结果里提取完整计划；没有标记或载荷无效时为 nil。
func PlanUpdateFromTodoResult(result string) map[string]any {
	at := strings.LastIndex(result, todoMarker)
	if at == -1 {
		return nil
	}
	payloadText := result[at+len(todoMarker):]
	var payload struct {
		Todos json.RawMessage `json:"todos"`
	}
	if err := json.Unmarshal([]byte(payloadText), &payload); err != nil {
		return nil
	}
	trimmed := strings.TrimSpace(string(payload.Todos))
	if !strings.HasPrefix(trimmed, "[") {
		return nil
	}
	var rawTodos []map[string]any
	if err := json.Unmarshal(payload.Todos, &rawTodos); err != nil {
		return nil
	}
	todos := make([]PlanTodo, 0, len(rawTodos))
	for _, todo := range rawTodos {
		text, ok := todo["text"].(string)
		if !ok {
			continue
		}
		todos = append(todos, PlanTodo{Text: text, Done: jsTruthy(todo["done"])})
	}
	return PlanUpdateFromTodos(todos)
}

func jsTruthy(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case float64:
		return v != 0
	case int:
		return v != 0
	default:
		return true
	}
}

// SessionUsageTotals 是会话累计用量（与 TS 的 SessionUsageTotals 对应）。
type SessionUsageTotals struct {
	PromptTokens        float64              `json:"promptTokens"`
	CompletionTokens    float64              `json:"completionTokens"`
	TotalCost           float64              `json:"totalCost"`
	PromptTokensDetails *PromptTokensDetails `json:"promptTokensDetails,omitempty"`
	UnpricedRequests    int                  `json:"unpricedRequests,omitempty"`
}

// PromptTokensDetails 是提示词的缓存细分。
type PromptTokensDetails struct {
	CachedTokens     *float64 `json:"cachedTokens,omitempty"`
	CacheWriteTokens *float64 `json:"cacheWriteTokens,omitempty"`
}

// AcpUsagePayload 是 ACP 用量载荷。
type AcpUsagePayload struct {
	TotalTokens       float64 `json:"totalTokens"`
	InputTokens       float64 `json:"inputTokens"`
	OutputTokens      float64 `json:"outputTokens"`
	CachedReadTokens  float64 `json:"cachedReadTokens"`
	CachedWriteTokens float64 `json:"cachedWriteTokens"`
}

func finite(value *float64) float64 {
	if value == nil {
		return 0
	}
	v := *value
	if v > 0 && !isNaN(v) && !isInf(v) {
		return v
	}
	return 0
}

func isNaN(v float64) bool { return v != v }
func isInf(v float64) bool { return v > 1.7976931348623157e308 || v < -1.7976931348623157e308 }

func finiteValue(value float64) float64 {
	if value > 0 && !isNaN(value) && !isInf(value) {
		return value
	}
	return 0
}

// ACPUsagePayload 返回 ACP 客户端读取的累计用量形状。
func ACPUsagePayload(usage SessionUsageTotals) AcpUsagePayload {
	inputTokens := finiteValue(usage.PromptTokens)
	outputTokens := finiteValue(usage.CompletionTokens)
	var cachedRead, cachedWrite float64
	if usage.PromptTokensDetails != nil {
		cachedRead = finite(usage.PromptTokensDetails.CachedTokens)
		cachedWrite = finite(usage.PromptTokensDetails.CacheWriteTokens)
	}
	return AcpUsagePayload{
		TotalTokens:       inputTokens + outputTokens,
		InputTokens:       inputTokens,
		OutputTokens:      outputTokens,
		CachedReadTokens:  cachedRead,
		CachedWriteTokens: cachedWrite,
	}
}

// UsageUpdate 构造 usage_update；未知的上下文或上限返回 nil。
func UsageUpdate(used, size, cost float64, sessionUsage *SessionUsageTotals) map[string]any {
	if isNaN(used) || isInf(used) || isNaN(size) || isInf(size) || used <= 0 || size <= 0 {
		return nil
	}
	update := map[string]any{
		"sessionUpdate": "usage_update",
		"used":          used,
		"size":          size,
	}
	if cost > 0 && !isNaN(cost) && !isInf(cost) {
		update["cost"] = map[string]any{"amount": cost, "currency": "USD"}
	}
	if sessionUsage != nil {
		update["_meta"] = map[string]any{
			"tnt": map[string]any{
				"usage":     ACPUsagePayload(*sessionUsage),
				"currency":  "USD",
				"estimated": sessionUsage.UnpricedRequests > 0,
			},
		}
	}
	return update
}

// EditSnapshot 是工具调用开始前的文件快照。
type EditSnapshot struct {
	Path     string
	OldText  *string
	ToolName string
}

// UpdateOptions 是事件映射选项。
type UpdateOptions struct {
	Notices       bool
	Compaction    bool
	EditSnapshots map[string]*EditSnapshot
}

var editPathKeys = []string{"file_path", "filepath", "path"}
var editPathLineBreak = regexp.MustCompile(`[\r\n]`)

func editPathOf(toolName string, args any) string {
	if ToolKind(toolName) != "edit" {
		return ""
	}
	record, ok := args.(map[string]any)
	if !ok || record == nil {
		return ""
	}
	for _, key := range editPathKeys {
		if value, ok := record[key].(string); ok {
			trimmed := strings.TrimSpace(value)
			if trimmed != "" && !editPathLineBreak.MatchString(value) {
				return trimmed
			}
		}
	}
	return ""
}

func readFileText(path string) *string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	text := string(data)
	return &text
}

var editSequence atomic.Int64

func editMeta(editID, path, phase, toolName string) map[string]any {
	return map[string]any{
		"tnt": map[string]any{
			"edit": map[string]any{
				"editId": editID,
				"path":   path,
				"phase":  phase,
				"tool":   toolName,
				"seq":    editSequence.Add(1),
			},
		},
	}
}

// EditSegmentOptions 是分段更新的输入。
type EditSegmentOptions struct {
	EditID   string
	Path     string
	OldText  *string
	NewText  string
	ToolName string
}

// EditSegmentUpdate 构造生成中的文件快照更新。
func EditSegmentUpdate(options EditSegmentOptions) map[string]any {
	diff := map[string]any{
		"type":    "diff",
		"path":    options.Path,
		"newText": options.NewText,
	}
	if options.OldText != nil {
		diff["oldText"] = *options.OldText
	}
	return map[string]any{
		"sessionUpdate": "tool_call_update",
		"toolCallId":    options.EditID,
		"name":          options.ToolName,
		"status":        "in_progress",
		"content":       []any{diff},
		"_meta":         editMeta(options.EditID, options.Path, "segment", options.ToolName),
	}
}

// EventToUpdate 把引擎事件映射为 ACP 更新；无法表达的返回 nil。
func EventToUpdate(event protocol.AgentEvent, options UpdateOptions) map[string]any {
	switch event.Type {
	case "content.delta":
		return map[string]any{
			"sessionUpdate": "agent_message_chunk",
			"content":       map[string]any{"type": "text", "text": event.Delta},
		}
	case "reasoning.delta":
		return map[string]any{
			"sessionUpdate": "agent_thought_chunk",
			"content":       map[string]any{"type": "text", "text": event.Delta},
		}
	case "tool.started":
		toolCallID := event.ToolCallID
		if toolCallID == "" {
			toolCallID = "tool-" + strconv.Itoa(int(event.Seq))
		}
		editPath := editPathOf(event.ToolName, event.Args)
		if editPath != "" && options.EditSnapshots != nil {
			options.EditSnapshots[toolCallID] = &EditSnapshot{
				Path:     editPath,
				OldText:  readFileText(editPath),
				ToolName: event.ToolName,
			}
		}
		update := map[string]any{
			"sessionUpdate": "tool_call",
			"toolCallId":    toolCallID,
			"title":         ToolTitle(event.ToolName, event.Args),
			"name":          event.ToolName,
			"kind":          ToolKind(event.ToolName),
			"status":        "in_progress",
			"rawInput":      event.Args,
		}
		if editPath != "" && options.EditSnapshots != nil {
			update["_meta"] = editMeta(toolCallID, editPath, "begin", event.ToolName)
		}
		return update
	case "tool.updated":
		return nil
	case "tool.finished":
		if event.ToolCallID == "" {
			return nil
		}
		var snapshot *EditSnapshot
		if options.EditSnapshots != nil {
			snapshot = options.EditSnapshots[event.ToolCallID]
		}
		var content []any
		if event.Result != "" {
			content = resultContent(event.Result)
		}
		var meta map[string]any
		if snapshot != nil && options.EditSnapshots != nil {
			delete(options.EditSnapshots, event.ToolCallID)
			newText := readFileText(snapshot.Path)
			meta = editMeta(event.ToolCallID, snapshot.Path, "end", snapshot.ToolName)
			if newText != nil {
				diff := map[string]any{
					"type":    "diff",
					"path":    snapshot.Path,
					"newText": *newText,
				}
				if snapshot.OldText != nil {
					diff["oldText"] = *snapshot.OldText
				}
				content = append(content, diff)
			}
		}
		update := map[string]any{
			"sessionUpdate": "tool_call_update",
			"toolCallId":    event.ToolCallID,
			"name":          event.ToolName,
			"status":        toolStatus(event.Status),
			"content":       content,
		}
		if meta != nil {
			update["_meta"] = meta
		}
		return update
	case "notice":
		if !options.Notices {
			return nil
		}
		return map[string]any{
			"sessionUpdate": "notice",
			"severity":      "info",
			"title":         event.Message,
		}
	case "compaction.started":
		if !options.Compaction {
			return nil
		}
		return map[string]any{
			"sessionUpdate": "compaction_update",
			"compactionId":  event.TurnID,
			"status":        "in_progress",
		}
	case "compaction.finished":
		if !options.Compaction {
			return nil
		}
		return map[string]any{
			"sessionUpdate": "compaction_update",
			"compactionId":  event.TurnID,
			"status":        "completed",
		}
	default:
		return nil
	}
}

// SendUpdate 向客户端发送一条 session/update 通知。
func SendUpdate(client ACPClient, sessionID string, update map[string]any) error {
	return client.Notify(context.Background(), "session/update", map[string]any{
		"sessionId": sessionID,
		"update":    update,
	})
}
