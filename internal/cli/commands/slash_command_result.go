// 斜杠命令结果的分类：没有选择器界面的宿主（无头运行、serve 消息路由）
// 根据结果里唯一需要执行的动作进行汇报，而不是悄悄丢弃。
//
// 来源：extensions/cli/src/commands/slashCommandResult.ts
package commands

// SlashOutcome 是没有选择器界面宿主对一条斜杠命令结果的解释。
type SlashOutcome struct {
	Kind   string `json:"kind"`
	Prompt string `json:"prompt,omitempty"`
	Output string `json:"output,omitempty"`
}

// SlashCommandResult 是斜杠命令处理器结果中分类器关心的字段；
// nil 指针表示字段在 TS 里是 undefined，与空字符串区分开。
type SlashCommandResult struct {
	Output      *string
	NewInput    *string
	DiffContent *string
	Exit        bool
	Clear       bool
	Compact     bool
}

// ClassifySlashResult 按多个字段同时存在时的优先级，把结果归为一个下一步动作。
// newInput 优先于 output：提示来源（skill、plugin 命令）交出的是要发送的文本，不是要展示的文本。
func ClassifySlashResult(result SlashCommandResult) SlashOutcome {
	if result.Exit {
		return SlashOutcome{Kind: "exit"}
	}
	if result.Clear {
		return SlashOutcome{Kind: "clear"}
	}
	if result.Compact {
		return SlashOutcome{Kind: "compact"}
	}
	if result.NewInput != nil && *result.NewInput != "" {
		return SlashOutcome{Kind: "prompt", Prompt: *result.NewInput}
	}
	if result.DiffContent != nil {
		return SlashOutcome{Kind: "print", Output: *result.DiffContent}
	}
	if result.Output != nil && *result.Output != "" {
		return SlashOutcome{Kind: "print", Output: *result.Output}
	}
	return SlashOutcome{Kind: "unsupported"}
}
