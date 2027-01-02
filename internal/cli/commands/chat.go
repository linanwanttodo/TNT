// `tnt chat` / `tnt -p`：交互式 TUI 与无头（headless）运行的统一入口。
// 无头路径不做 Ink（Go 侧为 Bubble Tea）渲染、可在无 TTY 环境运行，并把流式响应、
// 输出 schema 强制、超时截止时间、会话保存失败与终止原因统一折算成退出码。
//
// 来源：extensions/cli/src/commands/chat.ts
package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/agent"
	clicompaction "github.com/linanwanttodo/TNT/internal/cli/compaction"
	"github.com/linanwanttodo/TNT/internal/cli/config"
	clihooks "github.com/linanwanttodo/TNT/internal/cli/hooks"
	clisession "github.com/linanwanttodo/TNT/internal/cli/session"
	"github.com/linanwanttodo/TNT/internal/cli/startup"
	"github.com/linanwanttodo/TNT/internal/cli/subagent"
	"github.com/linanwanttodo/TNT/internal/cli/utils"
	"github.com/linanwanttodo/TNT/internal/core"
	corecommands "github.com/linanwanttodo/TNT/internal/core/commands"
	corecompaction "github.com/linanwanttodo/TNT/internal/core/compaction"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/hooks"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/loop"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/settings"
	"github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/telemetry"
	"github.com/linanwanttodo/TNT/internal/core/util"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
	"github.com/linanwanttodo/TNT/internal/packages/sdk"
)

// ChatHistoryService 是 services.chatHistory 的接口（子批次 17.8 落盘后接线）。
type ChatHistoryService interface {
	GetHistory() []core.ChatHistoryItem
	SetHistory(history []core.ChatHistoryItem)
	Clear()
	AddUserMessage(content core.MessageContent, contextItems []core.ContextItemWithID)
	GetHistoryForLLM(compactionIndex int) []core.ChatHistoryItem
	Compact(compacted []core.ChatHistoryItem, compactionIndex int)
}

// TUIChatOptions 是启动 TUI 的参数。
type TUIChatOptions struct {
	ToolPermissionOverrides config.PermissionOverrides
	MaxSteps                *int
	InitialPrompt           string
	SessionID               string
	Fork                    string
	Config                  string
	Org                     string
	Rule                    []string
	Prompt                  []string
	Resume                  bool
	SkipOnboarding          bool
	HasPipedInput           bool
	FullMode                bool
}

// ChatRuntime 是 chat 命令对进程级服务与界面的接线口。
// 真实实现由 internal/cli/wire 在进程启动时注入（未注入时是测试用的最小路径）。
type ChatRuntime struct {
	InitializeServices func(options ChatOptions, headless, skipOnboarding bool, overrides config.PermissionOverrides) error
	History            ChatHistoryService
	Model              func() (schemas.ModelConfig, apis.BaseLlmApi)
	AssistantConfig    func() (sdk.AssistantConfig, bool)
	AgentPrompt        func() string
	StartTUI           func(options TUIChatOptions) error
	HandleSlash        func(prompt string, assistant sdk.AssistantConfig) (SlashCommandResult, bool)
}

// ChatRuntimeImpl 是当前进程的 chat 接线。
var ChatRuntimeImpl = ChatRuntime{
	Model:           func() (schemas.ModelConfig, apis.BaseLlmApi) { return schemas.ModelConfig{}, nil },
	AssistantConfig: func() (sdk.AssistantConfig, bool) { return nil, false },
	AgentPrompt:     func() string { return "" },
}

// ChatOptions 是 chat 命令的全部选项。
type ChatOptions struct {
	corecommands.ExtendedCommandOptions
	Headless bool
	Resume   bool
	// SessionID 是恢复时打开的具体会话；省略表示最新的根会话。
	SessionID string
	Fork      string
	Format    coreconfig.OutputFormat
	Silent    bool
	// OutputSchema 是无头运行最终答案必须符合的 JSON Schema 文件。
	OutputSchema string
	// MaxSteps 是每轮在截断前允许的模型轮数。
	MaxSteps *int
	// RequestTimeout 是无头请求的秒数上限；0 表示禁用。
	RequestTimeout *int
	// PermissionMode 与 DangerouslySkipPermissions 是权限相关 flag（见 flagProcessor）。
	PermissionMode             string
	DangerouslySkipPermissions bool
	HasPipedInput              bool
	// EventsJSONL 输出脱敏生命周期事件流（与 --format 互斥）。
	EventsJSONL bool
	// FailOnUnverified 在工作被拒绝或就绪未满足时以退出码 3 结束。
	FailOnUnverified bool
	// FullMode 开启全量工具与完整系统提示。
	FullMode bool
}

func settingsReadFullMode() bool {
	enabled, _ := settings.ReadSettingsBoolean("fullMode", "", "")
	return enabled
}

func chatProcessJSONOutput(response string) string {
	trimmed := strings.TrimSpace(response)
	// 什么也没有也仍然是一份报告：包成 JSON 会说“不是合法 JSON”，那是对
	// 不存在文本的断言。
	if trimmed == "" {
		encoded, _ := json.Marshal(map[string]any{"response": "", "status": "success"})
		return string(encoded)
	}
	var parsed any
	if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
		return trimmed
	}
	encoded, _ := json.Marshal(map[string]any{
		"response": trimmed,
		"status":   "success",
		"note":     i18n.T("chatCli.invalidJsonWrapped", nil),
	})
	return string(encoded)
}

// InitializeChatHistory 按 --fork / --resume 准备聊天历史。
func InitializeChatHistory(options ChatOptions) []core.ChatHistoryItem {
	if options.Fork != "" {
		sessionToFork := session.LoadSessionByID(options.Fork)
		if sessionToFork != nil {
			util.Logger.Info(i18n.T("chat.forking", nil))
			newSession := session.StartNewSession(sessionToFork.History)
			return newSession.History
		}
		util.Logger.Error(i18n.T("chatCli.sessionNotFound", map[string]any{"id": options.Fork}), nil)
		coreutils.GracefulExit(1)
	}
	if options.Resume {
		loaded := session.LoadSession()
		if loaded != nil {
			util.Logger.Info(i18n.T("chat.resuming", nil))
			return loaded.History
		}
		util.Logger.Info(i18n.T("chat.noPreviousSession", nil))
	}
	return []core.ChatHistoryItem{}
}

// handleManualCompaction 执行一次手动压缩。
func handleManualCompaction(
	chatHistory []core.ChatHistoryItem,
	model schemas.ModelConfig,
	llmAPI apis.BaseLlmApi,
	isHeadless bool,
) processMessageResult {
	if !isHeadless {
		coreutils.Log(i18n.T("chat.compacting", nil))
	}
	historyService := ChatRuntimeImpl.History
	compactionResult, err := clicompaction.CompactHistoryOnce(historyService.GetHistory(), chatModelConfigToUtils(model), llmAPI,
		func(compacted []core.ChatHistoryItem, compactionIndex int) {
			historyService.Compact(compacted, compactionIndex)
		}, nil)
	if err != nil {
		errorMsg := i18n.T("chatCli.compactionError", map[string]any{"message": coreutils.FormatError(err)})
		if isHeadless {
			encoded, _ := json.Marshal(map[string]any{"status": "error", "message": errorMsg})
			startup.SafeStdout(string(encoded) + "\n")
		} else {
			coreutils.Error(errorMsg)
		}
		return processMessageResult{}
	}
	if isHeadless {
		encoded, _ := json.Marshal(map[string]any{
			"status":        "success",
			"message":       i18n.T("chatCli.compacted", nil),
			"historyLength": len(historyService.GetHistory()),
		})
		startup.SafeStdout(string(encoded) + "\n")
	} else {
		coreutils.Log(i18n.T("chat.compacted", nil))
	}
	index := compactionResult.CompactionIndex
	return processMessageResult{HasCompactionIndex: true, CompactionIndex: &index}
}

type streamingResponseResult struct {
	Text              string
	DeadlineSeconds   int
	TimedOut          bool
	TerminationReason *loop.TerminationReason
	TerminationNotice *string
	Readiness         *loop.FinalReadiness
}

// getStreamingResponse 发起一轮引擎对话并持有无头截止时间。
func getStreamingResponse(
	compactionIndex *int,
	model schemas.ModelConfig,
	llmAPI apis.BaseLlmApi,
	turnBudgetLimits *loop.TurnBudgetLimits,
	extraCallbacks *stream.StreamCallbacks,
	timeoutSeconds *int,
) (streamingResponseResult, error) {
	ctx, cancelCause := context.WithCancelCause(context.Background())
	cancel := func() { cancelCause(loop.RequestTimeoutAbort) }
	// 截断说明被捕获而不是只打日志：被截断的轮次仍返回可用文本，调用方要据此标注不完整。
	var truncationNotice *string
	var terminationReason *loop.TerminationReason
	var readiness *loop.FinalReadiness
	callbacks := &stream.StreamCallbacks{}
	if extraCallbacks != nil {
		*callbacks = *extraCallbacks
	}
	callbacks.OnTurnTerminated = func(reason loop.TerminationReason, detail *stream.TurnTerminatedDetail) {
		captured := reason
		terminationReason = &captured
		if detail != nil {
			truncationNotice = detail.Notice
			if detail.Readiness != nil {
				readiness = detail.Readiness
			}
		}
		if extraCallbacks != nil && extraCallbacks.OnTurnTerminated != nil {
			extraCallbacks.OnTurnTerminated(reason, detail)
		}
	}

	history := session.RequestHistory(historyForLLM(compactionIndex))

	envTimeout := os.Getenv("TNT_HEADLESS_TIMEOUT")
	deadlineSeconds := ResolveTimeoutSeconds(&envTimeout)
	// flag 胜过环境变量；两者都没有时由默认值兜底。
	if timeoutSeconds != nil {
		deadlineSeconds = *timeoutSeconds
	}
	timedOut := false
	cancelTimeout := ArmTimeout(cancel, deadlineSeconds, func() { timedOut = true })

	var response string
	var turnErr error
	func() {
		defer cancelTimeout()
		response, turnErr = session.RunAgentTurn(session.AgentTurnOptions{
			ChatHistory:      history,
			Model:            model,
			LLMAPI:           llmAPI,
			Context:          ctx,
			Callbacks:        callbacks,
			TurnBudgetLimits: turnBudgetLimits,
		})
	}()

	if timedOut {
		startup.SafeStderr(fmt.Sprintf("\n[%s]\n", i18n.T("chat.timedOut", map[string]any{"seconds": deadlineSeconds})))
	}
	if truncationNotice != nil && *truncationNotice != "" {
		startup.SafeStderr(fmt.Sprintf("\n[%s]\n", *truncationNotice))
	}
	return streamingResponseResult{
		Text:              response,
		DeadlineSeconds:   deadlineSeconds,
		TimedOut:          timedOut,
		TerminationReason: terminationReason,
		TerminationNotice: truncationNotice,
		Readiness:         readiness,
	}, turnErr
}

// chatModelConfigToUtils 把 config-yaml 的模型配置转成 tokenizer 使用的最小视图。
func chatModelConfigToUtils(model schemas.ModelConfig) coreutils.ModelConfig {
	out := coreutils.ModelConfig{
		Name:          model.Name,
		Model:         model.Model,
		Provider:      model.Provider,
		ContextLength: model.ContextLength,
		MaxTokens:     model.MaxTokens,
	}
	if model.DefaultCompletionOptions != nil {
		out.DefaultCompletionOptions = &coreutils.ModelCompletionOptions{
			ContextLength: model.DefaultCompletionOptions.ContextLength,
			MaxTokens:     model.DefaultCompletionOptions.MaxTokens,
		}
	}
	return out
}

func historyForLLM(compactionIndex *int) []core.ChatHistoryItem {
	historyService := ChatRuntimeImpl.History
	if historyService == nil {
		return []core.ChatHistoryItem{}
	}
	if compactionIndex != nil {
		return historyService.GetHistoryForLLM(*compactionIndex)
	}
	return historyService.GetHistory()
}

// 处理并输出响应：事件流已经带过文本，运行结束时 result 行也会重复最终答案，
// 再打印一遍会在逐行解析的流里留下裸文本行。
func processAndOutputResponse(
	finalResponse string,
	isHeadless bool,
	silent bool,
	format coreconfig.OutputFormat,
	boundedNotice *string,
	state *HeadlessRunState,
	eventsJSONL bool,
) {
	if format == coreconfig.OutputFormatStreamJSON || eventsJSONL {
		return
	}
	if !isHeadless {
		return
	}
	processedResponse := finalResponse
	if silent {
		processedResponse = utils.StripThinkTags(processedResponse)
	}
	if format == coreconfig.OutputFormatAgent {
		if strings.TrimSpace(processedResponse) != "" {
			startup.SafeStdout(formatAgentResponse(processedResponse) + "\n")
		}
		return
	}
	if format == coreconfig.OutputFormatJSON {
		// 消费者会把这种格式直接喂给解析器，所以 stdout 永远是一份文档；
		// 有界运行在文档里写 error，而不是静默。
		var payload string
		if boundedNotice != nil {
			object := map[string]any{
				"response": processedResponse,
				"status":   "error",
				"error":    *boundedNotice,
			}
			if state != nil {
				addHeadlessMeta(object, state.Denials(), state.Readiness())
			}
			encoded, _ := json.Marshal(object)
			payload = string(encoded)
		} else {
			payload = chatProcessJSONOutput(processedResponse)
			if state != nil {
				payload = state.EnrichJSONOutput(payload)
			}
		}
		startup.SafeStdout(payload + "\n")
		return
	}
	if strings.TrimSpace(processedResponse) != "" {
		startup.SafeStdout(processedResponse + "\n")
	}
}

// handleAutoCompaction 为无头模式做自动压缩，并按格式输出进度行。
func handleAutoCompaction(
	chatHistory []core.ChatHistoryItem,
	model schemas.ModelConfig,
	llmAPI apis.BaseLlmApi,
	isHeadless bool,
	format coreconfig.OutputFormat,
) *int {
	callbacks := &stream.AutoCompactionCallbacks{
		OnSystemMessage: func(message string) {
			lowered := strings.ToLower(message)
			switch {
			case strings.Contains(message, "Auto-compacting") || strings.Contains(message, "Approaching") ||
				strings.Contains(lowered, "auto-compacting") || strings.Contains(lowered, "approaching"):
				if !isHeadless {
					coreutils.Log("\n" + message)
				} else if format == coreconfig.OutputFormatJSON {
					usageModel := chatModelConfigToUtils(model)
					usage := coreutils.CalculateContextUsagePercentage(
						coreutils.CountChatHistoryTokens(historyForLLM(nil), usageModel), usageModel)
					encoded, _ := json.Marshal(map[string]any{
						"status":       "info",
						"message":      i18n.T("chatCli.autoCompacting", nil),
						"contextUsage": fmt.Sprintf("%d%%", usage),
					})
					startup.SafeStdout(string(encoded) + "\n")
				}
			case strings.Contains(message, "✓"):
				if !isHeadless {
					coreutils.Log(message)
				} else if format == coreconfig.OutputFormatJSON {
					encoded, _ := json.Marshal(map[string]any{
						"status":  "success",
						"message": i18n.T("chatCli.autoCompacted", nil),
					})
					startup.SafeStdout(string(encoded) + "\n")
				}
			case strings.Contains(message, "Warning:"):
				if !isHeadless {
					coreutils.Error(message)
					coreutils.Log(i18n.T("chat.compactionSkipped", nil))
				} else if format == coreconfig.OutputFormatJSON {
					encoded, _ := json.Marshal(map[string]any{
						"status":  "warning",
						"message": i18n.T("chatCli.autoCompactionFailed", nil),
					})
					startup.SafeStdout(string(encoded) + "\n")
				}
			}
		},
	}
	result := stream.HandleAutoCompaction(context.Background(), chatHistory, model, llmAPI, stream.AutoCompactionOptions{
		IsHeadless: isHeadless,
		Format:     format,
		Callbacks:  callbacks,
	})
	if ChatRuntimeImpl.History != nil {
		ChatRuntimeImpl.History.SetHistory(result.ChatHistory)
	}
	return result.CompactionIndex
}

// handleTitleGeneration 在第一条助手回复后生成并更新会话标题。
func handleTitleGeneration(assistantResponse string, llmAPI apis.BaseLlmApi, model schemas.ModelConfig) {
	if assistantResponse == "" {
		return
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			util.Logger.Debug("Session title generation failed:", map[string]any{"error": fmt.Sprint(recovered)})
		}
	}()
	current := session.GetCurrentSession()
	title := clisession.TitleSessionIfUntitled(context.Background(), clisession.TitleSessionOptions{
		Session:           &current,
		AssistantResponse: assistantResponse,
		LlmAPI:            llmAPI,
		Model:             model,
	})
	if title != nil && *title != "" {
		util.Logger.Debug("Generated session title:", map[string]any{"title": *title})
	}
}

// ProcessMessageOptions 是一轮消息处理的参数。
type ProcessMessageOptions struct {
	UserInput              string
	ChatHistory            []core.ChatHistoryItem
	Model                  schemas.ModelConfig
	LLMAPI                 apis.BaseLlmApi
	IsHeadless             bool
	Format                 coreconfig.OutputFormat
	Silent                 bool
	CompactionIndex        *int
	FirstAssistantResponse bool
	// OutputSchema 是最终答案必须符合的 JSON Schema（nil 表示未启用）。
	OutputSchema any
	// MaxSteps 传给循环，让 CLI 给轮次设上限。
	MaxSteps *int
	// TimeoutSeconds 是无头截止秒数；nil 时由环境设置决定。
	TimeoutSeconds *int
	// State 收集权限拒绝与就绪缺口；nil 表示不收集。
	State *HeadlessRunState
	// Events 是 --events-jsonl 的事件流写出器；nil 表示不启用。
	Events *EventsJSONLSink
}

type processMessageResult struct {
	CompactionIndex    *int
	FinalText          *string
	BoundedNotice      *string
	TerminationReason  *loop.TerminationReason
	Readiness          *loop.FinalReadiness
	HasCompactionIndex bool
	SaveFailed         bool
}

// requestSchemaRepair 为不符合 --output-schema 的答案做一次有界修复调用；
// 与标题请求一样是旁路调用，不进会话历史。
func requestSchemaRepair(
	llmAPI apis.BaseLlmApi,
	model schemas.ModelConfig,
	invalidText string,
	errorsList []string,
	schema any,
) (string, error) {
	schemaJSON, _ := json.MarshalIndent(schema, "", "  ")
	errorLines := make([]string, 0, len(errorsList))
	for _, item := range errorsList {
		errorLines = append(errorLines, "- "+item)
	}
	response, err := llmAPI.ChatCompletionNonStream(context.Background(), apis.ChatCompletionCreateParams{
		Model: model.Model,
		Messages: []apis.ChatCompletionMessageParam{
			{
				Role:    "system",
				Content: "You fix JSON responses so that they conform to a JSON Schema. Reply with only the corrected JSON document.",
			},
			{
				Role: "user",
				Content: fmt.Sprintf("JSON Schema:\n%s\n\nResponse to fix:\n%s\n\nProblems found:\n%s",
					string(schemaJSON), invalidText, strings.Join(errorLines, "\n")),
			},
		},
		Stream: false,
		// TS 调用显式带 stream:false（commands/chat.ts），omitempty 会丢字段。
		Extra: map[string]any{"stream": false},
	})
	if err != nil {
		return "", err
	}
	return firstChoiceContent(response), nil
}

func firstChoiceContent(response *apis.ChatCompletion) string {
	if response == nil || len(response.Choices) == 0 {
		return ""
	}
	content := response.Choices[0].Message.Content
	if content == nil {
		return ""
	}
	return *content
}

func processMessage(options ProcessMessageOptions) (processMessageResult, error) {
	compactionIndex := options.CompactionIndex
	prompt := options.UserInput
	result := processMessageResult{CompactionIndex: compactionIndex}

	// 以斜杠开头的提示词是命令而不是文本。终端一直这样分发；无头运行请求 /help
	// 或 /cost 时应当拿到答案，而不是为这个词发起模型调用。需要选择器的命令
	// 会被报告，而不是被静默吞掉。
	if ChatRuntimeImpl.AssistantConfig != nil && ChatRuntimeImpl.HandleSlash != nil {
		if assistant, ok := ChatRuntimeImpl.AssistantConfig(); ok && assistant != nil {
			if commandResult, handled := ChatRuntimeImpl.HandleSlash(prompt, assistant); handled {
				outcome := ClassifySlashResult(commandResult)
				switch outcome.Kind {
				case "compact":
					return handleManualCompaction(options.ChatHistory, options.Model, options.LLMAPI, options.IsHeadless), nil
				case "clear":
					if ChatRuntimeImpl.History != nil {
						ChatRuntimeImpl.History.Clear()
					}
					text := i18n.T("chat.commandCleared", nil)
					result.FinalText = &text
					return result, nil
				case "exit":
					text := i18n.T("session.goodbye", nil)
					result.FinalText = &text
					return result, nil
				case "print":
					text := outcome.Output
					result.FinalText = &text
					return result, nil
				case "prompt":
					prompt = outcome.Prompt
				case "unsupported":
					text := i18n.T("chat.commandNeedsTui", map[string]any{"command": strings.TrimSpace(prompt)})
					result.FinalText = &text
					return result, nil
				}
			}
		}
	}

	// 记录用户提示（遥测只在开启时记录正文）。
	telemetry.TelemetryServiceInstance.LogUserPrompt(len(prompt), prompt)

	// 在加入用户消息之前判断是否需要自动压缩。
	if compactionIndexResult := handleAutoCompaction(options.ChatHistory, options.Model, options.LLMAPI, options.IsHeadless, options.Format); compactionIndexResult != nil {
		compactionIndex = compactionIndexResult
		result.CompactionIndex = compactionIndexResult
		result.HasCompactionIndex = true
	}

	// 提示词里的 `@path` 是用户指向代码，这里展开为上下文；否则
	// `tnt -p "@src/x.ts why does this fail"` 会让模型读到字面 token。
	mentions := agent.ExpandMentions(context.Background(), prompt, "", nil)
	if ChatRuntimeImpl.History != nil {
		ChatRuntimeImpl.History.AddUserMessage(agent.ContentWithAttachments(prompt, mentions.Attachments), mentions.ContextItems)
	}

	if session.ShouldAutoCheckpoint() {
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					util.Logger.Warn("Could not create a workspace checkpoint", map[string]any{"error": fmt.Sprint(recovered)})
				}
			}()
			turnIndex := 0
			for _, item := range historyForLLM(nil) {
				if item.Message.Role == "user" {
					turnIndex++
				}
			}
			current := session.GetCurrentSession()
			cwd, _ := os.Getwd()
			_, _ = session.CreateWorkspaceCheckpoint(session.CreateWorkspaceCheckpointOptions{
				SessionID:    current.SessionID,
				WorkspaceDir: cwd,
				TurnIndex:    turnIndex,
				Label:        i18n.T("chatCli.checkpointLabel", map[string]any{"turn": turnIndex}),
			})
		}()
	}

	if !options.IsHeadless {
		coreutils.Log("\nAssistant:")
	}

	// stream-json 模式下每个值得注意的事件都立刻变成一行 NDJSON，
	// CI 任务可以边看边跟，而不是最后读一坨。
	extraCallbacks := &stream.StreamCallbacks{}
	if options.Events != nil {
		eventCallbacks := options.Events.Callbacks()
		extraCallbacks = &eventCallbacks
	}
	if options.Format == coreconfig.OutputFormatStreamJSON {
		callbacks := CreateStreamJsonCallbacks(func(line string) { startup.SafeStdout(line) })
		extraCallbacks = &callbacks
	}
	if options.State != nil {
		existing := extraCallbacks.OnToolPermissionDenied
		extraCallbacks.OnToolPermissionDenied = func(toolName, toolCallID, code string) {
			if existing != nil {
				existing(toolName, toolCallID, code)
			}
			options.State.NoteDenial(toolName, toolCallID, code)
		}
	}

	var turnBudgetLimits *loop.TurnBudgetLimits
	if options.MaxSteps != nil {
		turnBudgetLimits = &loop.TurnBudgetLimits{MaxSteps: options.MaxSteps}
	}

	streamed, streamErr := getStreamingResponse(
		compactionIndex,
		options.Model,
		options.LLMAPI,
		turnBudgetLimits,
		extraCallbacks,
		options.TimeoutSeconds,
	)
	if streamErr != nil {
		if !options.IsHeadless {
			errorText := coreutils.FormatError(streamErr)
			if options.Model.Provider == "anthropic" {
				errorText = coreutils.FormatAnthropicError(streamErr)
			}
			util.Logger.Error("\nError: "+errorText, streamErr)
			historyEncoded, _ := json.MarshalIndent(historyForLLM(nil), "", "  ")
			util.Logger.Info("Chat history:\n" + string(historyEncoded))
		}
		// 无头模式把错误原样上抛给主错误处理器，保留遥测清理等下游逻辑。
		return result, streamErr
	}

	if streamed.Readiness != nil {
		result.Readiness = streamed.Readiness
		if options.State != nil {
			options.State.SetReadiness(streamed.Readiness)
		}
	}
	finalResponse := streamed.Text
	// 有界运行就是没有正常结束的轮次：墙钟触发，或循环因自身原因停下。
	// 超时文案保持具体；其它截断沿用流已经打到 stderr 的说明。
	truncated := streamed.TimedOut ||
		(streamed.TerminationReason != nil && !loop.IsNormalTermination(*streamed.TerminationReason))
	var boundedNotice *string
	if streamed.TimedOut {
		text := i18n.T("chat.timedOut", map[string]any{"seconds": streamed.DeadlineSeconds})
		boundedNotice = &text
	} else if truncated {
		if streamed.TerminationNotice != nil && *streamed.TerminationNotice != "" {
			boundedNotice = streamed.TerminationNotice
		} else if streamed.TerminationReason != nil {
			boundedNotice = loop.DescribeTermination(*streamed.TerminationReason, &loop.TerminationDetail{MaxSteps: options.MaxSteps})
		}
	}

	// 要求 schema 形状答案的运行在答案符合前不算完成：一轮修复，然后失败；
	// 有界运行已经放弃，再花模型调用就是在截止时间后做无界工作。
	if !truncated && options.OutputSchema != nil && strings.TrimSpace(finalResponse) != "" {
		repaired, err := EnforceOutputSchema(finalResponse, options.OutputSchema,
			func(invalidText string, errorsList []string) (string, error) {
				return requestSchemaRepair(options.LLMAPI, options.Model, invalidText, errorsList, options.OutputSchema)
			})
		if err != nil {
			return result, err
		}
		finalResponse = repaired
	}

	// 第一条助手回复后生成会话标题。
	if !truncated && options.FirstAssistantResponse && strings.TrimSpace(finalResponse) != "" {
		handleTitleGeneration(finalResponse, options.LLMAPI, options.Model)
	}

	// 每次成功响应都在打印前保存会话，让写入失败能在同一次运行里把 JSON 结果变成错误。
	session.UpdateSessionHistory(historyForLLM(nil))
	saveFailure := session.GetLastSessionSaveFailure()
	var saveNotice *string
	if saveFailure != nil {
		text := i18n.T("session.saveFailedStatus", map[string]any{"reason": saveFailure.Message})
		saveNotice = &text
	}
	notice := boundedNotice
	if notice == nil {
		notice = saveNotice
	}

	processAndOutputResponse(finalResponse, options.IsHeadless, options.Silent, options.Format, notice, options.State, options.Events != nil)

	final := finalResponse
	result.FinalText = &final
	result.BoundedNotice = notice
	result.TerminationReason = streamed.TerminationReason
	result.SaveFailed = saveFailure != nil
	return result, nil
}

func settingsDefaultMode() string {
	settings := coreconfig.LoadSettings("")
	if value, ok := settings["defaultMode"].(string); ok {
		return value
	}
	return ""
}

func runHeadlessMode(prompt *string, options ChatOptions) error {
	processed, err := config.ProcessCommandFlags(config.CommandFlagOptions{
		PermissionMode:             options.PermissionMode,
		Mode:                       options.Mode,
		Allow:                      options.Allow,
		Ask:                        options.Ask,
		Exclude:                    options.Exclude,
		Readonly:                   options.Readonly,
		Auto:                       options.Auto,
		DangerouslySkipPermissions: options.DangerouslySkipPermissions,
	}, settingsDefaultMode())
	if err != nil {
		return err
	}
	for _, warning := range processed.Warnings {
		fmt.Fprintln(os.Stderr, warning)
	}

	permissionMode := settingsDefaultMode()
	if processed.Mode != nil {
		permissionMode = string(*processed.Mode)
	}
	if permissionMode == "" {
		permissionMode = "default"
	}
	runState := NewHeadlessRunState(permissionMode)
	var eventsSink *EventsJSONLSink
	if options.EventsJSONL {
		eventsSink = NewEventsJSONLSink(func(line string) { startup.SafeStdout(line) })
	}

	// 在服务启动前加载，坏文件几秒内失败，而不是选完模型建好会话后才发现。
	var outputSchema any
	var schemaNote *string
	if options.OutputSchema != "" {
		loaded, err := LoadOutputSchema(options.OutputSchema)
		if err != nil {
			return err
		}
		outputSchema = loaded
		note := DescribeSchemaForPrompt(loaded)
		schemaNote = &note
	}

	if ChatRuntimeImpl.InitializeServices != nil {
		if err := ChatRuntimeImpl.InitializeServices(options, true, false, processed.PermissionOverrides); err != nil {
			return err
		}
	}
	if options.FullMode || settingsReadFullMode() {
		session.SetSessionFullMode(true)
	}

	var model schemas.ModelConfig
	var llmAPI apis.BaseLlmApi
	if ChatRuntimeImpl.Model != nil {
		model, llmAPI = ChatRuntimeImpl.Model()
	}
	if model.Model == "" && model.Name == "" {
		return fmt.Errorf("%s", i18n.T("cli.noModelsFound", nil))
	}
	if llmAPI == nil {
		return fmt.Errorf("%s", i18n.T("cli.noApiClient", nil))
	}

	chatHistory := InitializeChatHistory(options)
	var compactionIndex *int
	if options.Resume || options.Fork != "" {
		if ChatRuntimeImpl.History != nil {
			ChatRuntimeImpl.History.SetHistory(chatHistory)
		}
		compactionIndex = corecompaction.FindCompactionIndex(chatHistory)
	}

	// 生命周期 hook 在无头运行里同样触发，让 CI 任务的 hooks.json 看到与 TUI 相同的事件。
	sessionStartSource := hooks.SessionStartSourceStartup
	if options.Resume {
		sessionStartSource = hooks.SessionStartSourceResume
	}
	hooks.FireSessionStart(context.Background(), sessionStartSource, model.Model)

	agentPrompt := ""
	if ChatRuntimeImpl.AgentPrompt != nil {
		agentPrompt = ChatRuntimeImpl.AgentPrompt()
	}
	promptText := ""
	if prompt != nil {
		promptText = *prompt
	}
	combinedPrompt := utils.PrependPrompt(agentPrompt, promptText)
	initialUserInput := utils.ProcessAndCombinePrompts(options.Prompt, combinedPrompt)

	// 关键校验：无头模式必须真的有提示词文本，否则无 TTY 环境会挂在 question()。
	// 在合并完所有提示（含 agent 文件）之后检查；恢复/分叉允许空提示。
	if strings.TrimSpace(initialUserInput) == "" {
		if options.Resume || options.Fork != "" {
			if options.Format == coreconfig.OutputFormatStreamJSON {
				startup.SafeStdout(StreamJsonResultLine("", session.GetSessionUsage(), runState.resultMeta()))
			}
			if eventsSink != nil {
				eventsSink.RunDone(true, runState.DurationMS(), 0, session.GetSessionUsage(), len(runState.Denials()), runState.Readiness())
			}
			hooks.FireSessionEnd(context.Background(), hooks.SessionEndReasonOther)
			coreutils.GracefulExit(0)
			return nil
		}
		return fmt.Errorf("%s", i18n.T("cli.headlessNeedsPrompt", nil))
	}

	isFirstMessage := true
	var acceptedText *string
	var boundedNotice *string
	var terminationReason *loop.TerminationReason
	for {
		// 无头模式下不再向用户要输入。
		if !isFirstMessage && options.Headless {
			break
		}
		userInput := ""
		if isFirstMessage && initialUserInput != "" {
			userInput = initialUserInput
		} else {
			answer, err := coreutils.Question("\nYou: ")
			if err != nil {
				return err
			}
			userInput = answer
		}
		isFirstTurn := isFirstMessage
		isFirstMessage = false

		// UserPromptSubmit hook 可以阻止提示或前置上下文，与 TUI 同一契约。
		effectiveInput := userInput
		promptHook := hooks.FireUserPromptSubmit(context.Background(), userInput)
		if promptHook.Blocked {
			reason := promptHook.BlockReason
			if reason == "" {
				reason = i18n.T("chat.blockedByPromptHook", nil)
			}
			startup.SafeStderr(i18n.T("chatCli.errorPrefix", map[string]any{"message": reason}) + "\n")
			hooks.FireSessionEnd(context.Background(), hooks.SessionEndReasonOther)
			coreutils.GracefulExit(1)
			return nil
		}
		// 会话注记在前，然后提示注记，再是变动的文件：三者都是给模型的上下文，
		// 用户自己的文本留在最后。
		contextBudget := clicompaction.DescribeContextBudget(chatHistory, chatModelConfigToUtils(model))
		hookNotes := []string{hooks.TakeSessionStartContext()}
		if promptHook.AdditionalContext != "" {
			hookNotes = append(hookNotes, promptHook.AdditionalContext)
		}
		if changed, ok := agent.DescribeChangedFiles(); ok {
			hookNotes = append(hookNotes, changed)
		}
		if contextBudget != nil && *contextBudget != "" {
			hookNotes = append(hookNotes, *contextBudget)
		}
		hookNotes = append(hookNotes, subagent.RuntimeContextNote(subagent.RuntimeContextNoteInput{Model: &model}))
		if note, ok := agent.TakeExplorationNote(); ok {
			hookNotes = append(hookNotes, note)
		}
		if schemaNote != nil {
			hookNotes = append(hookNotes, *schemaNote)
		}
		nonEmptyNotes := make([]string, 0, len(hookNotes))
		for _, note := range hookNotes {
			if strings.TrimSpace(note) != "" {
				nonEmptyNotes = append(nonEmptyNotes, note)
			}
		}
		effectiveInput = coreutils.ComposeServedPrompt(userInput, nonEmptyNotes)

		result, err := processMessage(ProcessMessageOptions{
			UserInput:              effectiveInput,
			ChatHistory:            chatHistory,
			Model:                  model,
			LLMAPI:                 llmAPI,
			IsHeadless:             true,
			Format:                 options.Format,
			Silent:                 options.Silent,
			CompactionIndex:        compactionIndex,
			FirstAssistantResponse: isFirstTurn && !options.Resume,
			OutputSchema:           outputSchema,
			MaxSteps:               options.MaxSteps,
			TimeoutSeconds:         options.RequestTimeout,
			State:                  runState,
			Events:                 eventsSink,
		})
		if err != nil {
			if eventsSink != nil {
				eventsSink.RunDone(false, runState.DurationMS(), 0, session.GetSessionUsage(), len(runState.Denials()), runState.Readiness())
			}
			return err
		}
		if result.HasCompactionIndex {
			compactionIndex = result.CompactionIndex
		}
		if result.FinalText != nil {
			acceptedText = result.FinalText
		}
		if result.BoundedNotice != nil {
			boundedNotice = result.BoundedNotice
		}
		if result.TerminationReason != nil {
			terminationReason = result.TerminationReason
		}
	}

	history := historyForLLM(nil)
	var lastAssistantText *string
	for index := len(history) - 1; index >= 0; index-- {
		item := history[index]
		if item.Message.Role == "assistant" {
			if text, ok := item.Message.Content.(string); ok {
				lastAssistantText = &text
			}
			break
		}
	}
	answeredText := acceptedText
	if answeredText == nil {
		answeredText = lastAssistantText
	}
	meta := runState.resultMeta()
	if options.Format == coreconfig.OutputFormatStreamJSON {
		if boundedNotice != nil {
			startup.SafeStdout(StreamJsonErrorLine(*boundedNotice, meta))
		} else {
			text := ""
			if answeredText != nil {
				text = *answeredText
			}
			startup.SafeStdout(StreamJsonResultLine(text, session.GetSessionUsage(), meta))
		}
	}
	if eventsSink != nil {
		eventsSink.RunDone(boundedNotice == nil, runState.DurationMS(), 1, session.GetSessionUsage(), len(runState.Denials()), runState.Readiness())
	}
	if options.Format == "" && len(runState.Denials()) > 0 {
		startup.SafeStderr(formatDenialWarning(runState.Denials()))
	}
	answered := ""
	if answeredText != nil {
		answered = *answeredText
	}
	hooks.FireStop(context.Background(), answered)
	hooks.FireSessionEnd(context.Background(), hooks.SessionEndReasonOther)
	clihooks.RunCompletionNotify(answered, clihooks.RunCompletionNotifyOptions{})

	// 无头运行结束即退出；有界运行算失败运行，状态码由原因决定，所有截断
	// 以同样方式报告。会话写不下来也算失败运行：答案仍然打印，但调用方要知道没保存。
	saveFailure := session.GetLastSessionSaveFailure()
	if saveFailure != nil {
		startup.SafeStderr(i18n.T("session.saveFailedStatus", map[string]any{"reason": saveFailure.Message}) + "\n")
	}
	exitCode := HeadlessExitCode(terminationReason, saveFailure != nil, runState.Readiness(), runState.Denials(), options.FailOnUnverified)
	coreutils.GracefulExit(exitCode)
	return nil
}

// onboardingConfigPath 把未指定的 --config 保持为 nil，
// 与 TS 的 options.config（undefined）一致，否则首次运行向导不会触发。
func onboardingConfigPath(config string) *string {
	if config == "" {
		return nil
	}
	return &config
}

// Chat 运行一次对话：无头或交互式 TUI。
func Chat(prompt *string, options ChatOptions) error {
	coreutils.SuppressConsoleInfo(options.Headless)
	coreutils.ConfigureLogger(options.Headless)

	telemetry.TelemetryServiceInstance.RecordSessionStart()
	telemetry.TelemetryServiceInstance.StartActiveTime()
	defer telemetry.TelemetryServiceInstance.StopActiveTime()

	defer func() {
		if recovered := recover(); recovered != nil {
			handleChatError(prompt, options, fmt.Errorf("%v", recovered))
		}
	}()

	if options.Headless {
		util.Logger.Debug("Running in headless mode (TTY-less compatible)", nil)
		if err := runHeadlessMode(prompt, options); err != nil {
			handleChatError(prompt, options, err)
		}
		return nil
	}

	processed, err := config.ProcessCommandFlags(config.CommandFlagOptions{
		PermissionMode:             options.PermissionMode,
		Mode:                       options.Mode,
		Allow:                      options.Allow,
		Ask:                        options.Ask,
		Exclude:                    options.Exclude,
		Readonly:                   options.Readonly,
		Auto:                       options.Auto,
		DangerouslySkipPermissions: options.DangerouslySkipPermissions,
	}, settingsDefaultMode())
	if err != nil {
		handleChatError(prompt, options, err)
		return nil
	}
	for _, warning := range processed.Warnings {
		fmt.Fprintln(os.Stderr, warning)
	}
	if err := startup.InitializeWithOnboarding(onboardingConfigPath(options.Config)); err != nil {
		handleChatError(prompt, options, err)
		return nil
	}
	if ChatRuntimeImpl.InitializeServices != nil {
		if err := ChatRuntimeImpl.InitializeServices(options, false, true, processed.PermissionOverrides); err != nil {
			handleChatError(prompt, options, err)
			return nil
		}
	}
	agentPrompt := ""
	if ChatRuntimeImpl.AgentPrompt != nil {
		agentPrompt = ChatRuntimeImpl.AgentPrompt()
	}
	promptText := ""
	if prompt != nil {
		promptText = *prompt
	}
	initialPrompt := utils.PrependPrompt(agentPrompt, promptText)
	if ChatRuntimeImpl.StartTUI == nil {
		return fmt.Errorf("TUI is not available yet")
	}
	return ChatRuntimeImpl.StartTUI(TUIChatOptions{
		InitialPrompt:           initialPrompt,
		Resume:                  options.Resume,
		SessionID:               options.SessionID,
		Fork:                    options.Fork,
		MaxSteps:                options.MaxSteps,
		Config:                  options.Config,
		Org:                     options.Org,
		Rule:                    options.Rule,
		Prompt:                  options.Prompt,
		ToolPermissionOverrides: processed.PermissionOverrides,
		SkipOnboarding:          true,
		HasPipedInput:           options.HasPipedInput,
		FullMode:                options.FullMode || settingsReadFullMode(),
	})
}

func handleChatError(_ *string, options ChatOptions, err error) {
	if options.Headless {
		if options.Format == coreconfig.OutputFormatAgent {
			message := ansiEscapePattern.ReplaceAllString(err.Error(), "")
			startup.SafeStderr(startup.AgentPrefix() + "error: " + message + "\n")
		} else {
			encoded, _ := json.Marshal(map[string]any{
				"status":  "error",
				"message": err.Error(),
			})
			startup.SafeStderr(string(encoded) + "\n")
		}
		if options.Format == coreconfig.OutputFormatStreamJSON {
			startup.SafeStdout(StreamJsonErrorLine(err.Error(), ResultMeta{}))
		}
	} else {
		coreutils.Error(startup.AgentPrefix() + i18n.T("chatCli.fatalPrefix", map[string]any{"message": coreutils.FormatError(err)}))
	}
	telemetry.TelemetryServiceInstance.StopActiveTime()
	coreutils.GracefulExit(1)
}
