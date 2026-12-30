// Lazy apply 提示词：按模型选择重写整文件的提示词模板。
//
// 来源：core/edit/lazy/prompts.ts
package lazy

import (
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// UNCHANGED_CODE 是模型用来标记未改动区域的占位注释文案。
const UNCHANGED_CODE = "UNCHANGED CODE"

// LazyApplyPrompt 构造 lazy apply 对话消息。
type LazyApplyPrompt func(oldCode, filename, newCode string) []core.ChatMessage

var lazyApplyRules = []string{
	"Your response should be a code block containing a rewritten version of the file.",
	`Whenever any part of the code is the same as before, you may simply indicate this with a comment that says "` + UNCHANGED_CODE + `" instead of rewriting.`,
	"You must keep at least one line above and below from the original code, so that we can identify what the previous code was.",
	`Do not place miscellaneous "` + UNCHANGED_CODE + `" comments at the top or bottom of the file when there is nothing to replace them.`,
	"Leave existing comments in place unless changes require modifying them.",
	"The code should always be syntactically valid, even with the comments.",
}

func claudeSonnetLazyApplyPrompt(oldCode, filename, newCode string) []core.ChatMessage {
	userContent := fmt.Sprintf(
		"ORIGINAL CODE:\n```%s\n%s\n```\n\nNEW CODE:\n```\n%s\n```\n\nAbove is a code block containing the original version of a file (ORIGINAL CODE) and below it is a code snippet (NEW CODE) that was suggested as modification to the original file. Your task is to apply the NEW CODE to the ORIGINAL CODE and show what the entire file would look like after it is applied.\n- %s",
		filename,
		oldCode,
		newCode,
		strings.Join(lazyApplyRules, "\n- "),
	)
	assistantContent := fmt.Sprintf(
		"Sure! Here's the modified version of the file after applying the new code:\n```%s",
		filename,
	)
	return []core.ChatMessage{
		{Role: "user", Content: userContent},
		{Role: "assistant", Content: assistantContent},
	}
}

// LazyApplyPromptForModel 按模型名选择提示词工厂；不支持的模型返回 nil。
func LazyApplyPromptForModel(model, provider string) LazyApplyPrompt {
	if strings.Contains(model, "sonnet") {
		return claudeSonnetLazyApplyPrompt
	}
	return nil
}
