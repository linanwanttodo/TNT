// 文件用途：工具 transform（注册/过滤/重写/dispose/reload）、默认 Code Mode 与按模型工具策略测试。
package tools

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func testChatTool(name, description string) core.Tool {
	return core.Tool{
		Type: "function",
		Function: core.ToolFunction{
			Name:        name,
			Description: description,
			Parameters:  map[string]any{"type": "object"},
		},
	}
}

func namesOf(items []core.Tool) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, item := range items {
		out[item.Function.Name] = true
	}
	return out
}

func TestCodeModeDefaultOn(t *testing.T) {
	if !codeModeValue("", false, nil, false) {
		t.Fatal("Code Mode 应默认开启")
	}
	if codeModeValue("0", true, nil, false) {
		t.Fatal("TNT_CODE_MODE=0 应关闭 Code Mode")
	}
	if !codeModeValue("true", true, nil, false) {
		t.Fatal("TNT_CODE_MODE=true 应开启 Code Mode")
	}
	if codeModeValue("", false, false, true) {
		t.Fatal("settings.codeMode=false 应回退关闭")
	}
	if !codeModeValue("", false, true, true) {
		t.Fatal("settings.codeMode=true 应开启")
	}
}

func TestToolTransformRegisterFilterRewriteDispose(t *testing.T) {
	items := []core.Tool{testChatTool("Read", "read"), testChatTool("Write", "write")}

	dispose := RegisterToolTransform("test-filter", func(list []core.Tool, ctx ToolTransformContext) []core.Tool {
		out := make([]core.Tool, 0, len(list))
		for _, item := range list {
			if item.Function.Name == "Write" {
				continue
			}
			if ctx.Provider == "anthropic" {
				item.Function.Description = "rewritten:" + ctx.Model
			}
			out = append(out, item)
		}
		return out
	})
	defer dispose()

	got := ApplyToolTransforms(items, ToolTransformContext{Provider: "anthropic", Model: "claude-x", CodeMode: true})
	if len(got) != 1 || got[0].Function.Name != "Read" {
		t.Fatalf("filter result = %+v, want only Read", got)
	}
	if got[0].Function.Description != "rewritten:claude-x" {
		t.Fatalf("description = %q, want rewritten", got[0].Function.Description)
	}

	if !DisposeToolTransform("test-filter") {
		t.Fatal("DisposeToolTransform 应返回 true")
	}
	if len(ApplyToolTransforms(items, ToolTransformContext{})) != 2 {
		t.Fatal("dispose 后 transform 不应再生效")
	}
	if len(ToolTransformSnapshot()) != 0 {
		t.Fatalf("snapshot = %d, want 0", len(ToolTransformSnapshot()))
	}
}

func TestToolTransformSourceReloadAndDispose(t *testing.T) {
	version := 1
	dispose := RegisterToolTransformSource("test-source", func() []ToolTransformEntry {
		return []ToolTransformEntry{{
			ID: "versioned",
			Apply: func(items []core.Tool, ctx ToolTransformContext) []core.Tool {
				for i := range items {
					items[i].Function.Description = versionLabel(version)
				}
				return items
			},
		}}
	})
	defer dispose()

	applyOnce := func() string {
		got := ApplyToolTransforms([]core.Tool{testChatTool("Read", "read")}, ToolTransformContext{})
		if len(got) != 1 {
			t.Fatalf("len = %d, want 1", len(got))
		}
		return got[0].Function.Description
	}

	if got := applyOnce(); got != "v1" {
		t.Fatalf("description = %q, want v1", got)
	}
	version = 2
	ReloadToolTransforms()
	if got := applyOnce(); got != "v2" {
		t.Fatalf("reload 后 description = %q, want v2", got)
	}
	dispose()
	if got := applyOnce(); got != "read" {
		t.Fatalf("source dispose 后 description = %q, want 原值", got)
	}
}

func versionLabel(v int) string {
	if v == 1 {
		return "v1"
	}
	return "v2"
}

func TestModelToolPolicyByModel(t *testing.T) {
	items := []core.Tool{
		testChatTool("Read", "read"),
		testChatTool("List", "list"),
		testChatTool("Edit", "edit"),
		testChatTool("Write", "write"),
		testChatTool("ApplyPatch", "patch"),
		testChatTool(CodeModeTool.Name, "code"),
	}

	t.Run("code mode off keeps native tools", func(t *testing.T) {
		policy := ResolveModelToolPolicy("ollama", "llama3", false)
		got := namesOf(ApplyModelToolPolicy(items, policy))
		for _, want := range []string{"Read", "List", "Edit", "Write", CodeModeTool.Name} {
			if !got[want] {
				t.Fatalf("want %s kept, got %v", want, got)
			}
		}
	})

	t.Run("local provider routes covered tools through Code Mode", func(t *testing.T) {
		policy := ResolveModelToolPolicy("ollama", "llama3", true)
		if !policy.CodeModeOnly {
			t.Fatal("ollama 应走 Code Mode 策略")
		}
		got := namesOf(ApplyModelToolPolicy(items, policy))
		if got["Read"] || got["List"] {
			t.Fatalf("Read/List 应被隐藏，got %v", got)
		}
		if !got[CodeModeTool.Name] || !got["Edit"] || !got["Write"] {
			t.Fatalf("Code/Edit/Write 应保留，got %v", got)
		}
	})

	t.Run("code mode tool absent falls back to native tools", func(t *testing.T) {
		withoutCode := []core.Tool{testChatTool("Read", "read"), testChatTool("List", "list")}
		policy := ResolveModelToolPolicy("ollama", "llama3", true)
		if got := namesOf(ApplyModelToolPolicy(withoutCode, policy)); !got["Read"] || !got["List"] {
			t.Fatalf("Code 缺失时原生工具应保留，got %v", got)
		}
	})

	t.Run("gpt-5 family uses patch editing", func(t *testing.T) {
		policy := ResolveModelToolPolicy("openai", "gpt-5.2", true)
		got := namesOf(ApplyModelToolPolicy(items, policy))
		if got["Edit"] || got["Write"] {
			t.Fatalf("Edit/Write 应被隐藏，got %v", got)
		}
		if !got["ApplyPatch"] || !got["Read"] {
			t.Fatalf("ApplyPatch/Read 应保留，got %v", got)
		}
	})

	t.Run("cloud model keeps native tools alongside Code", func(t *testing.T) {
		policy := ResolveModelToolPolicy("anthropic", "claude-sonnet-4", true)
		if policy.CodeModeOnly {
			t.Fatal("anthropic 不应强制 Code Mode")
		}
		got := namesOf(ApplyModelToolPolicy(items, policy))
		if !got["Read"] || !got[CodeModeTool.Name] {
			t.Fatalf("Read/Code 都应保留，got %v", got)
		}
	})
}
