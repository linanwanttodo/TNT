// 文件用途：LLMLogFormatter 日志格式化测试（chat/complete/fim/交错/换行包裹）。
// 来源：core/llm/logFormatter.vitest.ts
package llm

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func makeFormatter(wrapWidth int) (*LLMLogger, *strings.Builder, *LLMLogFormatter) {
	logger := &LLMLogger{}
	var output strings.Builder
	formatter := NewLLMLogFormatter(logger, &output, wrapWidth)
	return logger, &output, formatter
}

func errorKindItem(interactionID string, timestamp int64, kind string, promptTokens, generatedTokens, thinkingTokens int) core.LLMInteractionItem {
	return core.LLMInteractionItem{
		LLMInteractionBase: core.LLMInteractionBase{InteractionID: interactionID, Timestamp: timestamp},
		Kind:               kind,
		PromptTokens:       promptTokens,
		GeneratedTokens:    generatedTokens,
		ThinkingTokens:     thinkingTokens,
	}
}

func assistantMessageItem(interactionID string, timestamp int64, content string) core.LLMInteractionItem {
	message := core.ChatMessage{Role: "assistant", Content: content}
	return core.LLMInteractionItem{
		LLMInteractionBase: core.LLMInteractionBase{InteractionID: interactionID, Timestamp: timestamp},
		Kind:               "message",
		Message:            &message,
	}
}

func TestLLMLogFormatter(t *testing.T) {
	modelOptions := func() *core.CompletionOptions {
		return &core.CompletionOptions{Model: "granite3.2-dense:8b"}
	}

	t.Run("should format log items correctly", func(t *testing.T) {
		logger, output, _ := makeFormatter(DefaultWrapWidth)
		logger.LogItem(core.LLMInteractionItem{
			LLMInteractionBase: core.LLMInteractionBase{InteractionID: "1", Timestamp: 1698765432100},
			Kind:               "startChat",
			Options:            modelOptions(),
			Messages: []core.ChatMessage{
				{Role: "system", Content: "You are a helpful assistant"},
			},
			Provider: "watsonx",
		})
		logger.LogItem(assistantMessageItem("1", 1698765433100, "Hello, "))
		logger.LogItem(assistantMessageItem("1", 1698765433200, "world!"))
		logger.LogItem(assistantMessageItem("1", 1698765433300, "\nHow can I help you?"))
		logger.LogItem(errorKindItem("1", 1698765434100, "success", 10, 20, 0))

		want := strings.Join([]string{
			" 15:17:12.1 [Chat]",
			"            Options: {",
			`              "model": "granite3.2-dense:8b"`,
			"            }",
			"            Role: system",
			"            | You are a helpful assistant",
			"       +1.0 Role: assistant",
			"            | Hello, world!",
			"       +1.2 | How can I help you?",
			"       +2.0 Success",
			"            Prompt Tokens: 10",
			"            Generated Tokens: 20",
			"",
		}, "\n")
		if got := output.String(); got != want {
			t.Fatalf("mismatch:\n got: %q\nwant: %q", got, want)
		}
	})

	t.Run("should format completion interactions correctly", func(t *testing.T) {
		logger, output, _ := makeFormatter(DefaultWrapWidth)
		logger.LogItem(core.LLMInteractionItem{
			LLMInteractionBase: core.LLMInteractionBase{InteractionID: "1", Timestamp: 1698765432100},
			Kind:               "startComplete",
			Options:            modelOptions(),
			Prompt:             "A horse is a horse",
			Provider:           "watsonx",
		})
		logger.LogItem(core.LLMInteractionItem{
			LLMInteractionBase: core.LLMInteractionBase{InteractionID: "1", Timestamp: 1698765433100},
			Kind:               "chunk",
			Chunk:              ", of course, of course",
		})

		want := strings.Join([]string{
			" 15:17:12.1 [Complete]",
			"            Options: {",
			`              "model": "granite3.2-dense:8b"`,
			"            }",
			"            Prompt:",
			"            | A horse is a horse",
			"       +1.0 Result:",
			"            | , of course, of course",
		}, "\n")
		if got := output.String(); got != want {
			t.Fatalf("mismatch:\n got: %q\nwant: %q", got, want)
		}
	})

	t.Run("should format FIM interactions correctly", func(t *testing.T) {
		logger, output, _ := makeFormatter(DefaultWrapWidth)
		logger.LogItem(core.LLMInteractionItem{
			LLMInteractionBase: core.LLMInteractionBase{InteractionID: "1", Timestamp: 1698765432100},
			Kind:               "startFim",
			Options:            modelOptions(),
			Prefix:             "A\nB",
			Suffix:             "D\nE",
			Provider:           "watsonx",
		})
		logger.LogItem(core.LLMInteractionItem{
			LLMInteractionBase: core.LLMInteractionBase{InteractionID: "1", Timestamp: 1698765433100},
			Kind:               "chunk",
			Chunk:              "C",
		})

		want := strings.Join([]string{
			" 15:17:12.1 [Fim]",
			"            Options: {",
			`              "model": "granite3.2-dense:8b"`,
			"            }",
			"            Prefix:",
			"            | A",
			"            | B",
			"            Suffix:",
			"            | D",
			"            | E",
			"       +1.0 Result:",
			"            | C",
		}, "\n")
		if got := output.String(); got != want {
			t.Fatalf("mismatch:\n got: %q\nwant: %q", got, want)
		}
	})

	t.Run("should interleave log items correctly", func(t *testing.T) {
		logger, output, _ := makeFormatter(DefaultWrapWidth)
		logger.LogItem(assistantMessageItem("1", 1698765433100, "Hello, "))
		logger.LogItem(assistantMessageItem("2", 1698765433200, "Hello, "))
		logger.LogItem(assistantMessageItem("1", 1698765433300, "World!"))
		logger.LogItem(assistantMessageItem("2", 1698765433400, "World!"))
		logger.LogItem(errorKindItem("2", 1698765434000, "success", 10, 20, 0))
		logger.LogItem(assistantMessageItem("3", 1698765434100, "Hello, World!"))

		want := strings.Join([]string{
			" 15:17:13.1 Role: assistant",
			"            | Hello, ",
			"|15:17:13.2 Role: assistant",
			"|           | Hello, ",
			"       +0.2 | World!",
			"|      +0.2 | World!",
			"|      +0.8 Success",
			"|           Prompt Tokens: 10",
			"|           Generated Tokens: 20",
			"&15:17:14.1 Role: assistant",
			"&           | Hello, World!",
		}, "\n")
		if got := output.String(); got != want {
			t.Fatalf("mismatch:\n got: %q\nwant: %q", got, want)
		}
	})

	t.Run("should wrap long lines", func(t *testing.T) {
		logger, output, _ := makeFormatter(40)
		logger.LogItem(assistantMessageItem("1", 1698765433100, "<"+strings.Repeat("x", 58)+">"))
		logger.LogItem(assistantMessageItem("1", 1698765433200, "\n<"+strings.Repeat("y", 29)))
		logger.LogItem(assistantMessageItem("1", 1698765433300, strings.Repeat("y", 29)+">"))
		logger.LogItem(assistantMessageItem("1", 1698765433400, "\n"+strings.Repeat("Artichokes and Beans ", 3)))

		want := strings.Join([]string{
			" 15:17:13.1 Role: assistant",
			"            | <" + strings.Repeat("x", 39),
			"            . " + strings.Repeat("x", 19) + ">",
			"       +0.1 | <" + strings.Repeat("y", 39),
			"       +0.2 . " + strings.Repeat("y", 19) + ">",
			"       +0.3 | Artichokes and Beans Artichokes and",
			"            . Beans Artichokes and Beans ",
		}, "\n")
		if got := output.String(); got != want {
			t.Fatalf("mismatch:\n got: %q\nwant: %q", got, want)
		}
	})
}
