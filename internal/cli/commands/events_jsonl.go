// `--events-jsonl`：给自动化用的脱敏生命周期流。每行带 schema_version/sequence/kind，
// 只含工具名、状态、拒绝码与用量计数，绝不写提示词、参数、输出或错误正文。
package commands

import (
	"encoding/json"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/loop"
	"github.com/linanwanttodo/TNT/internal/core/stream"
)

const machineSchemaVersion = 1

type machineEvent struct {
	SchemaVersion int    `json:"schema_version"`
	Sequence      uint64 `json:"sequence"`
	Kind          string `json:"kind"`
	ToolID        string `json:"tool_id,omitempty"`
	ToolName      string `json:"tool_name,omitempty"`
	Status        string `json:"status,omitempty"`
	RefusalCode   string `json:"refusal_code,omitempty"`
	Error         bool   `json:"error,omitempty"`
	Reason        string `json:"reason,omitempty"`
}

type machineRunDone struct {
	SchemaVersion     int                  `json:"schema_version"`
	Sequence          uint64               `json:"sequence"`
	Kind              string               `json:"kind"`
	OK                bool                 `json:"ok"`
	DurationMS        int64                `json:"duration_ms"`
	NumTurns          int                  `json:"num_turns"`
	Usage             core.SessionUsage    `json:"usage"`
	PermissionDenials int                  `json:"permission_denials,omitempty"`
	Readiness         *loop.FinalReadiness `json:"readiness,omitempty"`
}

// EventsJSONLSink 写脱敏事件流并分配单调序号。
type EventsJSONLSink struct {
	mu           sync.Mutex
	write        StreamJsonWriter
	sequence     uint64
	refusalCodes map[string]string
}

// NewEventsJSONLSink 创建事件流写出器。
func NewEventsJSONLSink(write StreamJsonWriter) *EventsJSONLSink {
	return &EventsJSONLSink{write: write, refusalCodes: map[string]string{}}
}

func (s *EventsJSONLSink) nextSequence() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sequence++
	return s.sequence
}

func (s *EventsJSONLSink) emit(event machineEvent) {
	event.SchemaVersion = machineSchemaVersion
	event.Sequence = s.nextSequence()
	encoded, err := json.Marshal(event)
	if err != nil {
		return
	}
	s.write(string(encoded) + "\n")
}

// Callbacks 把流式回调映射成内容无关的事件流。
func (s *EventsJSONLSink) Callbacks() stream.StreamCallbacks {
	return stream.StreamCallbacks{
		OnContentComplete: func(string) {
			s.emit(machineEvent{Kind: "assistant"})
		},
		OnToolStart: func(toolName string, _ any, toolCallID string) {
			s.emit(machineEvent{Kind: "tool-start", ToolName: toolName, ToolID: toolCallID})
		},
		OnToolPermissionDenied: func(toolName, toolCallID, code string) {
			s.mu.Lock()
			s.refusalCodes[toolCallID] = code
			s.mu.Unlock()
			s.emit(machineEvent{Kind: "permission-denied", ToolName: toolName, ToolID: toolCallID, RefusalCode: code})
		},
		OnToolResult: func(_ string, toolName string, status core.ToolStatus, toolCallID string, _ any) {
			s.mu.Lock()
			code := s.refusalCodes[toolCallID]
			s.mu.Unlock()
			s.emit(machineEvent{
				Kind:        "tool-result",
				ToolName:    toolName,
				ToolID:      toolCallID,
				Status:      string(status),
				RefusalCode: code,
				Error:       status == "errored",
			})
		},
		OnToolError: func(_ string, toolName string) {
			s.emit(machineEvent{Kind: "tool-error", ToolName: toolName, Error: true})
		},
		OnTurnTerminated: func(reason loop.TerminationReason, _ *stream.TurnTerminatedDetail) {
			s.emit(machineEvent{Kind: "turn-end", Reason: string(reason)})
		},
	}
}

// RunDone 写出最终 run_done 行：运行结果与计数，不含任何正文。
func (s *EventsJSONLSink) RunDone(
	ok bool,
	durationMS int64,
	turns int,
	usage core.SessionUsage,
	denials int,
	readiness *loop.FinalReadiness,
) {
	record := machineRunDone{
		SchemaVersion:     machineSchemaVersion,
		Sequence:          s.nextSequence(),
		Kind:              "run_done",
		OK:                ok,
		DurationMS:        durationMS,
		NumTurns:          turns,
		Usage:             usage,
		PermissionDenials: denials,
		Readiness:         readiness,
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		return
	}
	s.write(string(encoded) + "\n")
}
