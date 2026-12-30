// 助手 prompt 加载器：assistant 配置里声明的 prompts 成为助手命令。
//
// 来源：extensions/cli/src/ui/commands/loaders/assistantPromptLoader.ts
package loaders

// AssistantPromptLoader 加载 assistant 配置里的 prompts。
type AssistantPromptLoader struct{}

// Source 返回来源。
func (AssistantPromptLoader) Source() CommandSource { return SourcePrompt }

// LoadCommands 返回 assistant 配置里带名称的 prompts。
func (AssistantPromptLoader) LoadCommands(context CommandLoadContext) ([]SlashCommand, error) {
	commands := make([]SlashCommand, 0)
	for _, entry := range assistantEntries(context.Assistant, "prompts") {
		prompt, ok := entry.(map[string]any)
		if !ok || prompt == nil {
			continue
		}
		name, _ := prompt["name"].(string)
		if name == "" {
			continue
		}
		description, _ := prompt["description"].(string)
		commands = append(commands, SlashCommand{
			Name:        name,
			Description: description,
			Category:    "assistant",
		})
	}
	return commands, nil
}

// assistantEntries 把 assistant 配置里某个列表字段规整成 []any。
func assistantEntries(assistant map[string]any, key string) []any {
	if assistant == nil {
		return nil
	}
	switch typed := assistant[key].(type) {
	case []any:
		return typed
	case []map[string]any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = item
		}
		return out
	default:
		return nil
	}
}
