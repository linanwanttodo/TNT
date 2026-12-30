// 创建 rule 块工具定义：把用户反馈固化为可持续引用的规则文件。
// 来源：core/tools/definitions/createRuleBlock.ts
package definitions

import (
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/packages/terminal_security"
)

const (
	nameArgDesc     = "Short, descriptive name summarizing the rule's purpose (e.g. 'React Standards', 'Type Hints')"
	ruleArgDesc     = "Clear, imperative instruction for future code generation (e.g. 'Use named exports', 'Add Python type hints'). Each rule should focus on one specific standard."
	descArgDesc     = "Description of when this rule should be applied. Required for Agent Requested rules (AI decides when to apply). Optional for other types."
	globArgDesc     = "Optional file patterns to which this rule applies (e.g. ['**/*.{ts,tsx}'] or ['src/**/*.ts', 'tests/**/*.ts'])"
	regexArgDesc    = `Optional regex patterns to match against file content. Rule applies only to files whose content matches the pattern (e.g. 'useEffect' for React hooks or '\bclass\b' for class definitions)`
	alwaysApplyDesc = "Whether this rule should always be applied. Set to false for Agent Requested and Manual rules. Omit or set to true for Always and Auto Attached rules."
)

// CreateRuleBlock 对应 TS 的 createRuleBlock。
var CreateRuleBlock = core.Tool{
	Type:         "function",
	DisplayTitle: "Create Rule Block",
	WouldLikeTo:  `create a rule block for "{{{ name }}}"`,
	IsCurrently:  `creating a rule block for "{{{ name }}}"`,
	HasAlready:   `created a rule block for "{{{ name }}}"`,
	Readonly:     false,
	IsInstant:    true,
	Group:        BuiltInGroupName,
	Function: core.ToolFunction{
		Name: BuiltInToolNames.CreateRuleBlock,
		Description: `Creates a "rule" that can be referenced in future conversations. This should be used whenever you want to establish code standards / preferences that should be applied consistently, or when you want to avoid making a mistake again. To modify existing rules, use the edit tool instead.

Rule Types:
- Always: Include only "rule" (always included in model context)
- Auto Attached: Include "rule", "globs", and/or "regex" (included when files match patterns)
- Agent Requested: Include "rule" and "description" (AI decides when to apply based on description)
- Manual: Include only "rule" (only included when explicitly mentioned using @ruleName)`,
		Parameters: map[string]any{
			"type":     "object",
			"required": []any{"name", "rule"},
			"properties": map[string]any{
				"name":        map[string]any{"type": "string", "description": nameArgDesc},
				"rule":        map[string]any{"type": "string", "description": ruleArgDesc},
				"description": map[string]any{"type": "string", "description": descArgDesc},
				"globs":       map[string]any{"type": "string", "description": globArgDesc},
				"regex":       map[string]any{"type": "string", "description": regexArgDesc},
				"alwaysApply": map[string]any{"type": "boolean", "description": alwaysApplyDesc},
			},
		},
	},
	DefaultToolPolicy: terminal_security.ToolPolicyDisabled,
	SystemMessageDescription: &core.ToolSystemMessageDescription{
		Prefix: fmt.Sprintf(`Sometimes the user will provide feedback or guidance on your output. If you were not aware of these "rules", consider using the %s tool to persist the rule for future interactions.
This tool cannot be used to edit existing rules, but you can search in the ".tnt/rules" folder and use the edit tool to manage rules.
To create a rule, respond with a %s tool call and the following arguments:
- name: %s
- rule: %s
- description: %s
- globs: %s
- alwaysApply: %s
For example:`, BuiltInToolNames.CreateRuleBlock, BuiltInToolNames.CreateRuleBlock, nameArgDesc, ruleArgDesc, descArgDesc, globArgDesc, alwaysApplyDesc),
		ExampleArgs: []any{
			[]any{"name", "Use PropTypes"},
			[]any{"rule", "Always use PropTypes when declaring React component properties"},
			[]any{"description", "Ensure that all prop types are explicitly declared for better type safety and code maintainability in React components."},
			[]any{"globs", "**/*.js"},
			[]any{"alwaysApply", "false"},
		},
	},
	ToolCallIcon: "PencilIcon",
}
