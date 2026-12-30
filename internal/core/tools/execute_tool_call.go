// 工具层公开面：解析 <tool> 文本调用、把工具定义转成 chat completion tool、执行预处理后的
// 调用并上报遥测/日志。
//
// TS 里本文件还从 registry/mcp/validateArgs 转导出（getAllAvailableTools、mcpToolName 等）；
// Go 不能转导出，调用方直接使用同包对应文件里的导出函数。
//
// 来源：core/tools/executeToolCall.tsx
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/telemetry"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ToolCallExtract 是从模型文本里解析出的一次 <tool> 调用。
type ToolCallExtract struct {
	Name      string
	Arguments map[string]any
}

var toolCallBlockPattern = regexp.MustCompile(`(?s)<tool>(.*?)</tool>`)

// ExtractToolCalls 从模型回复文本里解析 <tool>{json}</tool> 块。
func ExtractToolCalls(response string) []ToolCallExtract {
	toolCalls := []ToolCallExtract{}
	matches := toolCallBlockPattern.FindAllStringSubmatch(response, -1)
	for _, match := range matches {
		var parsed struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal([]byte(match[1]), &parsed); err != nil {
			util.GetLogger().Error("Failed to parse tool call:", map[string]any{"toolCall": match[1]})
			continue
		}
		if parsed.Name != "" && len(parsed.Arguments) > 0 {
			toolCalls = append(toolCalls, ToolCallExtract{Name: parsed.Name, Arguments: parsed.Arguments})
		}
	}
	return toolCalls
}

// ConvertToolToChatCompletionTool 把运行时工具定义转成 chat completion 工具 schema。
func ConvertToolToChatCompletionTool(tool Tool) core.Tool {
	parameters := map[string]any{
		"type":       "object",
		"properties": tool.Parameters.Properties,
	}
	if tool.Parameters.Required != nil {
		parameters["required"] = tool.Parameters.Required
	}
	return core.Tool{
		Type: "function",
		Function: core.ToolFunction{
			Name:        tool.Name,
			Description: tool.Description,
			Parameters:  parameters,
		},
	}
}

// ExecuteToolCallOptions 是执行一次工具调用的选项。
type ExecuteToolCallOptions struct {
	// ParallelToolCallCount 是并行执行的工具调用数。
	ParallelToolCallCount int
	// Signal 是运行取消信号。
	Signal context.Context
	// ContextWindow 是模型上下文窗口大小（token）。
	ContextWindow *int
	// OnOutcome 在运行非正常结束时报告结束原因。
	OnOutcome func(ToolRunOutcome)
}

// ExecuteToolCall 执行预处理的工具调用；options 为空时并行数按 1 计。
func ExecuteToolCall(toolCall PreprocessedToolCall, options *ExecuteToolCallOptions) (ToolRunResult, error) {
	if options == nil {
		options = &ExecuteToolCallOptions{ParallelToolCallCount: 1}
	}
	parallelCount := options.ParallelToolCallCount
	if parallelCount == 0 {
		parallelCount = 1
	}
	startTime := time.Now()
	ctx := options.Signal
	if ctx == nil {
		ctx = context.Background()
	}

	// 运行在本次调用开始前就放弃：报告未执行，而不是启动不会有读者读取结果的工作。
	if ctx.Err() != nil {
		if options.OnOutcome != nil {
			options.OnOutcome(ToolRunOutcome{
				Status: ToolRunStatusAborted,
				Reason: "the run reached its time limit before this call started",
			})
		}
		return "Not executed: the run reached the time limit before this call started.", nil
	}

	log := util.GetLogger()
	trackGitAI := func(hookEvent string) {
		services, ok := engine.TryEngineServices(ctx)
		if !ok || services.GitAiIntegration == nil {
			return
		}
		_ = services.GitAiIntegration.TrackToolUse(ctx, toolCall.Name, toolCall.Arguments, hookEvent)
	}
	logToolParameters := func() string {
		encoded, err := json.Marshal(toolCall.Arguments)
		if err != nil {
			return ""
		}
		return string(encoded)
	}

	log.Debug("Executing tool", map[string]any{
		"toolName":              toolCall.Name,
		"arguments":             toolCall.Arguments,
		"parallelToolCallCount": parallelCount,
	})
	trackGitAI("PreToolUse")

	runContext := &ToolRunContext{
		ToolCallID:            toolCall.ID,
		ParallelToolCallCount: parallelCount,
		ContextWindow:         options.ContextWindow,
		Signal:                options.Signal,
		ReportOutcome:         options.OnOutcome,
	}

	// 预处理后的参数优先：预处理可能改过参数名。
	args := map[string]any{}
	if toolCall.PreprocessResult != nil && toolCall.PreprocessResult.Args != nil {
		args = toolCall.PreprocessResult.Args
	} else if mapped, ok := toolCall.Arguments.(map[string]any); ok {
		args = mapped
	}

	result, err := toolCall.Tool.Run(args, runContext)
	duration := float64(time.Since(startTime).Milliseconds())
	if err != nil {
		errorMessage := err.Error()
		errorReason := util.TntErrorReasonUnknown
		var tntErr *util.TntError
		if errors.As(err, &tntErr) {
			errorReason = tntErr.Reason
		}
		telemetry.TelemetryServiceInstance.LogToolResult(telemetry.LogToolResultOptions{
			ToolName:       toolCall.Name,
			Success:        false,
			DurationMs:     duration,
			Error:          errorMessage,
			ErrorReason:    errorReason,
			ToolParameters: logToolParameters(),
		})
		return nil, err
	}

	trackGitAI("PostToolUse")

	telemetry.TelemetryServiceInstance.LogToolResult(telemetry.LogToolResultOptions{
		ToolName:       toolCall.Name,
		Success:        true,
		DurationMs:     duration,
		ToolParameters: logToolParameters(),
	})
	resultLength := len(ToolResultContent(result))
	imageCount := 0
	if structured, ok := result.(ToolResult); ok {
		imageCount = len(structured.Images)
	}
	log.Debug("Tool execution completed", map[string]any{
		"toolName":     toolCall.Name,
		"resultLength": resultLength,
		"imageCount":   imageCount,
	})
	return result, nil
}
