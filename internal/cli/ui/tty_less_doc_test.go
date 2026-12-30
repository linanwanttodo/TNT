// TTY-less 说明页与四个守卫的一致性测试，对应 TS 的 ttyLessDoc.test.ts。
//
// The TTY-less page tells extension authors and CI users why a run will not
// hang. Its claims are read back from the four guards that make that true, so
// removing or relaxing one has to update the page in the same change.
//
// Go 侧 `spec/tty-less-support.md` 不在快照里时跳过文档断言，只校验守卫本身。
//
// 来源：extensions/cli/src/ui/ttyLessDoc.test.ts
package ui

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TTYLessRead(t *testing.T, root string, segments ...string) string {
	t.Helper()
	path := filepath.Join(append([]string{root}, segments...)...)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(data)
}

func TestTTYLessDocAgreesWithImplementation(t *testing.T) {
	root := repoRoot()
	cli := TTYLessRead(t, root, "internal", "core", "utils", "cli.go")
	stdin := TTYLessRead(t, root, "internal", "cli", "utils", "stdin.go")
	ui := TTYLessRead(t, root, "internal", "cli", "ui", "ui.go")
	chat := TTYLessRead(t, root, "internal", "cli", "commands", "chat.go")
	logger := TTYLessRead(t, root, "internal", "core", "util", "log.go")
	i18nSource := TTYLessRead(t, root, "internal", "core", "i18n", "i18n.go")

	t.Run("reads the page and every source it names", func(t *testing.T) {
		if !strings.Contains(cli, "func IsTTYless()") {
			t.Fatal("cli.go missing IsTTYless")
		}
		if !strings.Contains(stdin, "ReadStdinSync") {
			t.Fatal("stdin.go missing ReadStdinSync")
		}
		if !strings.Contains(ui, "StartTUIChat") {
			t.Fatal("ui.go missing StartTUIChat")
		}
		if !strings.Contains(chat, "headlessNeedsPrompt") {
			t.Fatal("chat.go missing headlessNeedsPrompt")
		}
	})

	t.Run("defines TTY-less as all three streams missing a TTY", func(t *testing.T) {
		expected := regexp.MustCompile(`!term\.IsTerminal\(int\(os\.Stdin\.Fd\(\)\)\) &&\s+!term\.IsTerminal\(int\(os\.Stdout\.Fd\(\)\)\) &&\s+!term\.IsTerminal\(int\(os\.Stderr\.Fd\(\)\)\)`)
		if !expected.MatchString(cli) {
			t.Fatal("IsTTYless no longer checks all three streams")
		}
		if !strings.Contains(cli, "func SupportsInteractive()") {
			t.Fatal("cli.go missing SupportsInteractive")
		}
		if !strings.Contains(cli, "func HasSuppliedPrompt()") {
			t.Fatal("cli.go missing HasSuppliedPrompt")
		}
	})

	t.Run("keeps every stdin early return the page lists", func(t *testing.T) {
		checks := map[string]string{
			`NODE_ENV`:        `os.Getenv("NODE_ENV") == "test"`,
			`VITEST`:          `os.Getenv("VITEST") == "true"`,
			`JEST_WORKER_ID`:  `os.LookupEnv("JEST_WORKER_ID")`,
			`TNT_TEST`:        `os.Getenv("TNT_TEST") == "true"`,
			`headless prompt`: `utils.IsHeadlessMode() && utils.HasSuppliedPrompt()`,
			`FORCE_NO_TTY`:    `os.Getenv("FORCE_NO_TTY") == "true"`,
			`read from stdin`: `io.ReadAll(os.Stdin)`,
		}
		for name, needle := range checks {
			if !strings.Contains(stdin, needle) {
				t.Fatalf("stdin.go lost the %s early return (%s)", name, needle)
			}
		}
	})

	t.Run("keeps both TUI guards", func(t *testing.T) {
		if !strings.Contains(ui, "if isHeadlessModeFn()") {
			t.Fatal("ui.go missing headless guard")
		}
		if !strings.Contains(ui, "if isTTYlessFn() && options.CustomStdin == nil") {
			t.Fatal("ui.go missing TTY-less guard")
		}
		if !strings.Contains(ui, `i18n.T("ui.ttyLess"`) {
			t.Fatal("ui.go missing ui.ttyLess message")
		}
		if !strings.Contains(i18nSource, "ui.rawModeRequired") {
			t.Fatal("i18n missing ui.rawModeRequired key")
		}
	})

	t.Run("keeps the headless prompt refusal with its resume/fork exception", func(t *testing.T) {
		if !strings.Contains(chat, `i18n.T("cli.headlessNeedsPrompt"`) {
			t.Fatal("chat.go missing cli.headlessNeedsPrompt")
		}
		if !regexp.MustCompile(`if options\.Resume \|\| options\.Fork != ""`).MatchString(chat) {
			t.Fatal("chat.go missing resume/fork exception")
		}
	})

	t.Run("keeps the message tails the page promises", func(t *testing.T) {
		if !strings.Contains(i18nSource, "ui.ttyLess") || !strings.Contains(i18nSource, "ui.rawModeRequired") {
			t.Fatal("i18n table missing tty-less message keys")
		}
		if !strings.Contains(i18n.T("ui.ttyLess", nil), "-p") {
			t.Fatal("ui.ttyLess no longer points at -p")
		}
		if !strings.Contains(i18n.T("ui.rawModeRequired", nil), "-p") {
			t.Fatal("ui.rawModeRequired no longer points at -p")
		}

		docBytes, err := os.ReadFile(filepath.Join(root, "spec", "tty-less-support.md"))
		if err != nil {
			t.Skip("spec/tty-less-support.md is not part of the Go source snapshot")
		}
		doc := string(docBytes)
		if !strings.Contains(doc, "Both messages end with the `-p` command") &&
			!strings.Contains(doc, "`-p \"prompt\"`") {
			t.Fatal("doc no longer states the -p tail")
		}
		if !strings.Contains(doc, "piping stdin") {
			t.Fatal("doc missing piping stdin")
		}
		if !strings.Contains(doc, "`-p --agent <file>`") {
			t.Fatal("doc missing -p --agent <file>")
		}
	})

	t.Run("keeps the documented environment variables and drops the old checklist", func(t *testing.T) {
		docBytes, err := os.ReadFile(filepath.Join(root, "spec", "tty-less-support.md"))
		if err != nil {
			t.Skip("spec/tty-less-support.md is not part of the Go source snapshot")
		}
		doc := string(docBytes)
		for _, needle := range []string{"FORCE_NO_TTY", "TNT_TEST", "NODE_ENV=test", "VITEST=true", "JEST_WORKER_ID"} {
			if !strings.Contains(doc, needle) {
				t.Fatalf("doc missing %s", needle)
			}
		}
		if strings.Contains(doc, "Implementation Checklist") {
			t.Fatal("doc still carries the old implementation checklist")
		}
	})

	t.Run("matches the logger scope", func(t *testing.T) {
		if !strings.Contains(logger, "isTTYlessEnvironment") {
			t.Fatal("logger no longer tracks the TTY-less environment")
		}
		if !strings.Contains(logger, "!isTerminal(os.Stdin) && !isTerminal(os.Stdout) && !isTerminal(os.Stderr)") {
			t.Fatal("logger TTY-less scope changed")
		}
		docBytes, err := os.ReadFile(filepath.Join(root, "spec", "tty-less-support.md"))
		if err != nil {
			t.Skip("spec/tty-less-support.md is not part of the Go source snapshot")
		}
		if !regexp.MustCompile(`When headless mode runs without any TTY`).MatchString(string(docBytes)) {
			t.Fatal("doc no longer names the logger scope")
		}
	})
}
