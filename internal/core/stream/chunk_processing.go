// 流式分片处理：首 token 计时、内容增量拼接、工具调用参数增量累积与结构扫描。
//
// 来源：core/stream/chunkProcessing.ts
package stream

import (
	"encoding/json"
	"os"

	"github.com/linanwanttodo/TNT/internal/core/loop"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// TrackFirstTokenTime 在首个带内容或工具调用的分片到达时记录首 token 时间。
func TrackFirstTokenTime(
	firstTokenTime *int64,
	chunk apis.ChatCompletionChunk,
	requestStartTime int64,
	model string,
	tools []apis.ChatCompletionTool,
) *int64 {
	if firstTokenTime != nil {
		return firstTokenTime
	}
	if len(chunk.Choices) == 0 {
		return firstTokenTime
	}
	delta := chunk.Choices[0].Delta
	hasContent := delta.Content != nil && *delta.Content != ""
	hasToolCalls := len(delta.ToolCalls) > 0
	if !hasContent && !hasToolCalls {
		return firstTokenTime
	}
	now := nowMs()
	StreamTelemetry.responseTime(float64(now-requestStartTime), model, "time_to_first_token", len(tools) > 0)
	return &now
}

// ProcessChunkContent 把内容增量拼进本轮回复：喂给循环检测器、触发回调，
// 无回调且非 headless 时直接写到 stdout。
func ProcessChunkContent(
	content string,
	aiResponse string,
	callbacks *StreamCallbacks,
	isHeadless bool,
	loopDetector *loop.LoopDetector,
) string {
	updatedResponse := aiResponse + content
	if loopDetector != nil {
		loopDetector.Feed(content)
	}
	if callbacks != nil && callbacks.OnContent != nil {
		callbacks.OnContent(content)
	} else if !isHeadless {
		_, _ = os.Stdout.WriteString(content)
	}
	return updatedResponse
}

// scanArgumentFragment 推进一个分片的结构扫描并报告值是否闭合。
// 只统计结构字符：字符串里的花括号是数据不是嵌套。
func scanArgumentFragment(scan *tools.ArgScanState, fragment string) bool {
	closed := false
	for _, character := range fragment {
		if scan.Escaped {
			scan.Escaped = false
		} else if scan.InString {
			if character == '\\' {
				scan.Escaped = true
			} else if character == '"' {
				scan.InString = false
			}
		} else if character == '"' {
			scan.InString = true
		} else if character == '{' || character == '[' {
			scan.Depth++
		} else if character == '}' || character == ']' {
			scan.Depth--
			if scan.Depth <= 0 {
				closed = true
			}
		}
	}
	return closed
}

// ProcessToolCallDelta 把一个工具调用增量折进本轮的工具调用表。
// 返回新建条目的 id（已有条目返回空串），调用方据此保留到达顺序。
func ProcessToolCallDelta(
	toolCallDelta apis.ChatCompletionMessageToolCall,
	toolCallsMap map[string]*tools.ToolCall,
	indexToIDMap map[int]string,
	callbacks *StreamCallbacks,
) string {
	toolCallID := ""
	if toolCallDelta.ID != "" {
		toolCallID = toolCallDelta.ID
		if toolCallDelta.Index != nil {
			indexToIDMap[*toolCallDelta.Index] = toolCallID
		}
	} else if toolCallDelta.Index != nil {
		// 有些 provider（如 Ollama）给 index 不给 id：生成稳定的合成 id，
		// 让首个增量建立条目、后续分片继续累积，而不是被当作普通文本丢掉。
		if mapped, ok := indexToIDMap[*toolCallDelta.Index]; ok {
			toolCallID = mapped
		} else {
			toolCallID = "call_" + itoa(*toolCallDelta.Index)
			indexToIDMap[*toolCallDelta.Index] = toolCallID
		}
	}

	if toolCallID == "" {
		coreutil.SessionLog.Warn("Tool call delta without ID or valid index mapping", map[string]any{
			"toolCallDelta": toolCallDelta,
		})
		return ""
	}

	created := ""
	toolCall, ok := toolCallsMap[toolCallID]
	if !ok {
		toolCall = &tools.ToolCall{
			ID:            toolCallID,
			Name:          "",
			Arguments:     map[string]any{},
			ArgumentsStr:  "",
			StartNotified: false,
		}
		toolCallsMap[toolCallID] = toolCall
		created = toolCallID
	}

	// 更新工具名
	if toolCallDelta.Function.Name != "" {
		toolCall.Name = toolCallDelta.Function.Name
	}

	// 累积参数
	if toolCallDelta.Function.Arguments != "" {
		fragment := toolCallDelta.Function.Arguments
		toolCall.ArgumentsStr += fragment
		if callbacks != nil && callbacks.OnToolCallDelta != nil {
			callbacks.OnToolCallDelta(ToolCallDelta{
				ToolCallID:   toolCallID,
				ToolName:     toolCall.Name,
				ArgumentsStr: toolCall.ArgumentsStr,
				Fragment:     fragment,
			})
		}
		scan := toolCall.ArgScan
		if scan == nil {
			scan = &tools.ArgScanState{}
			toolCall.ArgScan = scan
		}
		// 每个分片都解析增长中的缓冲是参数大小的平方级开销，且每次不完整都会抛错；
		// 只在结构闭合时解析一次。
		if scanArgumentFragment(scan, fragment) {
			var parsed any
			if err := json.Unmarshal([]byte(toolCall.ArgumentsStr), &parsed); err == nil {
				toolCall.Arguments = parsed
				toolCall.StartNotified = true
			}
		}
	}

	// 捕获 extra_content
	if toolCallDelta.ExtraContent != nil {
		toolCall.ExtraContent = toolCallDelta.ExtraContent
	}
	return created
}

// itoa 简单整数转字符串，避免多引入 fmt。
func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	var buf [20]byte
	i := len(buf)
	for value > 0 {
		i--
		buf[i] = byte('0' + value%10)
		value /= 10
	}
	if negative {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
