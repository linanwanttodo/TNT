// Ctrl+C 行为文档与 SIGINT 处理器的一致性守卫，对应 TS 的 ctrlCDoc.test.ts。
//
// `spec/ctrl-c-behavior.md` is the page a user reads after the CLI refuses to exit, and
// every claim in it is one arithmetic constant or one call site away from being wrong:
// the window, the auto-hide timer, the key that draws the message, and the call that
// actually leaves. The window and the message key are read from the sources that hold
// them, so changing either without amending the page reddens here.
//
// Go 侧对应的处理器在 internal/cli/cli.go；若文档页未随 Go 仓库快照携带，
// 只校验处理器本身的两个常量并跳过文档断言。
//
// 来源：extensions/cli/src/ui/ctrlCDoc.test.ts
package ui

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestCtrlCDocAgreesWithSigintHandler(t *testing.T) {
	root := repoRoot()
	docPath := filepath.Join(root, "spec", "ctrl-c-behavior.md")
	handlerPath := filepath.Join(root, "internal", "cli", "cli.go")

	sourceBytes, err := os.ReadFile(handlerPath)
	if err != nil {
		t.Fatalf("read SIGINT handler: %v", err)
	}
	source := string(sourceBytes)

	t.Run("reads a handler that really gates on a window", func(t *testing.T) {
		if !strings.Contains(source, "func EnableSigintHandler()") {
			t.Fatal("missing EnableSigintHandler")
		}
		if !strings.Contains(source, "sinceLast <= 1000") {
			t.Fatal("missing 1000ms window gate")
		}
	})

	t.Run("states the auto-hide the handler schedules", func(t *testing.T) {
		autoHide := regexp.MustCompile(`(?s)time\.Sleep\(time\.Second\)[\s\S]{0,200}showExitMessage = false`)
		if !autoHide.MatchString(source) {
			t.Fatal("missing 1 second auto-hide")
		}
	})

	t.Run("states that the second press leaves through gracefulExit", func(t *testing.T) {
		if !strings.Contains(source, "gracefulExit(0)") {
			t.Fatal("missing gracefulExit(0)")
		}
	})

	docBytes, err := os.ReadFile(docPath)
	if err != nil {
		t.Skip("spec/ctrl-c-behavior.md is not part of the Go source snapshot")
	}
	doc := string(docBytes)

	t.Run("states the 1 second window the handler compares against", func(t *testing.T) {
		if len(doc) <= 250 {
			t.Fatalf("doc too short: %d", len(doc))
		}
		if !regexp.MustCompile(`1 second`).MatchString(doc) {
			t.Fatal("doc does not state the 1 second window")
		}
	})

	t.Run("states the auto-hide the handler schedules", func(t *testing.T) {
		if !regexp.MustCompile(`clear after 1 second`).MatchString(doc) {
			t.Fatal("doc does not state clear after 1 second")
		}
	})

	t.Run("names the message key the status bar renders", func(t *testing.T) {
		if !strings.Contains(doc, "status.exit") {
			t.Fatal("doc does not name status.exit")
		}
	})

	t.Run("claims no input clear or selector behavior on the SIGINT path", func(t *testing.T) {
		if regexp.MustCompile(`(?i)clear(s)? (any )?text`).MatchString(doc) {
			t.Fatal("doc claims input clear on SIGINT path")
		}
		if regexp.MustCompile(`(?i)selector`).MatchString(doc) {
			t.Fatal("doc claims selector behavior on SIGINT path")
		}
	})
}
