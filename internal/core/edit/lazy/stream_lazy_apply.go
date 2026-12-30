// Lazy apply 主流程：让模型重写文件、补全 UNCHANGED CODE 段并转成差异流。
//
// 来源：core/edit/lazy/streamLazyApply.ts
package lazy

import (
	"context"
	"fmt"
	"iter"
	"reflect"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/diff"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/core/utils/streamtransforms"
)

// LazyLLM 是 lazy apply 用到的最小 LLM 接口（对应 TS ILLM 的 model/providerName/streamChat）。
type LazyLLM interface {
	ProviderName() string
	StreamChat(ctx context.Context, messages []core.ChatMessage, options *core.LLMFullCompletionOptions, messageOptions *core.MessageOption, emit func(core.ChatMessage) error) (core.PromptLog, error)
}

var crlfSplitRe = regexp.MustCompile(`\r?\n`)

// llmModelName 读取模型名：优先 ModelName() 方法，其次反射读取 Model 字段。
func llmModelName(llm any) string {
	if named, ok := llm.(interface{ ModelName() string }); ok {
		return named.ModelName()
	}
	value := reflect.ValueOf(llm)
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return ""
		}
		value = value.Elem()
	}
	if value.Kind() == reflect.Struct {
		if field := value.FieldByName("Model"); field.IsValid() && field.Kind() == reflect.String {
			return field.String()
		}
	}
	return ""
}

// StreamLazyApply 让模型把 newCode 应用到 oldCode 上，并返回逐行差异。
// 模型不支持 lazy apply 时立即返回错误。
func StreamLazyApply(
	ctx context.Context,
	oldCode, filename, newCode string,
	llm LazyLLM,
) (iter.Seq[core.DiffLine], error) {
	model := llmModelName(llm)
	promptFactory := LazyApplyPromptForModel(model, llm.ProviderName())
	if promptFactory == nil {
		return nil, fmt.Errorf("Lazy apply not supported for model %s", model)
	}

	promptMessages := promptFactory(oldCode, filename, newCode)
	var chunks []any
	_, streamErr := llm.StreamChat(ctx, promptMessages, &core.LLMFullCompletionOptions{}, nil, func(message core.ChatMessage) error {
		chunks = append(chunks, message)
		return nil
	})
	if streamErr != nil {
		return nil, streamErr
	}

	replacementFunction := func(oldCode string, linesBefore, linesAfter []string) []string {
		var out []string
		for line := range GetReplacementWithLlm(ctx, oldCode, linesBefore, linesAfter, llm) {
			out = append(out, line)
		}
		return out
	}

	lazyCompletionLines := diff.StreamLines(diff.GenerateLines(chunks), true)
	lazyCompletionLines = utils.StopAtLinesWithMarkdownSupport(lazyCompletionLines, filename)
	lazyCompletionLines = streamtransforms.FilterLeadingNewline(lazyCompletionLines)
	lazyCompletionLines = streamtransforms.RemoveTrailingWhitespace(lazyCompletionLines)

	// 补全 UNCHANGED CODE
	lines := streamFillUnchangedCode(lazyCompletionLines, oldCode, replacementFunction)

	// 转成差异
	oldLines := crlfSplitRe.Split(oldCode, -1)
	diffLines := streamtransforms.FilterLeadingAndTrailingNewLineInsertion(diff.StreamDiff(oldLines, lines))
	return diffLines, nil
}

func streamFillUnchangedCode(
	lines diff.LineStream,
	oldCode string,
	replacementFunction func(oldCode string, linesBefore, linesAfter []string) []string,
) diff.LineStream {
	return func(yield func(string) bool) {
		var newLines []string
		var buffer []string
		waitingForBuffer := false
		stopped := false

		for line := range lines {
			if stopped {
				break
			}
			if waitingForBuffer {
				buffer = append(buffer, line)
				if len(buffer) < BUFFER_LINES_BELOW {
					continue
				}
				// 拿到足够上下文后补全替换内容，再继续原流
				for _, replacementLine := range replacementFunction(oldCode, newLines, buffer) {
					if !yield(replacementLine) {
						stopped = true
						break
					}
					newLines = append(newLines, replacementLine)
				}
				if stopped {
					break
				}
				for _, bufferedLine := range buffer {
					if !yield(bufferedLine) {
						stopped = true
						break
					}
					newLines = append(newLines, bufferedLine)
				}
				if stopped {
					break
				}
				waitingForBuffer = false
				buffer = nil
				continue
			}

			if strings.Contains(line, UNCHANGED_CODE) {
				// 缓冲后续 BUFFER_LINES_BELOW 行以提供下方上下文
				waitingForBuffer = true
			} else {
				if !yield(line) {
					stopped = true
					break
				}
				newLines = append(newLines, line)
			}
		}

		if stopped {
			return
		}
		if waitingForBuffer {
			// 流结束仍在等待缓冲：用现有内容查找替换
			for _, replacementLine := range replacementFunction(oldCode, newLines, buffer) {
				if !yield(replacementLine) {
					return
				}
				newLines = append(newLines, replacementLine)
			}
			for _, bufferedLine := range buffer {
				if !yield(bufferedLine) {
					return
				}
				newLines = append(newLines, bufferedLine)
			}
		}
	}
}
