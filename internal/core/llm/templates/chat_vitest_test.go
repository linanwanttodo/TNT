// 聊天模板的 parity 测试。
// 来源：core/llm/templates/chat.vitest.ts
package templates

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func chatMsg(role, content string) core.ChatMessage {
	return core.ChatMessage{Role: role, Content: content}
}

func TestChatTemplates(t *testing.T) {
	cases := []struct {
		name string
		fn   func([]core.ChatMessage) string
		msgs []core.ChatMessage
		want string
	}{
		{
			name: "llama2 with system and user messages",
			fn:   Llama2TemplateMessages,
			msgs: []core.ChatMessage{
				chatMsg("system", "You are a helpful assistant."),
				chatMsg("user", "Hello"),
				chatMsg("assistant", "Hi there!"),
				chatMsg("user", "How are you?"),
			},
			want: "<s>[INST] <<SYS>>\n You are a helpful assistant.\n<</SYS>>\n\n Hello [/INST]Hi there!</s>\n<s>[INST] How are you? [/INST]",
		},
		{
			name: "llama2 without system message",
			fn:   Llama2TemplateMessages,
			msgs: []core.ChatMessage{chatMsg("user", "Tell me a joke.")},
			want: "[INST] Tell me a joke. [/INST]",
		},
		{
			name: "llama2 skips initial assistant messages",
			fn:   Llama2TemplateMessages,
			msgs: []core.ChatMessage{
				chatMsg("assistant", "Initial assistant message."),
				chatMsg("user", "What is the time?"),
			},
			want: "[INST] What is the time? [/INST]",
		},
		{
			name: "llama2 empty messages",
			fn:   Llama2TemplateMessages,
			msgs: []core.ChatMessage{},
			want: "",
		},
		{
			name: "llama2 empty system message",
			fn:   Llama2TemplateMessages,
			msgs: []core.ChatMessage{
				chatMsg("system", ""),
				chatMsg("user", "Hello"),
			},
			want: "[INST] Hello [/INST]",
		},
		{
			name: "anthropic user and assistant messages",
			fn:   AnthropicTemplateMessages,
			msgs: []core.ChatMessage{
				chatMsg("user", "Hello"),
				chatMsg("assistant", "Hi there!"),
				chatMsg("user", "How are you?"),
			},
			want: "\n\nHuman: Hello \n\nAssistant: Hi there! \n\nHuman: How are you? \n\nAssistant:",
		},
		{
			name: "anthropic starts with Hello if first is not user or system",
			fn:   AnthropicTemplateMessages,
			msgs: []core.ChatMessage{
				chatMsg("assistant", "I am an assistant."),
				chatMsg("user", "Tell me a joke."),
			},
			want: "\n\nHuman: Hello.\n\nAssistant: I am an assistant. \n\nHuman: Tell me a joke. \n\nAssistant:",
		},
		{
			name: "anthropic empty messages",
			fn:   AnthropicTemplateMessages,
			msgs: []core.ChatMessage{},
			want: "\n\nAssistant:",
		},
		{
			name: "llava user message",
			fn:   LlavaTemplateMessages,
			msgs: []core.ChatMessage{chatMsg("user", "Describe this image.")},
			want: "A chat between a curious user and an artificial intelligence assistant. The assistant gives helpful, detailed, and polite answers to the user's questions.USER: <image>Describe this image.\nASSISTANT: ",
		},
		{
			name: "zephyr system and user messages",
			fn:   ZephyrTemplateMessages,
			msgs: []core.ChatMessage{
				chatMsg("system", "System message."),
				chatMsg("user", "Hello"),
			},
			want: "<|system|>System message.</s>\n<|user|>\nHello</s>\n<|assistant|>\n",
		},
		{
			name: "zephyr empty system message",
			fn:   ZephyrTemplateMessages,
			msgs: []core.ChatMessage{
				chatMsg("system", ""),
				chatMsg("user", "Hello"),
			},
			want: "<|system|></s>\n<|user|>\nHello</s>\n<|assistant|>\n",
		},
		{
			name: "chatml system and user messages",
			fn:   ChatmlTemplateMessages,
			msgs: []core.ChatMessage{
				chatMsg("system", "System prompt"),
				chatMsg("user", "Hello"),
			},
			want: "<|im_start|>system\nSystem prompt<|im_end|>\n<|im_start|>user\nHello<|im_end|>\n<|im_start|>assistant\n",
		},
		{
			name: "alpaca user message",
			fn:   TemplateAlpacaMessages,
			msgs: []core.ChatMessage{chatMsg("user", "Explain recursion.")},
			want: "Below is an instruction that describes a task. Write a response that appropriately completes the request.\n\n### Instruction:\nExplain recursion.\n\n### Response:\n",
		},
		{
			name: "deepseek user and assistant messages",
			fn:   DeepseekTemplateMessages,
			msgs: []core.ChatMessage{
				chatMsg("user", "What is polymorphism in OOP?"),
				chatMsg("assistant", "Explanation of polymorphism."),
			},
			want: "You are an AI programming assistant, utilizing the DeepSeek Coder model, developed by DeepSeek Company, and your  role is to assist with questions related to computer science. For politically sensitive questions, security and privacy issues, and other non-computer science questions, you will not answer.\n### Instruction:\nWhat is polymorphism in OOP?\n### Response:\nExplanation of polymorphism.",
		},
		{
			name: "phi2 system and user messages",
			fn:   Phi2TemplateMessages,
			msgs: []core.ChatMessage{
				chatMsg("system", "System message."),
				chatMsg("user", "Tell me a story."),
			},
			want: "\n\nInstruct: System message. \n\nInstruct: Tell me a story. \n\nOutput: ",
		},
		{
			name: "phind system and user messages",
			fn:   PhindTemplateMessages,
			msgs: []core.ChatMessage{
				chatMsg("system", "System prompt"),
				chatMsg("user", "What's the weather?"),
			},
			want: "### System Prompt\nSystem prompt\n\n### User Message\nWhat's the weather?\n### Assistant\n",
		},
		{
			name: "openchat user and assistant messages",
			fn:   OpenchatTemplateMessages,
			msgs: []core.ChatMessage{
				chatMsg("user", "Hello"),
				chatMsg("assistant", "Hi!"),
				chatMsg("user", "How are you?"),
			},
			want: "GPT4 Correct User: Hello<|end_of_turn|>GPT4 Correct Assistant: Hi!<|end_of_turn|>GPT4 Correct User: How are you?<|end_of_turn|>GPT4 Correct Assistant: ",
		},
		{
			name: "xWinCoder system and user messages",
			fn:   XWinCoderTemplateMessages,
			msgs: []core.ChatMessage{
				chatMsg("system", "System prompt"),
				chatMsg("user", "Explain closures in JavaScript."),
			},
			want: "<system>: System prompt\n<user>: Explain closures in JavaScript.\n<AI>: ",
		},
		{
			name: "codeLlama70b multiple messages",
			fn:   CodeLlama70bTemplateMessages,
			msgs: []core.ChatMessage{
				chatMsg("system", "System prompt"),
				chatMsg("user", "First user query"),
				chatMsg("assistant", "Model response to first query"),
				chatMsg("user", "Second user query"),
			},
			want: "<s>Source: system\n\n System prompt <step> Source: user\n\n First user query <step> Source: assistant\n\n Model response to first query <step> Source: user\n\n Second user query <step> Source: assistant\nDestination: user\n\n",
		},
		{
			name: "llama3 system and user messages",
			fn:   Llama3TemplateMessages,
			msgs: []core.ChatMessage{
				chatMsg("system", "System prompt"),
				chatMsg("user", "Tell me about AI."),
			},
			want: "<|begin_of_text|><|start_header_id|>system<|end_header_id|>\nSystem prompt<|eot_id|>\n<|start_header_id|>user<|end_header_id|>\nTell me about AI.<|eot_id|><|start_header_id|>assistant<|end_header_id|>\n",
		},
		{
			name: "gemma user message",
			fn:   GemmaTemplateMessage,
			msgs: []core.ChatMessage{chatMsg("user", "How do I reverse a string in Python?")},
			want: "<start_of_turn>user\nHow do I reverse a string in Python?<end_of_turn>\n<start_of_turn>model\n",
		},
		{
			name: "granite system user assistant messages",
			fn:   GraniteTemplateMessages,
			msgs: []core.ChatMessage{
				chatMsg("system", "System prompt"),
				chatMsg("user", "What's the capital of France?"),
				chatMsg("assistant", "Paris is the capital of France."),
			},
			want: "\n\nSystem:\n System prompt\n\nQuestion:\nWhat's the capital of France?\n\nAnswer:\nParis is the capital of France.",
		},
		{
			name: "neuralChat system and user messages",
			fn:   NeuralChatTemplateMessages,
			msgs: []core.ChatMessage{
				chatMsg("system", "You are a helpful assistant."),
				chatMsg("user", "Tell me a joke."),
			},
			want: "### System:\nYou are a helpful assistant.\n### User:\nTell me a joke.\n### Assistant:\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.fn(tc.msgs); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCodestralTemplateMessages(t *testing.T) {
	if got := CodestralTemplateMessages(nil); got != "" {
		t.Fatalf("empty got %q", got)
	}
	got := CodestralTemplateMessages([]core.ChatMessage{chatMsg("user", "hi")})
	if got != "[INST] hi [/INST]\n" {
		t.Fatalf("got %q", got)
	}
}
