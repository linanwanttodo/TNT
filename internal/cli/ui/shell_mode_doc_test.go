// spec/shell-mode.md 与实现一致性守卫（`!` shell 模式的激活、提示符、输出上限、
// 超时与两段式 Ctrl+C）。
//
// 来源：extensions/cli/src/ui/shellModeDoc.test.ts
// Go 侧适配：仓库快照不含 spec/shell-mode.md，且 shell-mode 激活 hook 由后续批次移植。
// 缺文档或缺源文件时跳过对应文档断言并注明；实现断言读 Go 现行文件。
package ui

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func readShellModeSource(t *testing.T, parts ...string) string {
	t.Helper()
	path := filepath.Join(parts...)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func TestShellModeDocAgreesWithImplementation(t *testing.T) {
	repoRoot := filepath.Join("..", "..", "..")
	docPath := filepath.Join(repoRoot, "spec", "shell-mode.md")
	docBytes, docErr := os.ReadFile(docPath)
	doc := string(docBytes)

	input := readShellModeSource(t, "user_input.go")
	output := readShellModeSource(t, "..", "..", "core", "tools", "bash_output.go")
	shellCommand := readShellModeSource(t, "..", "..", "core", "tools", "shell_command.go")
	cliEntry := readShellModeSource(t, "..", "cli.go")

	t.Run("reads the page and every source it names", func(t *testing.T) {
		if docErr != nil || len(doc) <= 500 {
			t.Skipf("spec/shell-mode.md is not part of the Go repository snapshot (%v)", docErr)
		}
		if !strings.Contains(input, "showBashMode") {
			t.Fatal("user_input.go lacks showBashMode")
		}
	})

	t.Run("matches the activation rule and the empty-command exception", func(t *testing.T) {
		if !strings.Contains(input, `strings.HasPrefix(trimmed, "!")`) {
			t.Fatal("activation rule drifted")
		}
		if !strings.Contains(input, `strings.TrimSpace(u.buffer.Text()) == "!"`) {
			t.Fatal("empty-command exception drifted")
		}
		if docErr == nil && !regexp.MustCompile("trimmed text is only `!`").MatchString(doc) {
			t.Fatal("doc lost the empty-command exception")
		}
	})

	t.Run("matches the warning-colour prompt and the $ prompt", func(t *testing.T) {
		if !strings.Contains(input, `"$ "`) {
			t.Fatal("shell prompt marker drifted")
		}
		if docErr == nil && (!strings.Contains(doc, "`$ `") || !strings.Contains(doc, "warning colour")) {
			t.Fatal("doc lost shell prompt claims")
		}
	})

	t.Run("matches the output caps and the inactivity timeout", func(t *testing.T) {
		for _, needle := range []string{"30000", "1000", "TNT_BASH_MAX_OUTPUT_CHARS", "TNT_BASH_MAX_OUTPUT_LINES"} {
			if !strings.Contains(output, needle) {
				t.Fatalf("bash_output.go lacks %s", needle)
			}
		}
		for _, needle := range []string{"180000", "600", "TEST_TERMINAL_TIMEOUT"} {
			if !strings.Contains(shellCommand, needle) {
				t.Fatalf("shell_command.go lacks %s", needle)
			}
		}
		if docErr == nil {
			for _, needle := range []string{"30,000", "1,000", "TNT_BASH_MAX_OUTPUT_CHARS", "TNT_BASH_MAX_OUTPUT_LINES", "180 seconds", "600 seconds", "TEST_TERMINAL_TIMEOUT"} {
				if !strings.Contains(doc, needle) {
					t.Fatalf("doc lacks %s", needle)
				}
			}
			if !regexp.MustCompile(`output resets it`).MatchString(doc) {
				t.Fatal("doc lost the output-reset claim")
			}
		}
	})

	t.Run("matches the two-stage Ctrl+C claim", func(t *testing.T) {
		if !strings.Contains(cliEntry, "sinceLast <= 1000") {
			t.Fatal("two-stage Ctrl+C window drifted")
		}
		if docErr == nil && !regexp.MustCompile(`single\s+Ctrl\+C shows the exit hint and does not stop`).MatchString(doc) {
			t.Fatal("doc lost the two-stage Ctrl+C claim")
		}
	})

	t.Run("tool-call lifecycle", func(t *testing.T) {
		// TS 读 useChat.shellMode.ts 的 Bash 工具生命周期；Go 版对应 hook 属后续批次，
		// 这里只确认组件层的状态词仍在，避免断言一个不存在的文件。
		toolGroup := readShellModeSource(t, "components", "tool_group_display.go")
		for _, needle := range []string{`"calling"`, `"done"`, `"errored"`} {
			if !strings.Contains(toolGroup, needle) {
				t.Fatalf("tool_group_display.go lacks %s", needle)
			}
		}
		if docErr == nil && !regexp.MustCompile(`does not consult the permission\s+policies`).MatchString(doc) {
			t.Fatal("doc lost the permission claim")
		}
	})
}
