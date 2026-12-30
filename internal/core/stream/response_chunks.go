// 每轮响应状态：给界面看什么、服务重写后历史长什么样、一个流式分片如何折进回复。
//
// 来源：core/stream/responseChunks.ts
package stream

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/loop"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// UpdateFinalResponse 根据是否继续更新最终回复文本。
func UpdateFinalResponse(content string, shouldContinue bool, isHeadless bool, currentFinalResponse string) string {
	if !shouldContinue {
		return content
	}
	if isHeadless && content != "" {
		return content
	}
	return currentFinalResponse
}

// HandleContentDisplay 处理正文展示收尾：headless 无回调时补换行、通知推理完成与内容完成。
func HandleContentDisplay(content string, callbacks *StreamCallbacks, isHeadless bool) {
	// 无回调且非 headless 且有内容时补一个换行。
	if (callbacks == nil || callbacks.OnContent == nil) && !isHeadless && content != "" {
		coreutil.SessionLog.Info("")
	}
	// 无条件通知：只有工具调用的轮次没有正文，若不通知，实时推理叠层会带到下一轮。
	if callbacks != nil && callbacks.OnReasoningComplete != nil {
		callbacks.OnReasoningComplete()
	}
	if content != "" && callbacks != nil && callbacks.OnContentComplete != nil {
		callbacks.OnContentComplete(content)
	}
}

// RefreshChatHistoryFromService 从历史服务刷新本地历史视图；压缩时使用传入的历史。
func RefreshChatHistoryFromService(ctx context.Context, chatHistory []core.ChatHistoryItem, isCompacting bool) []core.ChatHistoryItem {
	if services, ok := engine.TryEngineServices(ctx); ok && services.ChatHistory != nil && services.ChatHistory.IsReady() {
		if !isCompacting {
			return services.ChatHistory.GetHistory()
		}
	}
	return chatHistory
}

// HandleAutoContinuationResult 是 HandleAutoContinuation 的结果。
type HandleAutoContinuationResult struct {
	ShouldAutoContinue bool
	ChatHistory        []core.ChatHistoryItem
}

// HandleAutoContinuation 决定压缩后是否继续本轮：真正缩短历史的压缩是进展，继续；
// 几乎没帮助的压缩不是进展，继续只会从头再来，所以调用方停下。
func HandleAutoContinuation(
	ctx context.Context,
	compactionOccurred bool,
	shouldContinue bool,
	chatHistory []core.ChatHistoryItem,
	compactionWasWorthwhile bool,
) HandleAutoContinuationResult {
	if !compactionOccurred || shouldContinue || !compactionWasWorthwhile {
		return HandleAutoContinuationResult{ShouldAutoContinue: false, ChatHistory: chatHistory}
	}
	coreutil.SessionLog.Debug("Auto-compaction occurred during this turn - automatically continuing session")

	if services, ok := engine.TryEngineServices(ctx); ok && services.ChatHistory != nil && services.ChatHistory.IsReady() {
		services.ChatHistory.AddUserMessage("continue")
		return HandleAutoContinuationResult{
			ShouldAutoContinue: true,
			ChatHistory:        services.ChatHistory.GetHistory(),
		}
	}
	chatHistory = append(chatHistory, core.ChatHistoryItem{
		Message: core.ChatMessage{Role: "user", Content: "continue"},
	})
	coreutil.SessionLog.Debug("Added continuation message after compaction")
	return HandleAutoContinuationResult{ShouldAutoContinue: true, ChatHistory: chatHistory}
}

// ProcessChunkOptions 是处理单个分片的入参。
type ProcessChunkOptions struct {
	Chunk        apis.ChatCompletionChunk
	AiResponse   string
	ToolCallsMap map[string]*tools.ToolCall
	IndexToIDMap map[int]string
	// ToolCallOrder 记录工具调用的到达顺序（TS 的 Map 保序；Go map 不保序）。
	ToolCallOrder *[]string
	Callbacks     *StreamCallbacks
	IsHeadless    bool
	LoopDetector  *loop.LoopDetector
}

// ProcessChunkResult 是处理单个分片的结果。
type ProcessChunkResult struct {
	AiResponse     string
	ShouldContinue bool
	ReasoningDelta *string
	FinishReason   *string
}

// ProcessChunk 把一个流式分片折进本轮回复与工具调用表。
func ProcessChunk(options ProcessChunkOptions) ProcessChunkResult {
	chunk := options.Chunk
	// 安全判断：分片结构缺失时按继续处理。
	if len(chunk.Choices) == 0 {
		return ProcessChunkResult{AiResponse: options.AiResponse, ShouldContinue: true}
	}
	choice := chunk.Choices[0]
	var finishReason *string
	if choice.FinishReason != nil && *choice.FinishReason != "" {
		value := *choice.FinishReason
		finishReason = &value
	}
	delta := choice.Delta

	var updatedResponse = options.AiResponse

	// provider 分离发送的推理增量：不并入答案，只有把推理嵌进正文的 provider 才走 <think> 解析。
	var reasoningDelta *string
	if delta.ReasoningContent != nil {
		value := *delta.ReasoningContent
		reasoningDelta = &value
	}
	if reasoningDelta != nil && options.Callbacks != nil && options.Callbacks.OnReasoning != nil {
		options.Callbacks.OnReasoning(*reasoningDelta)
	}

	// 正文流
	if delta.Content != nil && *delta.Content != "" {
		updatedResponse = ProcessChunkContent(
			*delta.Content,
			options.AiResponse,
			options.Callbacks,
			options.IsHeadless,
			options.LoopDetector,
		)
	}

	// 工具调用
	if len(delta.ToolCalls) > 0 {
		for _, toolCallDelta := range delta.ToolCalls {
			if createdID := ProcessToolCallDelta(toolCallDelta, options.ToolCallsMap, options.IndexToIDMap, options.Callbacks); createdID != "" && options.ToolCallOrder != nil {
				*options.ToolCallOrder = append(*options.ToolCallOrder, createdID)
			}
		}
	}

	return ProcessChunkResult{
		AiResponse:     updatedResponse,
		ShouldContinue: true,
		ReasoningDelta: reasoningDelta,
		FinishReason:   finishReason,
	}
}

// StreamAccumulator 是一次流式轮次折叠分片的可变状态；
// 流中途抛错时部分答案与用量仍可读。
type StreamAccumulator struct {
	AiResponse    string
	ReasoningText string
	ToolCallsMap  map[string]*tools.ToolCall
	ToolCallOrder []string
	IndexToIDMap  map[int]string
	InputTokens   int
	OutputTokens  int
	FullUsage     any
	// FirstTokenTime 是首输出 token 到达时间，用于按生成时长折算输出速度。
	FirstTokenTime *int64
	// FinishReason 是 provider 最近报告的结束原因。
	FinishReason *string
}

// ConsumeProviderStreamOptions 是消费 provider 流的选项。
type ConsumeProviderStreamOptions struct {
	AbortSignal      context.Context
	Callbacks        *StreamCallbacks
	IsHeadless       bool
	ModelName        string
	Tools            []apis.ChatCompletionTool
	RequestStartTime int64
	LoopDetector     *loop.LoopDetector
}

// ChunkSource 是逐块读取 provider 流的来源（对应 TS 的 AsyncIterable）。
type ChunkSource interface {
	Next(ctx context.Context) (apis.ChatCompletionChunk, bool, error)
	Close()
}

// streamChunkSource 把通道式 apis.Stream 适配成 ChunkSource。
type streamChunkSource struct {
	stream  apis.Stream[apis.ChatCompletionChunk]
	errRead bool
	err     error
}

func (s *streamChunkSource) Next(ctx context.Context) (apis.ChatCompletionChunk, bool, error) {
	var zero apis.ChatCompletionChunk
	for {
		select {
		case <-ctx.Done():
			return zero, false, ctx.Err()
		case chunk, ok := <-s.stream.Ch:
			if !ok {
				if s.stream.Err != nil && !s.errRead {
					s.errRead = true
					s.err = <-s.stream.Err
				}
				if s.err != nil {
					return zero, false, s.err
				}
				return zero, false, nil
			}
			return chunk, true, nil
		}
	}
}

func (s *streamChunkSource) Close() {}

// ConsumeProviderStream 消费通道式 provider 流。
func ConsumeProviderStream(
	ctx context.Context,
	stream apis.Stream[apis.ChatCompletionChunk],
	state *StreamAccumulator,
	options ConsumeProviderStreamOptions,
) (int, error) {
	return ConsumeProviderIterator(ctx, &streamChunkSource{stream: stream}, state, options)
}

// ConsumeProviderIterator 消费一个 provider 流：逐分片折叠、跟踪用量，abort 时停止。
// 返回已见分片数与流错误。
func ConsumeProviderIterator(
	ctx context.Context,
	source ChunkSource,
	state *StreamAccumulator,
	options ConsumeProviderStreamOptions,
) (int, error) {
	chunkCount := 0
	state.FirstTokenTime = nil
	abortCtx := options.AbortSignal
	if abortCtx == nil {
		abortCtx = ctx
	}
	defer source.Close()

	for {
		if abortCtx.Err() != nil {
			coreutil.SessionLog.Debug("Stream aborted")
			return chunkCount, nil
		}
		chunk, ok, err := source.Next(abortCtx)
		if err != nil {
			return chunkCount, err
		}
		if !ok {
			return chunkCount, nil
		}
		chunkCount++

		// 只记元数据：debug 级别输出完整分片会把整段响应（含工具参数增量）再写一遍盘。
		contentLength := 0
		if len(chunk.Choices) > 0 && chunk.Choices[0].Delta.Content != nil {
			contentLength = len(*chunk.Choices[0].Delta.Content)
		}
		toolCallDeltas := 0
		if len(chunk.Choices) > 0 {
			toolCallDeltas = len(chunk.Choices[0].Delta.ToolCalls)
		}
		coreutil.SessionLog.Debug("Received chunk", map[string]any{
			"chunkCount":     chunkCount,
			"contentLength":  contentLength,
			"toolCallDeltas": toolCallDeltas,
			"hasUsage":       chunk.Usage != nil,
		})

		if chunk.Usage != nil {
			state.InputTokens = chunk.Usage.PromptTokens
			state.OutputTokens = chunk.Usage.CompletionTokens
			state.FullUsage = chunk.Usage
		}

		state.FirstTokenTime = TrackFirstTokenTime(
			state.FirstTokenTime,
			chunk,
			options.RequestStartTime,
			options.ModelName,
			options.Tools,
		)

		result := ProcessChunk(ProcessChunkOptions{
			Chunk:         chunk,
			AiResponse:    state.AiResponse,
			ToolCallsMap:  state.ToolCallsMap,
			IndexToIDMap:  state.IndexToIDMap,
			ToolCallOrder: &state.ToolCallOrder,
			Callbacks:     options.Callbacks,
			IsHeadless:    options.IsHeadless,
			LoopDetector:  options.LoopDetector,
		})
		state.AiResponse = result.AiResponse
		if result.FinishReason != nil {
			state.FinishReason = result.FinishReason
		}
		if result.ReasoningDelta != nil {
			state.ReasoningText += *result.ReasoningDelta
		}
		if !result.ShouldContinue {
			return chunkCount, nil
		}
	}
}

// usagePromptTokens 读取 usage 里的 prompt token 数（camelCase 或 snake_case）。
func usagePromptTokens(usage any) *int {
	return usageTokenField(usage, "promptTokens", "prompt_tokens")
}

// usageCompletionTokens 读取 usage 里的 completion token 数。
func usageCompletionTokens(usage any) *int {
	return usageTokenField(usage, "completionTokens", "completion_tokens")
}

func usageTokenField(usage any, camel string, snake string) *int {
	switch value := usage.(type) {
	case nil:
		return nil
	case core.Usage:
		if camel == "promptTokens" {
			n := value.PromptTokens
			return &n
		}
		n := value.CompletionTokens
		return &n
	case *core.Usage:
		if value == nil {
			return nil
		}
		return usageTokenField(*value, camel, snake)
	case apis.CompletionUsage:
		if camel == "promptTokens" {
			n := value.PromptTokens
			return &n
		}
		n := value.CompletionTokens
		return &n
	case *apis.CompletionUsage:
		if value == nil {
			return nil
		}
		return usageTokenField(*value, camel, snake)
	case map[string]any:
		if v, ok := numberFromAny(value[camel]); ok {
			return &v
		}
		if v, ok := numberFromAny(value[snake]); ok {
			return &v
		}
		return nil
	}
	return nil
}
