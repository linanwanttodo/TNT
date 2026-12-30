// 文件用途：代码编辑场景的提示词模板集合（字符型模板 + 动态函数模板）。
// 来源：core/llm/templates/edit.ts
package templates

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm/templates/edit"
)

// SimplifiedEditPrompt 是只输出代码的最小编辑提示词。
const SimplifiedEditPrompt = "Consider the following code:\n```{{{language}}}\n{{{codeToEdit}}}\n```\nEdit the code to perfectly satisfy the following user request:\n{{{userInput}}}\nOutput nothing except for the code. No code block, no English explanation, no start/end tags. Leave existing comments in place unless changes require modifying them."

// OsModelsEditPrompt 是 FIM/预填充支持分支的编辑模板；无预填充能力时退回 GPT 模板。
var OsModelsEditPrompt core.PromptTemplateFunction = func(history []core.ChatMessage, otherData map[string]string) any {
	const startTag = "<START EDITING HERE>"

	suffix := otherData["suffix"]
	firstLine := strings.SplitN(suffix, "\n", 2)[0]
	firstCharOfFirstLine := ""
	if firstLine != "" {
		firstCharOfFirstLine = strings.TrimSpace(string([]rune(firstLine)[0]))
	}
	// "无后缀"指的是没有后缀，或者后缀在函数结束处干净断开；
	// 首行首字符是空白说明是中途截断，需要补 <STOP EDITING HERE> 标记。
	isSuffix := strings.TrimSpace(suffix) != "" && firstCharOfFirstLine == ""
	suffixTag := ""
	suffixExplanation := ""
	if isSuffix {
		suffixTag = "<STOP EDITING HERE>"
		suffixExplanation = ` When you get to "<STOP EDITING HERE>", end your response.`
	}

	// 既不支持补全也不支持预填充时只能用聊天模板，不能替模型写开头。
	if otherData["supportsCompletions"] != "true" && otherData["supportsPrefill"] != "true" {
		return edit.GptEditPrompt(history, otherData)
	}

	language := otherData["language"]
	if strings.TrimSpace(otherData["prefix"]) == "" && strings.TrimSpace(suffix) == "" {
		return []core.ChatMessage{
			{
				Role: "user",
				Content: "```" + language + "\n" +
					otherData["codeToEdit"] + "\n" +
					suffixTag + "\n" +
					"```\n\n" +
					"Please rewrite the entire code block above in order to satisfy the following request: \"" + otherData["userInput"] + "\". You should rewrite the entire code block without leaving placeholders, even if the code is the same as before. Leave existing comments in place unless changes require modifying them." + suffixExplanation,
			},
			{
				Role:    "assistant",
				Content: "Sure! Here's the entire rewritten code block:\n```" + language + "\n",
			},
		}
	}

	return []core.ChatMessage{
		{
			Role: "user",
			Content: "```" + language + "\n" +
				otherData["prefix"] + startTag + "\n" +
				otherData["codeToEdit"] + "\n" +
				suffixTag + "\n" +
				"```\n\n" +
				"Please rewrite the entire code block above, editing the portion below \"" + startTag + "\" in order to satisfy the following request: \"" + otherData["userInput"] + "\". You should rewrite the entire code block without leaving placeholders, even if the code is the same as before. Leave existing comments in place unless changes require modifying them." + suffixExplanation + "\n",
		},
		{
			Role:    "assistant",
			Content: "Sure! Here's the entire code block, including the rewritten portion:\n```" + language + "\n" + otherData["prefix"] + startTag + "\n",
		},
	}
}

// MistralEditPrompt 对应 Mistral 的 [INST] 编辑模板。
const MistralEditPrompt = `[INST] You are a helpful code assistant. Your task is to rewrite the following code with these instructions: "{{{userInput}}}"
` + "```" + `{{{language}}}
{{{codeToEdit}}}
` + "```" + `

Leave existing comments in place unless changes require modifying them. Just rewrite the code without explanations: [/INST]
` + "```" + `{{{language}}}`

// AlpacaEditPrompt 对应 Alpaca 的编辑模板。
const AlpacaEditPrompt = `Below is an instruction that describes a task, paired with an input that provides further context. Write a response that appropriately completes the request.

### Instruction: Leave existing comments in place unless changes require modifying them. Rewrite the code to satisfy this request: "{{{userInput}}}"

### Input:

` + "```" + `{{{language}}}
{{{codeToEdit}}}
` + "```" + `

### Response:

Sure! Here's the code you requested:
` + "```" + `{{{language}}}
`

// PhindEditPrompt 对应 Phind 的编辑模板。
const PhindEditPrompt = `### System Prompt
You are an expert programmer and write code on the first attempt without any errors or fillers.

### User Message:
Leave existing comments in place unless changes require modifying them. Rewrite the code to satisfy this request: "{{{userInput}}}"

` + "```" + `{{{language}}}
{{{codeToEdit}}}
` + "```" + `

### Assistant:
Sure! Here's the code you requested:

` + "```" + `{{{language}}}
`

// DeepseekEditPrompt 对应 DeepSeek Coder 的编辑模板。
const DeepseekEditPrompt = `### System Prompt
You are an AI programming assistant, utilizing the DeepSeek Coder model, developed by DeepSeek Company, and your  role is to assist with questions related to computer science. For politically sensitive questions, security and privacy issues, and other non-computer science questions, you will not answer.
### Instruction:
Leave existing comments in place unless changes require modifying them. Rewrite the code to satisfy this request: "{{{userInput}}}"

` + "```" + `{{{language}}}
{{{codeToEdit}}}
` + "```" + `<|EOT|>
### Response:
Sure! Here's the code you requested:

` + "```" + `{{{language}}}
`

// ZephyrEditPrompt 对应 Zephyr 的编辑模板。
const ZephyrEditPrompt = `<|system|>
You are an expert programmer and write code on the first attempt without any errors or fillers.</s>
<|user|>
Leave existing comments in place unless changes require modifying them. Rewrite the code to satisfy this request: "{{{userInput}}}"

` + "```" + `{{{language}}}
{{{codeToEdit}}}
` + "```" + `</s>
<|assistant|>
Sure! Here's the code you requested:

` + "```" + `{{{language}}}
`

// OpenchatEditPrompt 对应 OpenChat 的编辑模板。
const OpenchatEditPrompt = `GPT4 Correct User: You are an expert programmer and personal assistant. You are asked to rewrite the following code in order to {{{userInput}}}.
` + "```" + `{{{language}}}
{{{codeToEdit}}}
` + "```" + `
Please only respond with code and put it inside of a markdown code block. Do not give any explanation, but your code should perfectly satisfy the user request. Leave existing comments in place unless changes require modifying them.<|end_of_turn|>GPT4 Correct Assistant: Sure thing! Here is the rewritten code that you requested:
` + "```" + `{{{language}}}
`

// XWinCoderEditPrompt 对应 XwinCoder 的编辑模板。
const XWinCoderEditPrompt = `<system>: You are an AI coding agent that helps people with programming. Write a response that appropriately completes the user's request.
<user>: Please rewrite the following code (without changing existing code comments) with these instructions: "{{{userInput}}}"
` + "```" + `{{{language}}}
{{{codeToEdit}}}
` + "```" + `

Just rewrite the code without explanations:
<AI>:
` + "```" + `{{{language}}}`

// NeuralChatEditPrompt 对应 NeuralChat 的编辑模板。
const NeuralChatEditPrompt = `### System:
You are an expert programmer and write code on the first attempt without any errors or fillers.
### User:
Rewrite the code (without changing existing code comments) to satisfy this request: "{{{userInput}}}"

` + "```" + `{{{language}}}
{{{codeToEdit}}}
` + "```" + `
### Assistant:
Sure! Here's the code you requested:

` + "```" + `{{{language}}}
`

// CodeLlama70bEditPrompt 对应 CodeLlama-70B 的编辑模板。
const CodeLlama70bEditPrompt = `<s>Source: system

 You are an expert programmer and write code on the first attempt without any errors or fillers. <step> Source: user

 Rewrite the code (without changing existing code comments) to satisfy this request: "{{{userInput}}}"

` + "```" + `{{{language}}}
{{{codeToEdit}}}
` + "```" + ` <step> Source: assistant
Destination: user

 `

// ClaudeEditPrompt 对应 Claude 的编辑模板（返回聊天消息）。
var ClaudeEditPrompt core.PromptTemplateFunction = func(history []core.ChatMessage, otherData map[string]string) any {
	language := otherData["language"]
	return []core.ChatMessage{
		{
			Role: "user",
			Content: "```" + language + "\n" +
				otherData["codeToEdit"] + "\n" +
				"```\n\n" +
				"You are an expert programmer. You will rewrite the above code to do the following:\n\n" +
				otherData["userInput"] + "\n\n" +
				"Leave existing comments in place unless changes require modifying them. Output only a code block with the rewritten code:\n",
		},
		{
			Role:    "assistant",
			Content: "Sure! Here is the rewritten code:\n```" + language,
		},
	}
}

// Llama3EditPrompt 对应 Llama 3 的编辑模板。
const Llama3EditPrompt = `<|begin_of_text|><|start_header_id|>user<|end_header_id|>
` + "```" + `{{{language}}}
{{{codeToEdit}}}
` + "```" + `

Rewrite the above code to satisfy this request (without changing existing code comments): "{{{userInput}}}"<|eot_id|><|start_header_id|>assistant<|end_header_id|>
Sure! Here's the code you requested:
` + "```" + `{{{language}}}`

// GemmaEditPrompt 对应 Gemma 的编辑模板。
const GemmaEditPrompt = `<start_of_turn>user
You are an expert programmer and write code on the first attempt without any errors or fillers. Rewrite the code to satisfy this request (without changing existing code comments): "{{{userInput}}}"

` + "```" + `{{{language}}}
{{{codeToEdit}}}
` + "```" + `<end_of_turn>
<start_of_turn>model
Sure! Here's the code you requested:

` + "```" + `{{{language}}}
`

// GptEditPrompt 对应 GPT 的编辑模板（定义在 templates/edit 包）。
var GptEditPrompt = edit.GptEditPrompt
