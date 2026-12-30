// 文件用途：不同模型族的聊天提示词渲染模板（Llama2/3、Anthropic、DeepSeek、Phi、Gemma 等）。
// 来源：core/llm/templates/chat.ts
package templates

import (
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// messageText 取消息的纯文本内容；非字符串内容用 StripImages 压成文本。
func messageText(msg core.ChatMessage) string {
	if text, ok := msg.Content.(string); ok {
		return text
	}
	return util.StripImages(msg.Content)
}

// templateFactory 生成最常见的 ChatML 风格模板：可选系统消息 + user/assistant 交替。
func templateFactory(
	systemMessage func(core.ChatMessage) string,
	userPrompt string,
	assistantPrompt string,
	separator string,
	prefix string,
	emptySystemMessage string,
) func([]core.ChatMessage) string {
	return func(messages []core.ChatMessage) string {
		msgs := messages
		prompt := prefix

		// 开头的 assistant 消息（通常是 TNT 的自我介绍）直接跳过。
		for len(msgs) > 0 && msgs[0].Role == "assistant" {
			msgs = msgs[1:]
		}

		if len(msgs) > 0 && msgs[0].Role == "system" {
			prompt += systemMessage(msgs[0])
			msgs = msgs[1:]
		} else if emptySystemMessage != "" {
			prompt += emptySystemMessage
		}

		for i, msg := range msgs {
			if msg.Role == "user" {
				prompt += userPrompt
			} else {
				prompt += assistantPrompt
			}
			prompt += messageText(msg)
			if i < len(msgs)-1 {
				prompt += separator
			}
		}

		if len(msgs) > 0 && msgs[len(msgs)-1].Role == "user" {
			prompt += separator
			prompt += assistantPrompt
		}

		return prompt
	}
}

// Llama2TemplateMessages 对应 LLAMA2 的 <s>[INST] 模板。
func Llama2TemplateMessages(messages []core.ChatMessage) string {
	if len(messages) == 0 {
		return ""
	}

	msgs := messages
	if msgs[0].Role == "assistant" {
		// 这些模型不习惯首条是 assistant 消息，通常只是 TNT 的引导语。
		msgs = msgs[1:]
	}
	if len(msgs) == 0 {
		return ""
	}

	prompt := ""
	hasSystem := msgs[0].Role == "system"

	if hasSystem && strings.TrimSpace(util.RenderChatMessage(msgs[0])) == "" {
		hasSystem = false
		msgs = msgs[1:]
	}

	if hasSystem {
		systemMessage := fmt.Sprintf("<<SYS>>\n %s\n<</SYS>>\n\n", messageText(msgs[0]))
		if len(msgs) > 1 {
			prompt += fmt.Sprintf("<s>[INST] %s %s [/INST]", systemMessage, messageText(msgs[1]))
		} else {
			prompt += fmt.Sprintf("[INST] %s [/INST]", systemMessage)
			return prompt
		}
	}

	start := 0
	if hasSystem {
		start = 2
	}
	for i := start; i < len(msgs); i++ {
		if msgs[i].Role == "user" {
			prompt += fmt.Sprintf("[INST] %s [/INST]", messageText(msgs[i]))
		} else {
			prompt += messageText(msgs[i])
			if i < len(msgs)-1 {
				prompt += "</s>\n<s>"
			}
		}
	}

	return prompt
}

// CodestralTemplateMessages 在 Llama2 模板末尾追加换行，避免模型续写用户消息。
func CodestralTemplateMessages(messages []core.ChatMessage) string {
	template := Llama2TemplateMessages(messages)
	if template == "" {
		return template
	}
	return template + "\n"
}

// AnthropicTemplateMessages 渲染老式 \n\nHuman:/\n\nAssistant: 提示词。
func AnthropicTemplateMessages(messages []core.ChatMessage) string {
	const (
		humanPrompt = "\n\nHuman:"
		aiPrompt    = "\n\nAssistant:"
	)
	prompt := ""

	// Anthropic 提示词必须以 Human 轮次开始。
	if len(messages) > 0 && messages[0].Role != "user" && messages[0].Role != "system" {
		prompt += humanPrompt + " Hello."
	}
	for _, msg := range messages {
		if msg.Role == "user" || msg.Role == "system" {
			prompt += humanPrompt
		} else {
			prompt += aiPrompt
		}
		prompt += " " + messageText(msg) + " "
	}

	prompt += aiPrompt
	return prompt
}

// LlavaTemplateMessages 对应 LLaVA 的多模态对话模板。
var LlavaTemplateMessages = templateFactory(
	func(core.ChatMessage) string { return "" },
	"USER: <image>",
	"ASSISTANT: ",
	"\n",
	"A chat between a curious user and an artificial intelligence assistant. The assistant gives helpful, detailed, and polite answers to the user's questions.",
	"",
)

// ZephyrTemplateMessages 对应 Zephyr 的 <|system|>/<|user|>/<|assistant|> 模板。
var ZephyrTemplateMessages = templateFactory(
	func(msg core.ChatMessage) string { return "<|system|>" + messageText(msg) + "</s>\n" },
	"<|user|>\n",
	"<|assistant|>\n",
	"</s>\n",
	"",
	"<|system|> </s>\n",
)

// ChatmlTemplateMessages 对应 ChatML 的 <|im_start|>/<|im_end|> 模板。
var ChatmlTemplateMessages = templateFactory(
	func(msg core.ChatMessage) string {
		return "<|im_start|>" + msg.Role + "\n" + messageText(msg) + "<|im_end|>\n"
	},
	"<|im_start|>user\n",
	"<|im_start|>assistant\n",
	"<|im_end|>\n",
	"",
	"",
)

// TemplateAlpacaMessages 对应 Alpaca 的 ### Instruction/### Response 模板。
var TemplateAlpacaMessages = templateFactory(
	func(msg core.ChatMessage) string { return messageText(msg) + "\n\n" },
	"### Instruction:\n",
	"### Response:\n",
	"\n\n",
	"",
	"Below is an instruction that describes a task. Write a response that appropriately completes the request.\n\n",
)

// DeepseekTemplateMessages 对应 DeepSeek Coder 的 ### Instruction/### Response 模板。
func DeepseekTemplateMessages(messages []core.ChatMessage) string {
	msgs := messages
	prompt := "You are an AI programming assistant, utilizing the DeepSeek Coder model, developed by DeepSeek Company, and your  role is to assist with questions related to computer science. For politically sensitive questions, security and privacy issues, and other non-computer science questions, you will not answer.\n"

	system := ""
	hasSystem := false
	if len(msgs) > 0 && msgs[0].Role == "system" {
		system = util.RenderChatMessage(msgs[0])
		hasSystem = true
		msgs = msgs[1:]
	}

	for i, msg := range msgs {
		if msg.Role == "user" {
			prompt += "### Instruction:\n"
		} else {
			prompt += "### Response:\n"
		}

		if hasSystem && msg.Role == "user" && i == len(msgs)-1 {
			prompt += system + "\n"
		}

		prompt += messageText(msg)

		if i < len(msgs)-1 {
			if msg.Role == "user" {
				prompt += "\n"
			} else {
				prompt += "<|EOT|>\n"
			}
		}
	}

	if len(msgs) > 0 && msgs[len(msgs)-1].Role == "user" {
		prompt += "\n"
		prompt += "### Response:\n"
	}

	return prompt
}

// Phi2TemplateMessages 对应 Phi-2 的 Instruct/Output 模板。
var Phi2TemplateMessages = templateFactory(
	func(msg core.ChatMessage) string { return "\n\nInstruct: " + messageText(msg) + " " },
	"\n\nInstruct: ",
	"\n\nOutput: ",
	" ",
	"",
	"",
)

// PhindTemplateMessages 对应 Phind 的 System Prompt/User Message/Assistant 模板。
var PhindTemplateMessages = templateFactory(
	func(msg core.ChatMessage) string { return "### System Prompt\n" + messageText(msg) + "\n\n" },
	"### User Message\n",
	"### Assistant\n",
	"\n",
	"",
	"",
)

// OpenchatTemplateMessages 对应 OpenChat（CodeNinja）模板。
var OpenchatTemplateMessages = templateFactory(
	func(core.ChatMessage) string { return "" },
	"GPT4 Correct User: ",
	"GPT4 Correct Assistant: ",
	"<|end_of_turn|>",
	"",
	"",
)

// XWinCoderTemplateMessages 对应 XwinCoder 的 <system>/<user>/<AI> 模板。
var XWinCoderTemplateMessages = templateFactory(
	func(msg core.ChatMessage) string { return "<system>: " + messageText(msg) },
	"\n<user>: ",
	"\n<AI>: ",
	"",
	"",
	"<system>: You are an AI coding assistant that helps people with programming. Write a response that appropriately completes the user's request.",
)

// NeuralChatTemplateMessages 对应 NeuralChat 的 ### System/### User/### Assistant 模板。
var NeuralChatTemplateMessages = templateFactory(
	func(msg core.ChatMessage) string { return "### System:\n" + messageText(msg) + "\n" },
	"### User:\n",
	"### Assistant:\n",
	"\n",
	"",
	"",
)

// CodeLlama70bTemplateMessages 对应 CodeLlama-70B 的 Source 模板。
func CodeLlama70bTemplateMessages(messages []core.ChatMessage) string {
	prompt := "<s>"
	for _, msg := range messages {
		prompt += fmt.Sprintf("Source: %s\n\n %s", msg.Role, strings.TrimSpace(util.RenderChatMessage(msg)))
		prompt += " <step> "
	}
	prompt += "Source: assistant\nDestination: user\n\n"
	return prompt
}

// Llama3TemplateMessages 对应 Llama 3 的 <|start_header_id|> 模板。
var Llama3TemplateMessages = templateFactory(
	func(msg core.ChatMessage) string {
		return "<|begin_of_text|><|start_header_id|>" + msg.Role + "<|end_header_id|>\n" + messageText(msg) + "<|eot_id|>\n"
	},
	"<|start_header_id|>user<|end_header_id|>\n",
	"<|start_header_id|>assistant<|end_header_id|>\n",
	"<|eot_id|>",
	"",
	"",
)

// GemmaTemplateMessage 对应 Gemma 的 <start_of_turn> 模板。
var GemmaTemplateMessage = templateFactory(
	func(core.ChatMessage) string { return "" },
	"<start_of_turn>user\n",
	"<start_of_turn>model\n",
	"<end_of_turn>\n",
	"",
	"",
)

// GraniteTemplateMessages 对应 Granite 的 Question/Answer 模板。
var GraniteTemplateMessages = templateFactory(
	func(msg core.ChatMessage) string { return "\n\nSystem:\n " + messageText(msg) + "\n\n" },
	"Question:\n",
	"Answer:\n",
	"\n\n",
	"",
	"",
)
