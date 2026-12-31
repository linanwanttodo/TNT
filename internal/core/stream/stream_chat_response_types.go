// 流式响应引擎的公共类型：回调面、单轮流覆盖项与默认补全参数。
//
// 来源：core/stream/streamChatResponse.types.ts
package stream

import (
	"context"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/loop"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func nowMs() int64 { return time.Now().UnixMilli() }

// ToolPermissionRequestDetails 是权限提示之外的附加请求字段。
type ToolPermissionRequestDetails struct {
	ToolCallID       string
	EscalationReason string
}

// ToolOutcomeDetails 是完成一次工具调用时给观察者的附加详情。
type ToolOutcomeDetails struct {
	Arguments map[string]any
	Output    *string
	// Outcome 是运行非正常结束时的说明。
	Outcome *loop.ToolRunOutcome
}

// ToolOutcomeHandler 是工具完成回调；返回的非空文本会附在该工具结果后。
type ToolOutcomeHandler func(toolName string, succeeded bool, err error, details *ToolOutcomeDetails) *string

// ToolCallDelta 是工具调用参数增量事件。
type ToolCallDelta struct {
	ToolCallID   string
	ToolName     string
	ArgumentsStr string
	Fragment     string
}

// ToolStatusUpdate 是工具状态变更事件。
type ToolStatusUpdate struct {
	ToolCallID string
	ToolName   string
	Status     core.ToolStatus
	Result     *string
}

// ToolPermissionResolution 是一次权限提示的结论。
type ToolPermissionResolution struct {
	Approved bool
	TimedOut bool
	Aborted  bool
	Decision *string
}

// TurnTerminatedDetail 是轮次终止时的补充说明。
type TurnTerminatedDetail struct {
	MaxSteps *int
	Notice   *string
	// Readiness 是最终就绪检查未满足时的缺口（当前只在验证失败时出现）。
	Readiness *loop.FinalReadiness
}

// StreamCallbacks 是流式引擎对界面的回调面；所有字段都可选。
type StreamCallbacks struct {
	OnContent func(content string)
	// OnReasoning 是 provider 单独分离的推理增量；界面折叠展示，永不并入答案正文。
	OnReasoning func(delta string)
	// OnReasoningComplete 表示本轮推理结束（哪怕没有正文）。
	OnReasoningComplete func()
	OnContentComplete   func(content string)
	OnToolStart         func(toolName string, toolArgs any, toolCallID string)
	// OnToolCallDelta 是流式工具参数增长事件，parameters 为累计 JSON 文本。
	OnToolCallDelta func(delta ToolCallDelta)
	// OnToolUpdate 是工具状态变更，供渲染完整生命周期的界面使用。
	OnToolUpdate func(update ToolStatusUpdate)
	OnToolResult func(result, toolName string, status core.ToolStatus, toolCallID string, toolArgs any)
	OnToolError  func(errText string, toolName string)
	// OnToolPermissionDenied 报告一次被权限门禁拒绝的调用及其稳定拒绝码。
	OnToolPermissionDenied  func(toolName, toolCallID, code string)
	OnToolPermissionRequest func(
		toolName string,
		toolArgs any,
		requestID string,
		preview []core.PermissionPreview,
		details *ToolPermissionRequestDetails,
	)
	// OnToolPermissionResolved 表示待处理的权限提示已有结论（应答、超时或中止）。
	OnToolPermissionResolved func(requestID string, result ToolPermissionResolution)
	OnSystemMessage          func(message string)
	// OnTailReminder 在每个完成的工具结果上咨询一次；返回文本会作为 <system-reminder>
	// 附在该结果后，随请求尾部发送而不是改变缓存前缀。
	OnTailReminder func(toolName string, argumentsJSON string) *string
	// OnTurnTerminated 在轮次结束时调用并说明原因。
	OnTurnTerminated func(reason loop.TerminationReason, detail *TurnTerminatedDetail)
	// OnRoundBoundary 在轮边界（工具批次已提交、下一请求之前）调用；
	// 界面可在此把排队消息追加进历史，返回 true 表示已追加。
	OnRoundBoundary func(ctx context.Context) (bool, error)
}

// StreamRunOverrides 是委派运行对默认服务的覆盖项；顶层轮次全部留空。
type StreamRunOverrides struct {
	// SystemMessage 是本轮已解析好的系统提示词。
	SystemMessage *string
	// Mode 是轮次开始冻结的权限模式。
	Mode *string
	// IsHeadless 表示本轮是否有交互审批者。
	IsHeadless *bool
	// Permissions 是本轮执行的权限表（委派运行传入收窄后的表）。
	Permissions *permissions.ToolPermissions
	// CanDelegate 表示本轮能否再委派（深度上限为 false）。
	CanDelegate *bool
	// Advertise 是工具清单宣告所用的权限基（委派运行继承父级）。
	Advertise *permissions.AdvertiseBasis
	// PrefixScope 是发送方在客户端前缀记忆里的身份。
	PrefixScope string
	// AgentType 是派发本轮的 agent 名，用于分 agent 用量账本。
	AgentType string
	// SessionID 是本轮拥有的会话 id。
	SessionID string
	// TurnTimeInjector 是轮次时间与运行时提醒的时钟源。
	TurnTimeInjector *coreutil.TurnTimeInjector
}

// DefaultCompletionOptions 是默认补全参数（对应 Partial<ChatCompletionCreateParamsStreaming>）。
type DefaultCompletionOptions struct {
	MaxTokens             *float64
	Temperature           *float64
	FrequencyPenalty      *float64
	PresencePenalty       *float64
	TopP                  *float64
	Reasoning             *bool
	ReasoningEffort       *string
	ReasoningBudgetTokens *float64
}

// reasoningOverrideState 是 /think 钉住的会话推理深度（core/session/reasoningOverride.ts）。
// shortcut: session/reasoningOverride（batch 14）未落盘，先在本包内保存状态；
// 落盘后可改为调用 session 包。
var (
	reasoningOverrideValue    *string
	reasoningOverrideRestored bool
	// ReadSettingsStringHook 读取持久化的设置字符串；宿主接线后由设置文件提供。
	ReadSettingsStringHook = func(key string) string { return "" }
)

// GetReasoningOverride 返回 /think 钉住的深度；nil 表示未设置。
func GetReasoningOverride() *string {
	if reasoningOverrideValue == nil {
		return nil
	}
	value := *reasoningOverrideValue
	return &value
}

// SetReasoningOverride 设置或清除会话推理深度。
func SetReasoningOverride(depth *string) {
	if depth == nil {
		reasoningOverrideValue = nil
		return
	}
	value := *depth
	reasoningOverrideValue = &value
}

// RestoreReasoningOverride 每个进程只从持久化设置恢复一次 /think 的选择。
func RestoreReasoningOverride() {
	if reasoningOverrideRestored {
		return
	}
	reasoningOverrideRestored = true
	persisted := ReadSettingsStringHook("reasoningEffort")
	if persisted == "" {
		return
	}
	if parsed := parseReasoningDepth(persisted); parsed != "" {
		value := parsed
		reasoningOverrideValue = &value
	}
}

// parseReasoningDepth 解析 /think 参数；未知返回空串。
func parseReasoningDepth(value string) string {
	trimmed := strings.TrimSpace(value)
	aliases := map[string]string{
		"关闭": "off",
		"默认": "default",
		"低":  "low",
		"中":  "medium",
		"高":  "high",
		"极高": "xhigh",
		"最高": "max",
	}
	if alias, ok := aliases[trimmed]; ok {
		return alias
	}
	normalized := strings.ToLower(trimmed)
	switch normalized {
	case "default", "off", "low", "medium", "high", "xhigh", "max":
		return normalized
	}
	return ""
}

// GetDefaultCompletionOptions 把模型默认补全参数转成请求参数，
// 并让 /think 的覆盖优先于模型静态默认值。
func GetDefaultCompletionOptions(opts *schemas.CompletionOptions) DefaultCompletionOptions {
	if opts == nil {
		return DefaultCompletionOptions{}
	}
	RestoreReasoningOverride()
	override := GetReasoningOverride()
	// 覆盖值：off 关闭推理；default 回退模型配置；其余级别强制开启。
	var reasoning *bool
	reasoningEffort := opts.ReasoningEffort
	if override == nil {
		reasoning = opts.Reasoning
	} else {
		switch *override {
		case "off":
			falseValue := false
			reasoning = &falseValue
			reasoningEffort = nil
		case "default":
			reasoning = opts.Reasoning
		default:
			trueValue := true
			reasoning = &trueValue
			effort := *override
			reasoningEffort = &effort
		}
	}
	return DefaultCompletionOptions{
		MaxTokens:             opts.MaxTokens,
		Temperature:           opts.Temperature,
		FrequencyPenalty:      opts.FrequencyPenalty,
		PresencePenalty:       opts.PresencePenalty,
		TopP:                  opts.TopP,
		Reasoning:             reasoning,
		ReasoningEffort:       reasoningEffort,
		ReasoningBudgetTokens: opts.ReasoningBudgetTokens,
	}
}

// ApplyTo 把这些默认值写进请求参数。
func (o DefaultCompletionOptions) ApplyTo(params *apis.ChatCompletionCreateParams) {
	if o.Temperature != nil {
		params.Temperature = o.Temperature
	}
	if o.FrequencyPenalty != nil {
		params.FrequencyPenalty = o.FrequencyPenalty
	}
	if o.PresencePenalty != nil {
		params.PresencePenalty = o.PresencePenalty
	}
	if o.TopP != nil {
		params.TopP = o.TopP
	}
	if o.Reasoning != nil || o.ReasoningBudgetTokens != nil {
		if params.Extra == nil {
			params.Extra = map[string]any{}
		}
		if o.Reasoning != nil {
			params.Extra["reasoning"] = *o.Reasoning
		}
		if o.ReasoningBudgetTokens != nil {
			params.Extra["reasoning_budget_tokens"] = *o.ReasoningBudgetTokens
		}
	}
	if o.ReasoningEffort != nil && *o.ReasoningEffort != "" {
		effort := *o.ReasoningEffort
		params.ReasoningEffort = &effort
	}
}

// modelConfigToUtils 把 config-yaml 的模型配置转成 tokenizer/compaction 使用的最小视图。
func modelConfigToUtils(model schemas.ModelConfig) utils.ModelConfig {
	out := utils.ModelConfig{
		Name:          model.Name,
		Model:         model.Model,
		Provider:      model.Provider,
		ContextLength: model.ContextLength,
		MaxTokens:     model.MaxTokens,
	}
	if model.DefaultCompletionOptions != nil {
		out.DefaultCompletionOptions = &utils.ModelCompletionOptions{
			ContextLength: model.DefaultCompletionOptions.ContextLength,
			MaxTokens:     model.DefaultCompletionOptions.MaxTokens,
		}
	}
	return out
}

// toUtilsModelConfig 接受 config-yaml 或 tokenizer 两种模型配置形态。
func toUtilsModelConfig(model any) (utils.ModelConfig, bool) {
	switch m := model.(type) {
	case schemas.ModelConfig:
		return modelConfigToUtils(m), true
	case *schemas.ModelConfig:
		if m == nil {
			return utils.ModelConfig{}, false
		}
		return modelConfigToUtils(*m), true
	case utils.ModelConfig:
		return m, true
	case *utils.ModelConfig:
		if m == nil {
			return utils.ModelConfig{}, false
		}
		return *m, true
	}
	return utils.ModelConfig{}, false
}
