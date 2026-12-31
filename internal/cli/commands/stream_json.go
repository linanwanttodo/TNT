// 把流式回调渲染为按行分隔的 JSON（NDJSON）：每行一个带 type 的对象，
// 让 CI 以事件流方式消费无头运行，并在末尾给出 result 行。
//
// 来源：extensions/cli/src/commands/streamJson.ts
package commands

import (
	"encoding/json"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/loop"
	"github.com/linanwanttodo/TNT/internal/core/stream"
)

// StreamJsonWriter 接收一条完整的 NDJSON 行，包含结尾换行。
type StreamJsonWriter func(line string)

type assistantEvent struct {
	Type    string `json:"type"`
	Content string `json:"content"`
}

type toolStartEvent struct {
	Type      string `json:"type"`
	Tool      string `json:"tool"`
	Arguments any    `json:"arguments"`
}

type toolResultEvent struct {
	Type        string `json:"type"`
	Tool        string `json:"tool,omitempty"`
	Status      string `json:"status"`
	Result      string `json:"result"`
	RefusalCode string `json:"refusal_code,omitempty"`
}

type toolErrorEvent struct {
	Type  string `json:"type"`
	Tool  string `json:"tool,omitempty"`
	Error string `json:"error"`
}

type turnEndEvent struct {
	Type   string  `json:"type"`
	Reason string  `json:"reason"`
	Notice *string `json:"notice,omitempty"`
}

// ResultMeta 是 result 行里除答案与用量之外的运行结论。
type ResultMeta struct {
	DurationMS        int64
	NumTurns          int
	SessionID         string
	PermissionMode    string
	PermissionDenials []PermissionDenial
	Readiness         *loop.FinalReadiness
	UnverifiedBy      string
}

type resultLine struct {
	Type              string               `json:"type"`
	Subtype           string               `json:"subtype"`
	IsError           bool                 `json:"is_error"`
	DurationMS        int64                `json:"duration_ms"`
	NumTurns          int                  `json:"num_turns"`
	Content           string               `json:"content"`
	SessionID         string               `json:"session_id,omitempty"`
	Usage             core.SessionUsage    `json:"usage"`
	PermissionDenials []PermissionDenial   `json:"permission_denials"`
	PermissionMode    string               `json:"permission_mode,omitempty"`
	Readiness         *loop.FinalReadiness `json:"readiness,omitempty"`
	UnverifiedBy      string               `json:"unverified_by,omitempty"`
}

type errorResultLine struct {
	Type              string               `json:"type"`
	Subtype           string               `json:"subtype"`
	IsError           bool                 `json:"is_error"`
	DurationMS        int64                `json:"duration_ms"`
	NumTurns          int                  `json:"num_turns"`
	Error             string               `json:"error"`
	PermissionDenials []PermissionDenial   `json:"permission_denials"`
	PermissionMode    string               `json:"permission_mode,omitempty"`
	Readiness         *loop.FinalReadiness `json:"readiness,omitempty"`
	UnverifiedBy      string               `json:"unverified_by,omitempty"`
}

func emitJsonLine(write StreamJsonWriter, event any) {
	encoded, err := json.Marshal(event)
	if err != nil {
		return
	}
	write(string(encoded) + "\n")
}

// CreateStreamJsonCallbacks 把流式回调变成 NDJSON 写出器。
// 所有值都经过 JSON 编码，带换行的内容无法破坏一行一个对象的约定。
func CreateStreamJsonCallbacks(write StreamJsonWriter) stream.StreamCallbacks {
	var mu sync.Mutex
	refusalCodes := map[string]string{}
	return stream.StreamCallbacks{
		OnContentComplete: func(content string) {
			emitJsonLine(write, assistantEvent{Type: "assistant", Content: content})
		},
		OnToolStart: func(toolName string, toolArgs any, _ string) {
			emitJsonLine(write, toolStartEvent{Type: "tool-start", Tool: toolName, Arguments: toolArgs})
		},
		OnToolPermissionDenied: func(_, toolCallID, code string) {
			mu.Lock()
			refusalCodes[toolCallID] = code
			mu.Unlock()
		},
		OnToolResult: func(result, toolName string, status core.ToolStatus, toolCallID string, _ any) {
			mu.Lock()
			code := refusalCodes[toolCallID]
			mu.Unlock()
			emitJsonLine(write, toolResultEvent{Type: "tool-result", Tool: toolName, Status: status, Result: result, RefusalCode: code})
		},
		OnToolError: func(errText string, toolName string) {
			emitJsonLine(write, toolErrorEvent{Type: "tool-error", Tool: toolName, Error: errText})
		},
		OnTurnTerminated: func(reason loop.TerminationReason, detail *stream.TurnTerminatedDetail) {
			event := turnEndEvent{Type: "turn-end", Reason: string(reason)}
			if detail != nil && detail.Notice != nil {
				event.Notice = detail.Notice
			}
			emitJsonLine(write, event)
		},
	}
}

func normalizeDenials(denials []PermissionDenial) []PermissionDenial {
	if denials == nil {
		return []PermissionDenial{}
	}
	return denials
}

// StreamJsonResultLine 是成功运行的最终行：携带最终文本、会话用量与运行结论，
// 只读最后一行的消费者也能知道这次运行开销与被拒绝的调用。
func StreamJsonResultLine(finalResponse string, usage core.SessionUsage, meta ResultMeta) string {
	encoded, err := json.Marshal(resultLine{
		Type:              "result",
		Subtype:           "success",
		Content:           finalResponse,
		SessionID:         meta.SessionID,
		Usage:             usage,
		PermissionDenials: normalizeDenials(meta.PermissionDenials),
		PermissionMode:    meta.PermissionMode,
		Readiness:         meta.Readiness,
		UnverifiedBy:      meta.UnverifiedBy,
		DurationMS:        meta.DurationMS,
		NumTurns:          meta.NumTurns,
	})
	if err != nil {
		return "{}\n"
	}
	return string(encoded) + "\n"
}

// StreamJsonErrorLine 是失败运行的最终行；流式输出始终以 result 行收尾，
// 消费者可以区分截断的流与失败的运行。
func StreamJsonErrorLine(message string, meta ResultMeta) string {
	encoded, err := json.Marshal(errorResultLine{
		Type:              "result",
		Subtype:           "error",
		IsError:           true,
		Error:             message,
		DurationMS:        meta.DurationMS,
		NumTurns:          meta.NumTurns,
		PermissionDenials: normalizeDenials(meta.PermissionDenials),
		PermissionMode:    meta.PermissionMode,
		Readiness:         meta.Readiness,
		UnverifiedBy:      meta.UnverifiedBy,
	})
	if err != nil {
		return "{}\n"
	}
	return string(encoded) + "\n"
}
