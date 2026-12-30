// 模型名与 provider 不匹配的配置期检查。
//
// 最常见的误配置是“模型名和 provider 答不了彼此”，它往往要等到请求发出、
// provider 返回 400、会话结束才暴露。两个模型家族命名明确，可以配置期发现。
//
// 来源：core/config/providerLint.ts
package config

import (
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

var (
	claudeModelRe  = regexp.MustCompile(`(?i)^claude`)
	openAIFamilyRe = regexp.MustCompile(`(?i)^(gpt-|o[1-9](?:-|$)|chatgpt|davinci|text-embedding)`)
)

// 只答 Claude 模型的 provider。
var anthropicProviders = map[string]struct{}{
	"anthropic": {},
	"claude":    {},
}

// 只答 OpenAI 形状模型的 provider。网关（OpenRouter、Azure AI Foundry、本地 runner）有意不列：
// 它们两种家族都服务，判断不了就不该阻断能正常工作的配置。
var openAIFamilyProviders = map[string]struct{}{
	"openai":    {},
	"deepseek":  {},
	"groq":      {},
	"mistral":   {},
	"xai":       {},
	"moonshot":  {},
	"fireworks": {},
	"sambanova": {},
}

// ModelChoiceMismatch 描述一对模型/provider 的不匹配及面向用户的说明。
type ModelChoiceMismatch struct {
	Provider string
	Model    string
	Message  string
}

// LintModelChoice 在模型名与 provider 明显不兼容时返回说明；其它情况返回 nil。
func LintModelChoice(provider, model string) *ModelChoiceMismatch {
	if provider == "" || model == "" {
		return nil
	}
	normalizedProvider := strings.ToLower(strings.TrimSpace(provider))

	if claudeModelRe.MatchString(model) {
		if _, ok := openAIFamilyProviders[normalizedProvider]; ok {
			return &ModelChoiceMismatch{
				Provider: provider,
				Model:    model,
				Message: "Model \"" + model + "\" is a Claude model, but it is configured with provider: " + provider + ". " +
					"Claude models answer on the Anthropic Messages API: set provider: anthropic for this model, " +
					"or point this entry at a gateway that translates between the two dialects. " +
					"As configured, the request is sent as an OpenAI request and refused by the provider.",
			}
		}
	}

	if openAIFamilyRe.MatchString(model) {
		if _, ok := anthropicProviders[normalizedProvider]; ok {
			return &ModelChoiceMismatch{
				Provider: provider,
				Model:    model,
				Message: "Model \"" + model + "\" is an OpenAI-shaped model, but it is configured with provider: " + provider + ", " +
					"which answers only Claude models on the Anthropic Messages API. Set the provider that serves " +
					"this model (for example provider: openai), or choose one of " + provider + "'s own models.",
			}
		}
	}

	return nil
}

// ModelEntryLike 是可检查的 {provider, model} 条目；nil 条目会被忽略。
type ModelEntry struct {
	Provider string
	Model    string
}

// LintConfiguredModels 检查一组配置模型，返回全部不匹配项。
func LintConfiguredModels(models []ModelEntry) []ModelChoiceMismatch {
	var mismatches []ModelChoiceMismatch
	for _, entry := range models {
		if mismatch := LintModelChoice(entry.Provider, entry.Model); mismatch != nil {
			mismatches = append(mismatches, *mismatch)
		}
	}
	return mismatches
}

// AssertModelChoices 在存在不匹配时抛错，把所有违规对合并在同一条消息里。
func AssertModelChoices(models []ModelEntry) error {
	mismatches := LintConfiguredModels(models)
	if len(mismatches) == 0 {
		return nil
	}
	messages := make([]string, len(mismatches))
	for i, mismatch := range mismatches {
		messages[i] = mismatch.Message
	}
	return util.NewTntError(util.TntErrorReasonUnspecified, strings.Join(messages, "\n"))
}
