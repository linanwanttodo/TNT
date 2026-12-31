package plugins

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func TestTransformSDKRegistersAndDisposes(t *testing.T) {
	sdk := NewTransformSDK(PluginRef{Name: "demo"})
	defer sdk.Dispose()

	toolDispose := sdk.Tool(func(items []core.Tool, _ TransformContext) []core.Tool {
		return append(items, core.Tool{Function: core.ToolFunction{Name: "PluginTool"}})
	})
	sdk.Agent(func(items []PluginAgents, _ TransformContext) []PluginAgents {
		return append(items, PluginAgents{Name: "demo:agent"})
	})
	sdk.Command(func(items []PluginCommands, _ TransformContext) []PluginCommands {
		return append(items, PluginCommands{Name: "demo:cmd"})
	})
	sdk.Provider(func(items []PluginProvider, _ TransformContext) []PluginProvider {
		return append(items, PluginProvider{Name: "demo-provider"})
	})
	sdk.TUIPanel(TUIPanel{Title: "Demo", Render: func(width int) string {
		return strings.Repeat("x", width)
	}})
	sdk.TUICommand(TUICommand{Name: "demo-hello", Description: "say hi", Run: func(args []string) (string, error) {
		return "hello " + strings.Join(args, " "), nil
	}})

	if got := ApplyPluginToolTransforms(nil, TransformContext{Provider: "openai"}); len(got) != 1 || got[0].Function.Name != "PluginTool" {
		t.Fatalf("tool transforms = %#v", got)
	}
	if got := ApplyPluginAgentTransforms(nil, TransformContext{}); len(got) != 1 || got[0].Name != "demo:agent" {
		t.Fatalf("agent transforms = %#v", got)
	}
	if got := ApplyPluginCommandTransforms(nil, TransformContext{}); len(got) != 1 || got[0].Name != "demo:cmd" {
		t.Fatalf("command transforms = %#v", got)
	}
	if got := ApplyPluginProviderTransforms(nil, TransformContext{}); len(got) != 1 || got[0].Name != "demo-provider" {
		t.Fatalf("provider transforms = %#v", got)
	}

	panels := TUIPanels()
	if len(panels) != 1 || panels[0].Title != "Demo" || panels[0].Plugin != "demo" {
		t.Fatalf("panels = %#v", panels)
	}
	if rendered := RenderTUIPanels(3); len(rendered) != 1 || rendered[0] != "Demo\nxxx" {
		t.Fatalf("rendered panels = %#v", rendered)
	}
	command, ok := FindTUICommand("/Demo-Hello")
	if !ok || command.Plugin != "demo" || command.Description != "say hi" {
		t.Fatalf("tui command = %#v, ok = %v", command, ok)
	}
	if output, err := command.Run([]string{"world"}); err != nil || output != "hello world" {
		t.Fatalf("command output = %q, err = %v", output, err)
	}

	// 单条注册撤销只影响它自己。
	toolDispose()
	if got := ApplyPluginToolTransforms(nil, TransformContext{}); len(got) != 0 {
		t.Fatalf("tool transforms after dispose = %#v", got)
	}
	if got := ApplyPluginAgentTransforms(nil, TransformContext{}); len(got) != 1 {
		t.Fatalf("agent transforms should survive tool dispose: %#v", got)
	}

	sdk.Dispose()
	if got := ApplyPluginAgentTransforms(nil, TransformContext{}); len(got) != 0 {
		t.Fatalf("agent transforms after dispose = %#v", got)
	}
	if got := ApplyPluginCommandTransforms(nil, TransformContext{}); len(got) != 0 {
		t.Fatalf("command transforms after dispose = %#v", got)
	}
	if got := ApplyPluginProviderTransforms(nil, TransformContext{}); len(got) != 0 {
		t.Fatalf("provider transforms after dispose = %#v", got)
	}
	if len(TUIPanels()) != 0 || len(TUICommands()) != 0 {
		t.Fatalf("tui entries after dispose: panels=%d commands=%d", len(TUIPanels()), len(TUICommands()))
	}
}

func TestTransformModuleFollowsPluginLifecycle(t *testing.T) {
	cacheRoot := loaderTestEnv(t)
	root := loaderInstallRoot(cacheRoot, "acme", "demo", "1.0.0")
	loaderWriteJSON(t, filepath.Join(root, ".claude-plugin", "plugin.json"), map[string]any{
		"name":    "demo",
		"version": "1.0.0",
	})

	disposed := false
	unregister := RegisterTransformModule("demo", func(sdk *TransformSDK) (func(), error) {
		sdk.Command(func(items []PluginCommands, _ TransformContext) []PluginCommands {
			return append(items, PluginCommands{Name: "demo:injected", Description: "injected"})
		})
		sdk.Agent(func(items []PluginAgents, _ TransformContext) []PluginAgents {
			return append(items, PluginAgents{Name: "demo:agent"})
		})
		sdk.Provider(func(items []PluginProvider, _ TransformContext) []PluginProvider {
			return append(items, PluginProvider{Name: "demo-provider"})
		})
		sdk.Tool(func(items []core.Tool, _ TransformContext) []core.Tool {
			return append(items, core.Tool{Function: core.ToolFunction{Name: "DemoPluginTool"}})
		})
		sdk.TUICommand(TUICommand{Name: "demo-tui", Run: func([]string) (string, error) {
			return "tui", nil
		}})
		return func() { disposed = true }, nil
	})
	defer unregister()

	result := LoadAllPlugins()
	if !containsPluginCommand(result.Commands, "demo:injected") {
		t.Fatalf("commands = %#v", result.Commands)
	}
	if len(result.Agents) != 1 || result.Agents[0].Name != "demo:agent" {
		t.Fatalf("agents = %#v", result.Agents)
	}
	if len(result.Providers) != 1 || result.Providers[0].Name != "demo-provider" {
		t.Fatalf("providers = %#v", result.Providers)
	}
	if _, ok := FindTUICommand("demo-tui"); !ok {
		t.Fatal("tui command not registered")
	}
	appliedTools := tools.ApplyToolTransforms(nil, tools.ToolTransformContext{Provider: "openai"})
	if !containsToolName(appliedTools, "DemoPluginTool") {
		t.Fatalf("tools = %#v", appliedTools)
	}

	// 卸载插件后，加载对账应释放模块注册：四个域与 TUI 入口都恢复。
	if err := os.RemoveAll(root); err != nil {
		t.Fatalf("remove plugin: %v", err)
	}
	InvalidatePluginCache()
	result = LoadAllPlugins()
	if !disposed {
		t.Fatal("module dispose was not called after unload")
	}
	if containsPluginCommand(result.Commands, "demo:injected") {
		t.Fatalf("commands after unload = %#v", result.Commands)
	}
	if len(result.Agents) != 0 || len(result.Providers) != 0 {
		t.Fatalf("agents=%#v providers=%#v after unload", result.Agents, result.Providers)
	}
	if _, ok := FindTUICommand("demo-tui"); ok {
		t.Fatal("tui command survived unload")
	}
	if containsToolName(tools.ApplyToolTransforms(nil, tools.ToolTransformContext{}), "DemoPluginTool") {
		t.Fatal("tool transform survived unload")
	}
}

func TestTransformModuleSetupErrorIsIsolated(t *testing.T) {
	cacheRoot := loaderTestEnv(t)
	root := loaderInstallRoot(cacheRoot, "acme", "broken", "1.0.0")
	loaderWriteJSON(t, filepath.Join(root, ".claude-plugin", "plugin.json"), map[string]any{"name": "broken"})

	unregister := RegisterTransformModule("broken", func(sdk *TransformSDK) (func(), error) {
		sdk.Command(func(items []PluginCommands, _ TransformContext) []PluginCommands {
			return append(items, PluginCommands{Name: "broken:cmd"})
		})
		return nil, errors.New("boom")
	})
	defer unregister()

	result := LoadAllPlugins()
	if containsPluginCommand(result.Commands, "broken:cmd") {
		t.Fatalf("failed setup leaked command: %#v", result.Commands)
	}
	if len(result.Plugins) != 1 || result.Plugins[0].Name != "broken" {
		t.Fatalf("plugins = %#v", result.Plugins)
	}
}

func containsPluginCommand(commands []PluginCommands, name string) bool {
	for _, command := range commands {
		if command.Name == name {
			return true
		}
	}
	return false
}

func containsToolName(items []core.Tool, name string) bool {
	for _, item := range items {
		if item.Function.Name == name {
			return true
		}
	}
	return false
}
