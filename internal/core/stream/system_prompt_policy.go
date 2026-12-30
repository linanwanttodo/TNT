// 系统提示词变更策略：根据当前方言能力与提示词是否变化，决定保留、重写还是追加。
//
// 来源：core/stream/systemPromptPolicy.ts
package stream

// SystemPromptAction 是策略动作。
type SystemPromptAction string

const (
	SystemPromptActionKeep    SystemPromptAction = "keep"
	SystemPromptActionRewrite SystemPromptAction = "rewrite"
	SystemPromptActionAppend  SystemPromptAction = "append"
)

// SystemPromptDecisionInput 是决策输入。
type SystemPromptDecisionInput struct {
	Previous *string
	Next     string
	// SupportsInHistoryUpdate 是配置声明的支持情况；未设置时回退到适配器声明。
	SupportsInHistoryUpdate *bool
	// CarriesInHistory 是适配器对该方言的声明；未知按不能承载处理。
	CarriesInHistory *bool
	StartsSeries     bool
}

// SystemPromptDecision 是决策结果。
type SystemPromptDecision struct {
	Action SystemPromptAction
	// AppendedPrompt 是追加到历史里的提示词文本。
	AppendedPrompt string
	// ForcesUnsupportedDialect 表示配置要求追加，但方言未声明可承载。
	ForcesUnsupportedDialect bool
}

// DecideSystemPrompt 计算本轮系统提示词处置动作。
func DecideSystemPrompt(input SystemPromptDecisionInput) SystemPromptDecision {
	carries := false
	if input.SupportsInHistoryUpdate != nil {
		carries = *input.SupportsInHistoryUpdate
	} else {
		carries = input.CarriesInHistory != nil && *input.CarriesInHistory
	}

	if input.StartsSeries || input.Previous == nil {
		return SystemPromptDecision{Action: SystemPromptActionRewrite}
	}

	if *input.Previous == input.Next {
		return SystemPromptDecision{Action: SystemPromptActionKeep}
	}

	if input.Next == "" || !carries {
		return SystemPromptDecision{Action: SystemPromptActionRewrite}
	}

	forces := input.SupportsInHistoryUpdate != nil && *input.SupportsInHistoryUpdate &&
		!(input.CarriesInHistory != nil && *input.CarriesInHistory)
	return SystemPromptDecision{
		Action:                   SystemPromptActionAppend,
		AppendedPrompt:           input.Next,
		ForcesUnsupportedDialect: forces,
	}
}
