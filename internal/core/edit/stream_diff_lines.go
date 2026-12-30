// 流式差异生成：把编辑提示词交给 LLM，经行流变换后输出 DiffLine 流。
//
// 来源：core/edit/streamDiffLines.ts
package edit

import (
	"context"
	"iter"
	"reflect"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/diff"
	"github.com/linanwanttodo/TNT/internal/core/llm/rules"
	"github.com/linanwanttodo/TNT/internal/core/llm/templates"
	templateedit "github.com/linanwanttodo/TNT/internal/core/llm/templates/edit"
	"github.com/linanwanttodo/TNT/internal/core/utils/streamtransforms"
)

// StreamDiffLinesPayload 是流式差异选项（edit 与 apply 的并集）。
type StreamDiffLinesPayload struct {
	Type        string // "edit" | "apply"
	Prefix      string
	Highlighted string
	Suffix      string
	Input       string
	Language    string
	// apply 模式下的新代码建议。
	NewCode string
}

// EditPromptLLM 是编辑提示词渲染需要的 LLM 能力。
type EditPromptLLM interface {
	RecursiveStreamLLM
	RenderPromptTemplate(template core.PromptTemplate, history []core.ChatMessage, otherData map[string]string, canPutWordsInModelsMouth bool) any
}

func llmPromptTemplate(llmInst EditPromptLLM, key string) (core.PromptTemplate, bool) {
	value := reflect.ValueOf(llmInst)
	if value.Kind() == reflect.Pointer && !value.IsNil() {
		value = value.Elem()
	}
	if value.Kind() == reflect.Struct {
		field := value.FieldByName("PromptTemplates")
		if field.IsValid() && field.Type().Kind() == reflect.Map {
			if item := field.MapIndex(reflect.ValueOf(key)); item.IsValid() {
				return item.Interface().(core.PromptTemplate), true
			}
		}
	}
	return nil, false
}

func renderPrompt(llmInst EditPromptLLM, template core.PromptTemplate, otherData map[string]string) any {
	return llmInst.RenderPromptTemplate(template, []core.ChatMessage{}, otherData, false)
}

func constructEditPrompt(prefix, highlighted, suffix string, llmInst EditPromptLLM, userInput, language string) any {
	template, ok := llmPromptTemplate(llmInst, "edit")
	if !ok {
		template = templates.GptEditPrompt
	}
	return renderPrompt(llmInst, template, map[string]string{
		"userInput":  userInput,
		"prefix":     prefix,
		"codeToEdit": highlighted,
		"suffix":     suffix,
		"language":   language,
	})
}

func constructApplyPrompt(originalCode, newCode string, llmInst EditPromptLLM) any {
	template, ok := llmPromptTemplate(llmInst, "apply")
	if !ok {
		template = templateedit.DefaultApplyPrompt
	}
	return renderPrompt(llmInst, template, map[string]string{
		"original_code": originalCode,
		"new_code":      newCode,
	})
}

// AddIndentation 给每个 DiffLine 前置缩进。
func AddIndentation(diffLineGenerator iter.Seq[core.DiffLine], indentation string) iter.Seq[core.DiffLine] {
	return func(yield func(core.DiffLine) bool) {
		for diffLine := range diffLineGenerator {
			diffLine.Line = indentation + diffLine.Line
			if !yield(diffLine) {
				return
			}
		}
	}
}

func modelIsInept(model string) bool {
	return !(strings.Contains(model, "gpt") || strings.Contains(model, "claude"))
}

func findLastUserOrToolMessage(messages []core.ChatMessage) *core.ChatMessage {
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == "user" || messages[i].Role == "tool" {
			return &messages[i]
		}
	}
	return nil
}

// StreamDiffLines 生成编辑差异流；overridePrompt 为 nil 时按 options 构造提示词。
func StreamDiffLines(
	ctx context.Context,
	options StreamDiffLinesPayload,
	llmInst EditPromptLLM,
	abortController *AbortController,
	overridePrompt []core.ChatMessage,
	rulesToInclude []core.RuleWithSource,
) iter.Seq[core.DiffLine] {
	return func(yield func(core.DiffLine) bool) {
		// 去掉公共缩进后交给模型，生成后再加回。
		var oldLines []string
		if len(options.Highlighted) > 0 {
			oldLines = strings.Split(options.Highlighted, "\n")
		} else {
			prefixLines := strings.Split(options.Prefix, "\n")
			combinedLines := strings.Split(options.Prefix+options.Suffix, "\n")
			oldLines = []string{combinedLines[len(prefixLines)-1]}
		}
		if len(oldLines) == 1 && strings.TrimSpace(oldLines[0]) == "" {
			oldLines = nil
		}

		var prompt any
		if overridePrompt != nil {
			prompt = overridePrompt
		} else if options.Type == "apply" {
			prompt = constructApplyPrompt(strings.Join(oldLines, "\n"), options.NewCode, llmInst)
		} else {
			prompt = constructEditPrompt(options.Prefix, options.Highlighted, options.Suffix, llmInst, options.Input, options.Language)
		}

		// 有规则时走对话模式而非旧式补全。
		baseSystemMessage := llmFieldString(llmInst, "BaseChatSystemMessage")
		systemMessage := ""
		if rulesToInclude != nil || baseSystemMessage != "" {
			availableRules := rulesToInclude
			if availableRules == nil {
				availableRules = []core.RuleWithSource{}
			}
			var userMessage *core.ChatMessage
			if text, ok := prompt.(string); ok {
				userMessage = &core.ChatMessage{Role: "user", Content: text}
			} else if messages, ok := prompt.([]core.ChatMessage); ok {
				userMessage = findLastUserOrToolMessage(messages)
			}
			systemMessage, _ = rules.GetSystemMessageWithRules(baseSystemMessage, userMessage, availableRules, []core.ContextItemWithID{}, rules.RulePolicies{})
		}

		if systemMessage != "" {
			if text, ok := prompt.(string); ok {
				prompt = []core.ChatMessage{
					{Role: "system", Content: systemMessage},
					{Role: "user", Content: text},
				}
			} else if messages, ok := prompt.([]core.ChatMessage); ok {
				copied := append([]core.ChatMessage(nil), messages...)
				found := false
				for i := range copied {
					if copied[i].Role == "system" {
						copied[i].Content = systemMessage + "\n\n" + utilContentString(copied[i].Content)
						found = true
						break
					}
				}
				if !found {
					copied = append([]core.ChatMessage{{Role: "system", Content: systemMessage}}, copied...)
				}
				prompt = copied
			}
		}

		inept := modelIsInept(llmFieldString(llmInst, "Model"))
		prediction := &core.Prediction{Type: "content", Content: options.Highlighted}

		var updates []any
		_ = RecursiveStream(ctx, llmInst, abortController, options.Type, prompt, prediction, "", false, func(chunk any) error {
			updates = append(updates, chunk)
			return nil
		})

		lines := diff.StreamLines(diff.GenerateLines(updates), false)
		lines = streamtransforms.FilterEnglishLinesAtStart(lines)
		lines = streamtransforms.FilterCodeBlockLines(lines, "")
		lines = streamtransforms.StopAtLines(lines, func() {})
		lines = streamtransforms.SkipLines(lines)
		lines = streamtransforms.RemoveTrailingWhitespace(lines)
		if inept {
			lines = streamtransforms.FilterEnglishLinesAtEnd(lines)
		}

		diffLines := diff.StreamDiff(oldLines, lines)
		diffLines = streamtransforms.FilterLeadingAndTrailingNewLineInsertion(diffLines)
		if len(options.Highlighted) == 0 {
			prefixLines := strings.Split(options.Prefix, "\n")
			line := prefixLines[len(prefixLines)-1]
			indentation := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			diffLines = AddIndentation(diffLines, indentation)
		}

		for diffLine := range diffLines {
			if !yield(diffLine) {
				return
			}
		}
	}
}

func utilContentString(content any) string {
	if s, ok := content.(string); ok {
		return s
	}
	return ""
}
