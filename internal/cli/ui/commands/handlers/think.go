// /think 处理器：显示/设置本会话的推理深度并持久化到用户设置；模型默认值来自
// defaultCompletionOptions，覆盖值优先。
//
// 来源：extensions/cli/src/ui/commands/handlers/think.ts
package handlers

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/settings"
)

// modelReasoningOptions 是模型默认推理配置的最小视图。
type modelReasoningOptions struct {
	Reasoning       *bool
	ReasoningEffort string
}

// modelReasoningOptionsOf 读取模型 defaultCompletionOptions 的推理配置。
var modelReasoningOptionsOf = func(model *coreconfig.ModelConfig) *modelReasoningOptions {
	if model == nil || model.DefaultCompletionOptions == nil {
		return nil
	}
	options := model.DefaultCompletionOptions
	return &modelReasoningOptions{Reasoning: options.Reasoning, ReasoningEffort: options.ReasoningEffort}
}

// thinkUserSettingsPath / thinkWriteSettingsValue 是测试缝（TS 测试 mock 了设置模块）。
var thinkUserSettingsPath = func() string {
	return settings.GetUserSettingsPath("")
}
var thinkWriteSettingsValue = settings.WriteSettingsValue

// ReasoningDepthLabel 是状态栏标签：off/default 走 i18n，其余原样输出。
func ReasoningDepthLabel(depth session.ReasoningDepth) string {
	if depth == session.ReasoningOff {
		return i18n.T("think.off", nil)
	}
	if depth == session.ReasoningDefault {
		return i18n.T("think.default", nil)
	}
	return string(depth)
}

// EffectiveReasoningDepth 返回当前生效深度：会话覆盖优先，其次模型默认。
func EffectiveReasoningDepth(model *coreconfig.ModelConfig) string {
	override := session.GetReasoningOverride()
	if override != nil && *override != session.ReasoningDefault {
		return ReasoningDepthLabel(*override)
	}
	options := modelReasoningOptionsOf(model)
	if options == nil {
		return ReasoningDepthLabel(session.ReasoningDefault)
	}
	if options.Reasoning != nil && !*options.Reasoning {
		return ReasoningDepthLabel(session.ReasoningOff)
	}
	if options.ReasoningEffort != "" {
		return options.ReasoningEffort
	}
	return ReasoningDepthLabel(session.ReasoningDefault)
}

// HandleThink 处理 /think [depth]。
func HandleThink(args []string) SlashCommandResult {
	var model *coreconfig.ModelConfig
	if services.Services.Model != nil {
		state := services.Services.Model.GetState()
		model = state.Model
	}

	if len(args) == 0 || args[0] == "" {
		// 不带参数时打开选择器（同时保留当前深度文案给非交互调用）。
		return SlashCommandResult{
			Output:               i18n.T("think.current", map[string]any{"depth": EffectiveReasoningDepth(model)}),
			OpenThinkingSelector: true,
		}
	}

	value := strings.Join(args, " ")
	depth := session.ParseReasoningDepth(value)
	if depth == nil {
		return SlashCommandResult{Output: i18n.T("think.invalid", map[string]any{"value": value})}
	}

	session.SetReasoningOverride(depth)
	// 持久化让深度跨重启保留；会话存储只保存实时值。"default" 也是真实选择，如实写入。
	_ = thinkWriteSettingsValue(thinkUserSettingsPath(), "reasoningEffort", string(*depth))

	return SlashCommandResult{Output: i18n.T("think.set", map[string]any{"depth": ReasoningDepthLabel(*depth)})}
}
