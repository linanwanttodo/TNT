// invokable rule 加载器：标记为 invokable: true 的规则成为助手命令。
//
// 来源：extensions/cli/src/ui/commands/loaders/invokableRuleLoader.ts
package loaders

// InvokableRuleLoader 加载 assistant 配置里可调用的规则。
type InvokableRuleLoader struct{}

// Source 返回来源。
func (InvokableRuleLoader) Source() CommandSource { return SourceRule }

// LoadCommands 返回 invokable 规则对应的命令。
func (InvokableRuleLoader) LoadCommands(context CommandLoadContext) ([]SlashCommand, error) {
	commands := make([]SlashCommand, 0)
	for _, entry := range assistantEntries(context.Assistant, "rules") {
		if entry == nil {
			continue
		}
		if _, isString := entry.(string); isString {
			continue
		}
		rule, ok := entry.(map[string]any)
		if !ok || rule == nil {
			continue
		}
		invokable, _ := rule["invokable"].(bool)
		name, _ := rule["name"].(string)
		if !invokable || name == "" {
			continue
		}
		description, _ := rule["description"].(string)
		commands = append(commands, SlashCommand{
			Name:        name,
			Description: description,
			Category:    "assistant",
		})
	}
	return commands, nil
}
