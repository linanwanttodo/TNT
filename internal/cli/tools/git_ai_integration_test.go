// 文件用途：Git AI 集成（executeToolCall）测试：编辑类与非编辑类工具都在运行前后触发
// PreToolUse/PostToolUse 跟踪，工具错误照常传播，执行顺序正确。
//
// 来源：extensions/cli/src/tools/gitAiIntegration.test.ts
package tools_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

type t247GitAIPort struct {
	mu        sync.Mutex
	events    []string
	toolNames []string
}

func (g *t247GitAIPort) TrackToolUse(_ context.Context, name string, _ any, hookEventName string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.events = append(g.events, hookEventName)
	g.toolNames = append(g.toolNames, name)
	return nil
}

func t247GitAIServices(port *t247GitAIPort) *engine.EngineServices {
	return &engine.EngineServices{GitAiIntegration: port}
}

func t247RunExecute(t *testing.T, port *t247GitAIPort, call tools.PreprocessedToolCall) (tools.ToolRunResult, error) {
	t.Helper()
	var result tools.ToolRunResult
	var err error
	engine.RunWithEngineServices(context.Background(), t247GitAIServices(port), func(runCtx context.Context) {
		result, err = tools.ExecuteToolCall(call, &tools.ExecuteToolCallOptions{ParallelToolCallCount: 1, Signal: runCtx})
	})
	return result, err
}

func TestT247GitAiIntegrationExecuteToolCall(t *testing.T) {
	makeTool := func(name string, run func(args map[string]any, ctx *tools.ToolRunContext) (tools.ToolRunResult, error)) tools.Tool {
		return tools.Tool{Name: name, Run: run}
	}

	t.Run("should call git-ai before and after Edit tool execution", func(t *testing.T) {
		port := &t247GitAIPort{}
		var runArgs map[string]any
		var runCtx *tools.ToolRunContext
		mock := makeTool("Edit", func(args map[string]any, ctx *tools.ToolRunContext) (tools.ToolRunResult, error) {
			runArgs = args
			runCtx = ctx
			return "Edit completed", nil
		})
		call := tools.PreprocessedToolCall{
			ToolCall: tools.ToolCall{
				ID:            "test-edit-id",
				Name:          "Edit",
				Arguments:     map[string]any{"file_path": "/test/file.ts"},
				ArgumentsStr:  `{"file_path": "/test/file.ts"}`,
				StartNotified: false,
			},
			Tool: mock,
			PreprocessResult: &tools.PreprocessToolCallResult{
				Args:    map[string]any{"resolvedPath": "/test/file.ts", "oldContent": "old", "newContent": "new"},
				Context: &tools.ToolCallIDRef{ToolCallID: "test-edit-id"},
			},
		}
		result, err := t247RunExecute(t, port, call)
		if err != nil {
			t.Fatal(err)
		}
		if result != "Edit completed" {
			t.Fatalf("result = %#v", result)
		}
		if len(port.events) != 2 || port.events[0] != "PreToolUse" || port.events[1] != "PostToolUse" {
			t.Fatalf("events = %v", port.events)
		}
		if runArgs["resolvedPath"] != "/test/file.ts" || runArgs["oldContent"] != "old" || runArgs["newContent"] != "new" {
			t.Fatalf("run args = %#v", runArgs)
		}
		if runCtx == nil || runCtx.ToolCallID != "test-edit-id" || runCtx.ParallelToolCallCount != 1 {
			t.Fatalf("run ctx = %#v", runCtx)
		}
	})

	t.Run("should call git-ai before and after MultiEdit tool execution", func(t *testing.T) {
		port := &t247GitAIPort{}
		mock := makeTool("MultiEdit", func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
			return "MultiEdit completed", nil
		})
		call := tools.PreprocessedToolCall{
			ToolCall: tools.ToolCall{ID: "test-multiedit-id", Name: "MultiEdit", Arguments: map[string]any{"file_path": "/test/file.ts"}},
			Tool:     mock,
			PreprocessResult: &tools.PreprocessToolCallResult{
				Args: map[string]any{"file_path": "/test/file.ts", "edits": []any{}},
			},
		}
		if _, err := t247RunExecute(t, port, call); err != nil {
			t.Fatal(err)
		}
		if len(port.events) != 2 || port.events[0] != "PreToolUse" || port.events[1] != "PostToolUse" {
			t.Fatalf("events = %v", port.events)
		}
	})

	t.Run("should call git-ai before and after Write tool execution", func(t *testing.T) {
		port := &t247GitAIPort{}
		mock := makeTool("Write", func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
			return "Write completed", nil
		})
		call := tools.PreprocessedToolCall{
			ToolCall: tools.ToolCall{ID: "test-write-id", Name: "Write", Arguments: map[string]any{"filepath": "/test/newfile.ts"}},
			Tool:     mock,
			PreprocessResult: &tools.PreprocessToolCallResult{
				Args: map[string]any{"filepath": "/test/newfile.ts", "content": "new content"},
			},
		}
		if _, err := t247RunExecute(t, port, call); err != nil {
			t.Fatal(err)
		}
		if len(port.events) != 2 {
			t.Fatalf("events = %v", port.events)
		}
	})

	t.Run("should complete file edit even if git-ai tracking encounters errors internally", func(t *testing.T) {
		port := &t247GitAIPort{}
		ran := false
		mock := makeTool("Edit", func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
			ran = true
			return "Edit completed despite internal error", nil
		})
		call := tools.PreprocessedToolCall{
			ToolCall: tools.ToolCall{ID: "test-id", Name: "Edit", Arguments: map[string]any{}},
			Tool:     mock,
			PreprocessResult: &tools.PreprocessToolCallResult{
				Args: map[string]any{"resolvedPath": "/test/file.ts"},
			},
		}
		result, err := t247RunExecute(t, port, call)
		if err != nil {
			t.Fatal(err)
		}
		if result != "Edit completed despite internal error" || !ran || len(port.events) != 2 {
			t.Fatalf("result=%#v ran=%v events=%v", result, ran, port.events)
		}
	})

	for _, name := range []string{"Bash", "Read", "Grep"} {
		name := name
		t.Run("should call trackToolUse for "+name+" tool", func(t *testing.T) {
			port := &t247GitAIPort{}
			ran := false
			mock := makeTool(name, func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
				ran = true
				return "ok", nil
			})
			call := tools.PreprocessedToolCall{
				ToolCall: tools.ToolCall{ID: "test-" + name, Name: name, Arguments: map[string]any{}},
				Tool:     mock,
			}
			if _, err := t247RunExecute(t, port, call); err != nil {
				t.Fatal(err)
			}
			if len(port.events) != 2 || !ran {
				t.Fatalf("events=%v ran=%v", port.events, ran)
			}
		})
	}

	t.Run("should propagate tool execution errors", func(t *testing.T) {
		port := &t247GitAIPort{}
		mock := makeTool("Edit", func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
			return nil, errors.New("Tool execution failed")
		})
		call := tools.PreprocessedToolCall{
			ToolCall: tools.ToolCall{ID: "test-id", Name: "Edit", Arguments: map[string]any{}},
			Tool:     mock,
			PreprocessResult: &tools.PreprocessToolCallResult{
				Args: map[string]any{"resolvedPath": "/test/file.ts"},
			},
		}
		_, err := t247RunExecute(t, port, call)
		if err == nil || !strings.Contains(err.Error(), "Tool execution failed") {
			t.Fatalf("err = %v", err)
		}
		if len(port.events) == 0 || port.events[0] != "PreToolUse" {
			t.Fatalf("events = %v", port.events)
		}
	})

	t.Run("should execute in correct order: PreToolUse -> tool.run -> PostToolUse", func(t *testing.T) {
		order := []string{}
		mock := makeTool("Edit", func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
			order = append(order, "tool:run")
			return "result", nil
		})
		call := tools.PreprocessedToolCall{
			ToolCall: tools.ToolCall{ID: "test-id", Name: "Edit", Arguments: map[string]any{}},
			Tool:     mock,
			PreprocessResult: &tools.PreprocessToolCallResult{
				Args: map[string]any{"resolvedPath": "/test/file.ts"},
			},
		}
		// 用包装端口把 hook 调用也记入顺序。
		ordered := &t247OrderedGitAI{order: &order}
		var runErr error
		engine.RunWithEngineServices(context.Background(), &engine.EngineServices{GitAiIntegration: ordered}, func(runCtx context.Context) {
			_, runErr = tools.ExecuteToolCall(call, &tools.ExecuteToolCallOptions{ParallelToolCallCount: 1, Signal: runCtx})
		})
		if runErr != nil {
			t.Fatal(runErr)
		}
		want := []string{"git-ai:PreToolUse", "tool:run", "git-ai:PostToolUse"}
		if len(order) != 3 || order[0] != want[0] || order[1] != want[1] || order[2] != want[2] {
			t.Fatalf("order = %v, want %v", order, want)
		}
	})
}

type t247OrderedGitAI struct {
	order *[]string
	mu    sync.Mutex
}

func (g *t247OrderedGitAI) TrackToolUse(_ context.Context, _ string, _ any, hookEventName string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	*g.order = append(*g.order, "git-ai:"+hookEventName)
	return nil
}
