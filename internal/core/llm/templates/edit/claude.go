// 文件用途：Claude 的插入/重写编辑提示词模板。
// 来源：core/llm/templates/edit/claude.ts
package edit

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// ClaudeEditPrompt 在待编辑代码为空时走插入补全模板，否则按 prefix/suffix 组织重写提示词。
var ClaudeEditPrompt core.PromptTemplateFunction = func(_ []core.ChatMessage, otherData map[string]string) any {
	language := otherData["language"]
	codeToEdit := otherData["codeToEdit"]

	if strings.TrimSpace(codeToEdit) == "" {
		return "```" + language + "\n" +
			otherData["prefix"] + "[BLANK]" + codeToEdit + otherData["suffix"] + "\n" +
			"```\n\n" +
			"Above is the file of code that the user is currently editing in. Their cursor is located at the \"[BLANK]\". They have requested that you fill in the \"[BLANK]\" with code that satisfies the following request:\n\n" +
			"\"" + otherData["userInput"] + "\"\n\n" +
			"Please generate this code. Your output will be only the code that should replace the \"[BLANK]\", without repeating any of the prefix or suffix, without any natural language explanation, and without messing up indentation. Here is the code that will replace the \"[BLANK]\":"
	}

	paragraphs := []string{
		"The user has requested a section of code in a file to be rewritten.",
	}
	if strings.TrimSpace(otherData["prefix"]) != "" {
		paragraphs = append(paragraphs, "This is the prefix of the file:\n```"+language+"\n"+otherData["prefix"]+"\n```")
	}
	if strings.TrimSpace(otherData["suffix"]) != "" {
		paragraphs = append(paragraphs, "This is the suffix of the file:\n```"+language+"\n"+otherData["suffix"]+"\n```")
	}
	paragraphs = append(paragraphs,
		"This is the code to rewrite:\n```"+language+"\n"+codeToEdit+"\n```\n\n"+
			"The user's request is: \""+otherData["userInput"]+"\"\n\n"+
			"Here is the rewritten code:")

	return strings.Join(paragraphs, "\n\n")
}
