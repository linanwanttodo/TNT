// HookService 的 once 接线测试：进程级 once 集合跨事件与配置重载保留，并按会话隔离。
//
// 来源：extensions/cli/src/hooks/hookServiceOnce.test.ts
package hooks

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	corehooks "github.com/linanwanttodo/TNT/internal/core/hooks"
)

func onceServiceInput(workDir string) corehooks.PreToolUseInput {
	return corehooks.PreToolUseInput{
		HookInputBase: corehooks.HookInputBase{
			SessionID:      "sess-1",
			TranscriptPath: "",
			Cwd:            workDir,
		},
		HookEventName: "PreToolUse",
		ToolName:      "Bash",
		ToolInput:     map[string]any{"command": "ls"},
		ToolUseID:     "tool-1",
	}
}

func configureOnceService(service *corehooks.HookService, command string) {
	state := service.GetState()
	state.Disabled = false
	state.Config["PreToolUse"] = []corehooks.HookMatcherGroup{{
		Matcher: "*",
		Hooks: []corehooks.HookHandler{{
			Type:    "command",
			Command: command,
			Once:    true,
		}},
	}}
}

func readCounterFile(t *testing.T, path string) int {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read counter: %v", err)
	}
	value, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
	return value
}

func TestHookServiceOnceRunsFirstEventOnly(t *testing.T) {
	workDir := t.TempDir()
	fixtures := newHookFixture(t)
	counter := filepath.Join(workDir, "service-once-count")
	service := corehooks.NewHookService()
	configureOnceService(service, fixtures.bump(counter))

	ctx := context.Background()
	service.FireEvent(ctx, onceServiceInput(workDir))
	service.FireEvent(ctx, onceServiceInput(workDir))

	if runs := readCounterFile(t, counter); runs != 1 {
		t.Fatalf("runs = %d, want 1", runs)
	}
	state := service.GetState()
	if len(state.OnceKeys["sess-1"]) != 1 {
		t.Fatalf("onceKeys[sess-1] size = %d, want 1", len(state.OnceKeys["sess-1"]))
	}
}

func TestHookServiceOnceKeepsSpentHandlersAcrossConfigReload(t *testing.T) {
	workDir := t.TempDir()
	fixtures := newHookFixture(t)
	counter := filepath.Join(workDir, "reload-count")
	service := corehooks.NewHookService()
	configureOnceService(service, fixtures.bump(counter))

	ctx := context.Background()
	service.FireEvent(ctx, onceServiceInput(workDir))
	// 重载会替换触发时使用的配置；once 集合是进程对它已经运行过的记忆，所以同一 handler 仍然算已用掉。
	service.ReloadConfig()
	configureOnceService(service, fixtures.bump(counter))
	service.FireEvent(ctx, onceServiceInput(workDir))

	if runs := readCounterFile(t, counter); runs != 1 {
		t.Fatalf("runs = %d, want 1", runs)
	}
}

func TestHookServiceOnceKeepsStatePerSession(t *testing.T) {
	workDir := t.TempDir()
	fixtures := newHookFixture(t)
	counterA := filepath.Join(workDir, "session-a-count")
	counterB := filepath.Join(workDir, "session-b-count")
	service := corehooks.NewHookService()
	configureOnceService(service, fixtures.bump(counterA))

	ctx := context.Background()
	service.FireEvent(ctx, onceServiceInput(workDir))
	configureOnceService(service, fixtures.bump(counterB))
	second := onceServiceInput(workDir)
	second.SessionID = "sess-2"
	service.FireEvent(ctx, second)

	if runs := readCounterFile(t, counterA); runs != 1 {
		t.Errorf("session A runs = %d, want 1", runs)
	}
	if runs := readCounterFile(t, counterB); runs != 1 {
		t.Errorf("session B runs = %d, want 1", runs)
	}
	state := service.GetState()
	if len(state.OnceKeys["sess-1"]) != 1 || len(state.OnceKeys["sess-2"]) != 1 {
		t.Errorf("once key sizes = %d/%d, want 1/1", len(state.OnceKeys["sess-1"]), len(state.OnceKeys["sess-2"]))
	}
}
