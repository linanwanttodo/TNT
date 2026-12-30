// 终端文本安全覆盖守卫：渲染外部文本（工具输出、预览、diff、消息内容、思考行）
// 的界面文件必须调用 sanitize，或把文本交给已知会 sanitize 的组件/渲染器。
//
// 来源：extensions/cli/src/ui/terminalSafety.coverage.test.ts
// Go 侧适配：没有 JSX 的 <Text 判定，改用 `lines = append` / `uiStyle(` 作为“绘制文本”
// 标记；字段名对应 Go 结构字段。扫描范围是 components/ 与顶层渲染器（app shell
// tui_chat.go 的内容经 transcript 管线渲染，由后续批次负责）。
package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var externalTextFields = []string{
	"state.Output",
	"preview.Content",
	"DiffContent",
	"item.Message.Content",
	"message.Content",
}

// 把外部文本交给负责 sanitize 的组件/渲染器，并列出它必须调用的名字。
var terminalSafetyDelegates = map[string]string{
	"diff_viewer.go":               "RenderColoredDiff",
	"components/theme_selector.go": "RenderToolDiffView",
}

// 扫描规则之外额外 hardened 的组件，以及今天让它们安全的原因。
var terminalSafetyHardened = map[string]string{
	"components/action_status.go":     "every call site passes t()",
	"components/checklist_display.go": "todo lines come from the model",
	"components/goal_indicator.go":    "the goal is model or user authored",
	"components/queued_messages.go":   "queued prompts are typed text",
	"components/quiz_prompt.go":       "the question and options come from the model",
}

var terminalSafetySanitizers = []string{
	"sanitizeTerminalText(",
	"SanitizeTerminalText(",
	"SanitizeChatContent(",
	"c192SanitizeTerminalText(",
	"uiSanitizeChatContent(",
}

func uiGoSources(t *testing.T) map[string]string {
	t.Helper()
	sources := map[string]string{}
	root := "."
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		// 只扫 components/ 与顶层渲染器。
		if rel == "tui_chat.go" {
			return nil
		}
		if strings.HasPrefix(rel, "components/") || !strings.Contains(rel, "/") {
			if strings.HasPrefix(rel, "selection/") || strings.HasPrefix(rel, "theme/") {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			sources[rel] = string(data)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk ui sources: %v", err)
	}
	return sources
}

func looksLikeFieldDeclaration(line string) bool {
	trimmed := strings.TrimSpace(line)
	fields := strings.Fields(trimmed)
	if len(fields) == 2 && fields[1] == "string" {
		return true
	}
	return false
}

func isTerminalSafetySink(source string) bool {
	if !strings.Contains(source, "lines = append") && !strings.Contains(source, "uiStyle(") {
		return false
	}
	for _, field := range externalTextFields {
		for _, line := range strings.Split(source, "\n") {
			if !strings.Contains(line, field) {
				continue
			}
			if looksLikeFieldDeclaration(line) {
				continue
			}
			return true
		}
	}
	return false
}

func TestTerminalSafetyCoverage(t *testing.T) {
	sources := uiGoSources(t)
	sinks := []string{}
	for file, source := range sources {
		if isTerminalSafetySink(source) {
			sinks = append(sinks, file)
		}
	}

	t.Run("finds more than a handful of sinks", func(t *testing.T) {
		if len(sinks) <= 5 {
			t.Fatalf("sinks = %v", sinks)
		}
	})

	t.Run("sanitizes or delegates in every sink", func(t *testing.T) {
		unprotected := []string{}
		for _, file := range sinks {
			source := sources[file]
			protected := false
			for _, sanitizer := range terminalSafetySanitizers {
				if strings.Contains(source, sanitizer) {
					protected = true
					break
				}
			}
			if !protected {
				if delegate, ok := terminalSafetyDelegates[file]; ok && strings.Contains(source, delegate) {
					protected = true
				}
			}
			if !protected {
				unprotected = append(unprotected, file)
			}
		}
		if len(unprotected) > 0 {
			t.Fatalf("unprotected sinks: %v", unprotected)
		}
	})

	t.Run("keeps every hardening entry real and unneeded", func(t *testing.T) {
		for file, reason := range terminalSafetyHardened {
			source, ok := sources[file]
			if !ok {
				t.Fatalf("%s no longer exists", file)
			}
			sanitized := false
			for _, sanitizer := range terminalSafetySanitizers {
				if strings.Contains(source, sanitizer) {
					sanitized = true
					break
				}
			}
			if !sanitized {
				t.Fatalf("%s no longer sanitizes (%s)", file, reason)
			}
			for _, sink := range sinks {
				if sink == file {
					t.Fatalf("%s is now a derived sink", file)
				}
			}
		}
	})

	t.Run("keeps every delegation excuse true", func(t *testing.T) {
		for file, delegate := range terminalSafetyDelegates {
			source, ok := sources[file]
			if !ok {
				t.Fatalf("%s no longer exists", file)
			}
			if !strings.Contains(source, delegate) {
				t.Fatalf("%s renders no %s", file, delegate)
			}
			for _, sanitizer := range terminalSafetySanitizers {
				if strings.Contains(source, sanitizer) {
					t.Fatalf("%s sanitizes on its own; remove the delegation entry", file)
				}
			}
		}
	})
}
