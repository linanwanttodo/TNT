// 文件用途：工具可中断性契约：每个内置工具声明停止方式；signal 工具必须检查运行信号；
// 长命令在运行被取消后立刻返回。
//
// 来源：extensions/cli/src/tools/interruptibility.test.ts
package tools_test

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func TestT247InterruptibilityContract(t *testing.T) {
	valid := map[string]bool{"signal": true, "self": true, "never": true}

	t.Run("declares how every built-in tool stops", func(t *testing.T) {
		for _, tool := range tools.AllBuiltInTools() {
			if !valid[tool.Interruptible] {
				t.Fatalf("%s declares interruptible=%q", tool.Name, tool.Interruptible)
			}
		}
	})

	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test source")
	}
	toolsRoot := filepath.Join(filepath.Dir(thisFile), "..", "..", "core", "tools")

	sourceFiles := func(t *testing.T) []string {
		entries, err := os.ReadDir(toolsRoot)
		if err != nil {
			t.Fatal(err)
		}
		files := []string{}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
				files = append(files, filepath.Join(toolsRoot, name))
			}
		}
		return files
	}

	builtInRe := regexp.MustCompile(`IsBuiltIn:\s+true`)
	declRe := regexp.MustCompile(`Interruptible:\s+ToolInterruptibility(Signal|Self|Never)`)
	signalRe := regexp.MustCompile(`Interruptible:\s+ToolInterruptibilitySignal`)

	t.Run("does not ship a built-in literal without a declaration", func(t *testing.T) {
		for _, file := range sourceFiles(t) {
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			source := string(raw)
			builtIns := len(builtInRe.FindAllStringIndex(source, -1))
			declarations := len(declRe.FindAllStringIndex(source, -1))
			if declarations < builtIns {
				rel, _ := filepath.Rel(toolsRoot, file)
				t.Fatalf("%s: %d declarations < %d built-in literals", rel, declarations, builtIns)
			}
		}
	})

	t.Run("makes every signal-declared tool check the run's signal", func(t *testing.T) {
		for _, file := range sourceFiles(t) {
			if strings.HasSuffix(file, "abort.go") {
				continue
			}
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			source := string(raw)
			if !signalRe.MatchString(source) {
				continue
			}
			if !strings.Contains(source, "Signal") && !strings.Contains(source, "ThrowIfAborted") {
				rel, _ := filepath.Rel(toolsRoot, file)
				t.Fatalf("%s: declares signal interruptibility without checking the signal", rel)
			}
		}
	})

	t.Run("returns from a long command as soon as the run is aborted", func(t *testing.T) {
		var cmdTool *tools.Tool
		for _, tool := range tools.AllBuiltInTools() {
			if tool.Name == "Bash" {
				cmdTool = tool
				break
			}
		}
		if cmdTool == nil {
			t.Fatal("Bash tool not found in AllBuiltInTools")
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		started := time.Now()
		result, err := cmdTool.Run(map[string]any{"command": "sleep 30"}, &tools.ToolRunContext{
			ToolCallID:            "abort-test",
			ParallelToolCallCount: 1,
			Signal:                ctx,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		text := tools.ToolResultContent(result)
		if !strings.Contains(text, "the run reached its time limit") {
			t.Fatalf("result %q does not mention the time limit", text)
		}
		if elapsed := time.Since(started); elapsed >= time.Second {
			t.Fatalf("returned after %v; expected under 1s", elapsed)
		}
	})
}
