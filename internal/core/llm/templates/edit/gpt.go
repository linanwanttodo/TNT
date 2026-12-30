// 文件用途：GPT 的插入/整文件/片段重写编辑提示词，以及通用的 apply 提示词。
// 来源：core/llm/templates/edit/gpt.ts
package edit

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func gptInsertionEditPrompt(otherData map[string]string) string {
	return util.DedentSegments([]string{
		"\n    ```",
		"\n    ",
		"[BLANK]",
		"",
		"\n    ```\n\n    Above is the file of code that the user is currently editing in. Their cursor is located at the \"[BLANK]\". They have requested that you fill in the \"[BLANK]\" with code that satisfies the following request:\n\n    \"",
		"\"\n\n    Please generate this code. Your output will be only the code that should replace the \"[BLANK]\", without repeating any of the prefix or suffix, without any natural language explanation, and without messing up indentation. Here is the code that will replace the \"[BLANK]\":",
	}, otherData["language"], otherData["prefix"], otherData["codeToEdit"], otherData["suffix"], otherData["userInput"])
}

func gptFullFileEditPrompt(otherData map[string]string) string {
	return util.DedentSegments([]string{
		"\n    ```",
		"\n    ",
		"\n    ```\n\n    Please rewrite the above file to address the following request:\n\n    ",
		"\n\n    You should rewrite the entire file without any natural language explanation. DO NOT surround the code in a code block and DO NOT explain yourself.",
	}, otherData["language"], otherData["codeToEdit"], otherData["userInput"])
}

// GptEditPrompt 根据 codeToEdit/prefix/suffix 选择插入、整文件或片段重写模板。
var GptEditPrompt core.PromptTemplateFunction = func(history []core.ChatMessage, otherData map[string]string) any {
	if strings.TrimSpace(otherData["codeToEdit"]) == "" {
		return gptInsertionEditPrompt(otherData)
	} else if strings.TrimSpace(otherData["prefix"]) == "" && strings.TrimSpace(otherData["suffix"]) == "" {
		return gptFullFileEditPrompt(otherData)
	}

	paragraphs := []string{
		"The user has requested a section of code in a file to be rewritten.",
	}

	if strings.TrimSpace(otherData["prefix"]) != "" {
		paragraphs = append(paragraphs, util.DedentSegments([]string{
			"\n        This is the prefix of the file:\n        ```",
			"\n        ",
			"\n        ```",
		}, otherData["language"], otherData["prefix"]))
	}

	if strings.TrimSpace(otherData["suffix"]) != "" {
		paragraphs = append(paragraphs, util.DedentSegments([]string{
			"\n        This is the suffix of the file:\n        ```",
			"\n        ",
			"\n        ```",
		}, otherData["language"], otherData["suffix"]))
	}

	paragraphs = append(paragraphs, util.DedentSegments([]string{
		"\n        This is the code to rewrite:\n        ```",
		"\n        ",
		"\n        ```\n\n        The user's request is: \"",
		"\"\n        \n        DO NOT output any natural language, only output the code changes.\n\n        Here is the rewritten code:",
	}, otherData["language"], otherData["codeToEdit"], otherData["userInput"]))

	return strings.Join(paragraphs, "\n\n")
}

// DefaultApplyPrompt 让模型把 SUGGESTED EDIT 应用到 ORIGINAL CODE 并输出完整文件。
var DefaultApplyPrompt core.PromptTemplateFunction = func(_ []core.ChatMessage, otherData map[string]string) any {
	return []core.ChatMessage{
		{
			Role: "user",
			Content: util.DedentSegments([]string{
				"\n        ORIGINAL CODE:\n        ```\n        ",
				"\n        ```\n\n        SUGGESTED EDIT:\n        ```\n        ",
				"\n        ```\n\n        Apply the SUGGESTED EDIT to the ORIGINAL CODE. Output the complete modified file.\n        - Output ONLY code. Do NOT explain, summarize, or describe changes.\n        - Leave existing comments in place unless changes require modifying them.\n        - Preserve all unchanged code exactly as-is.",
			}, otherData["original_code"], otherData["new_code"]),
		},
		{
			Role:    "assistant",
			Content: "```\n",
		},
	}
}
