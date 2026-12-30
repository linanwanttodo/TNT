// 文件用途：Codestral 的插入/整文件/片段重写编辑提示词模板。
// 来源：core/llm/templates/edit/codestral.ts
package edit

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func codestralInsertionEditPrompt(otherData map[string]string) string {
	return util.DedentSegments([]string{
		"\n    ```",
		"\n    ",
		"[BLANK]",
		"",
		"\n    ```\n\n    Above is the file of code that the user is currently editing in. Their cursor is located at the \"[BLANK]\". They have requested that you fill in the \"[BLANK]\" with code that satisfies the following request:\n\n    \"",
		"\"\n\n    Please generate this code. Your output will be only the code that should replace the \"[BLANK]\", without repeating any of the prefix or suffix, without any natural language explanation, and without messing up indentation. Here is the code that will replace the \"[BLANK]\":",
	}, otherData["language"], otherData["prefix"], otherData["codeToEdit"], otherData["suffix"], otherData["userInput"])
}

func codestralFullFileEditPrompt(otherData map[string]string) string {
	return util.DedentSegments([]string{
		"\n    ```",
		"\n    ",
		"\n    ```\n\n    Please rewrite the above file to address the following request:\n\n    ",
		"\n\n    You should rewrite the entire file without any natural language explanation. DO NOT surround the code in a code block and DO NOT explain yourself.",
	}, otherData["language"], otherData["codeToEdit"], otherData["userInput"])
}

// CodestralEditPrompt 根据 codeToEdit/prefix/suffix 选择插入、整文件或片段重写模板。
var CodestralEditPrompt core.PromptTemplateFunction = func(history []core.ChatMessage, otherData map[string]string) any {
	if strings.TrimSpace(otherData["codeToEdit"]) == "" {
		return codestralInsertionEditPrompt(otherData)
	} else if strings.TrimSpace(otherData["prefix"]) == "" && strings.TrimSpace(otherData["suffix"]) == "" {
		return codestralFullFileEditPrompt(otherData)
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
		"\n        This is the \"code to rewrite\":\n        ```",
		"\n        ",
		"\n        ```\n\n        The user's request is: \"",
		"\"\n\n        Here is the new version of \"code to rewrite\". Make sure not to rewrite any of the prefix or suffix:",
	}, otherData["language"], otherData["codeToEdit"], otherData["userInput"]))

	return strings.Join(paragraphs, "\n\n")
}
