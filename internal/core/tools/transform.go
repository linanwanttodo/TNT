// 文件用途：工具注册表的 transform 钩子与按模型工具策略：按 provider/模型重写或过滤
// 工具 schema，支持动态 reload 与 dispose；模型策略决定哪些工具走原生、哪些只经 Code Mode。
package tools

import (
	"path"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
)

// ToolTransformContext 是一次请求对应的 provider/模型与 Code Mode 状态。
type ToolTransformContext struct {
	Provider string
	Model    string
	CodeMode bool
}

// ToolTransformHook 按上下文重写或过滤工具 schema。
type ToolTransformHook func(items []core.Tool, ctx ToolTransformContext) []core.Tool

// ToolTransformEntry 是一个具名 transform。
type ToolTransformEntry struct {
	ID    string
	Apply ToolTransformHook
}

// ToolTransformSource 在 reload 时重新给出该来源当前的全部 transform。
type ToolTransformSource func() []ToolTransformEntry

type registeredToolSource struct {
	id   string
	load ToolTransformSource
}

var (
	toolTransformMu      sync.RWMutex
	toolTransforms       []ToolTransformEntry
	sourceToolTransforms []ToolTransformEntry
	toolTransformSources []registeredToolSource
)

// RegisterToolTransform 注册静态 transform；返回的 dispose 只移除本次注册。
func RegisterToolTransform(id string, apply ToolTransformHook) (dispose func()) {
	toolTransformMu.Lock()
	toolTransforms = append(toolTransforms, ToolTransformEntry{ID: id, Apply: apply})
	toolTransformMu.Unlock()
	return func() { DisposeToolTransform(id) }
}

// DisposeToolTransform 移除具名 transform，返回是否真的移除了。
func DisposeToolTransform(id string) bool {
	toolTransformMu.Lock()
	defer toolTransformMu.Unlock()
	for i, entry := range toolTransforms {
		if entry.ID == id {
			toolTransforms = append(toolTransforms[:i], toolTransforms[i+1:]...)
			return true
		}
	}
	return false
}

// RegisterToolTransformSource 注册可按需重载的 transform 来源；返回的 dispose 移除该来源及其 transform。
func RegisterToolTransformSource(id string, load ToolTransformSource) (dispose func()) {
	toolTransformMu.Lock()
	toolTransformSources = append(toolTransformSources, registeredToolSource{id: id, load: load})
	toolTransformMu.Unlock()
	ReloadToolTransforms()
	return func() {
		toolTransformMu.Lock()
		for i, source := range toolTransformSources {
			if source.id == id {
				toolTransformSources = append(toolTransformSources[:i], toolTransformSources[i+1:]...)
				break
			}
		}
		toolTransformMu.Unlock()
		ReloadToolTransforms()
	}
}

// ReloadToolTransforms 重新调用每个来源的 load，替换该来源此前提供的 transform。
func ReloadToolTransforms() {
	toolTransformMu.Lock()
	sources := append([]registeredToolSource(nil), toolTransformSources...)
	toolTransformMu.Unlock()

	rebuilt := make([]ToolTransformEntry, 0)
	for _, source := range sources {
		for _, entry := range source.load() {
			if entry.Apply != nil {
				rebuilt = append(rebuilt, entry)
			}
		}
	}

	toolTransformMu.Lock()
	sourceToolTransforms = rebuilt
	toolTransformMu.Unlock()
}

// ToolTransformSnapshot 返回当前 transform 列表（只读检查用）。
func ToolTransformSnapshot() []ToolTransformEntry {
	toolTransformMu.RLock()
	defer toolTransformMu.RUnlock()
	return append(append([]ToolTransformEntry{}, toolTransforms...), sourceToolTransforms...)
}

// ApplyToolTransforms 按注册顺序执行 transform 并返回结果。
func ApplyToolTransforms(items []core.Tool, ctx ToolTransformContext) []core.Tool {
	toolTransformMu.RLock()
	entries := append(append([]ToolTransformEntry(nil), toolTransforms...), sourceToolTransforms...)
	toolTransformMu.RUnlock()
	out := items
	for _, entry := range entries {
		if entry.Apply != nil {
			out = entry.Apply(out, ctx)
		}
	}
	return out
}

// ModelToolPolicy 按模型决定原生工具与 Code Mode 的分工。
type ModelToolPolicy struct {
	// CodeModeOnly 表示 Code Mode 已覆盖的只读工具只经 Code 调用，不再暴露原生 schema。
	CodeModeOnly bool
	// Hidden 是模型不应看到的原生工具名。
	Hidden map[string]bool
}

// codemodeCoveredTools 是 Code Mode 脚本已经能调用的原生工具名。
var codemodeCoveredTools = map[string]bool{
	"Read": true, "List": true, "Glob": true, "Search": true, "AstSearch": true,
	"CodebaseSearch": true, "Fetch": true, "Diff": true,
	"Diagnostics": true, "CheckBackgroundJob": true,
}

// ResolveModelToolPolicy 按 provider/模型与 Code Mode 开关给出策略。
func ResolveModelToolPolicy(provider, model string, codeMode bool) ModelToolPolicy {
	policy := ModelToolPolicy{Hidden: map[string]bool{}}
	if usesPatchTool(model) {
		policy.Hidden["Edit"] = true
		policy.Hidden["Write"] = true
		policy.Hidden["MultiEdit"] = true
	}
	if !codeMode {
		return policy
	}
	if modelToolRoute(provider, model) == "codemode" {
		policy.CodeModeOnly = true
		for name := range codemodeCoveredTools {
			policy.Hidden[name] = true
		}
	}
	return policy
}

// ApplyModelToolPolicy 按策略过滤原生工具；Code 工具不在清单时不隐藏 Code Mode 覆盖的工具。
func ApplyModelToolPolicy(items []core.Tool, policy ModelToolPolicy) []core.Tool {
	if len(policy.Hidden) == 0 {
		return items
	}
	hasCode := false
	for _, item := range items {
		if item.Function.Name == CodeModeTool.Name {
			hasCode = true
			break
		}
	}
	out := make([]core.Tool, 0, len(items))
	for _, item := range items {
		name := item.Function.Name
		if policy.Hidden[name] && (!policy.CodeModeOnly || hasCode || !codemodeCoveredTools[name]) {
			continue
		}
		out = append(out, item)
	}
	return out
}

// modelToolRoute 返回模型的工具路由：settings.toolPolicy 的模式优先，否则按 provider 默认。
func modelToolRoute(provider, model string) string {
	defer func() { _ = recover() }()
	settings := config.LoadSettings(workspaceRoot())
	if table, ok := settings["toolPolicy"].(map[string]any); ok {
		targets := []string{strings.ToLower(model), strings.ToLower(provider + "/" + model)}
		for pattern, value := range table {
			route, _ := value.(string)
			if route != "native" && route != "codemode" {
				continue
			}
			for _, target := range targets {
				if matched, _ := path.Match(strings.ToLower(pattern), target); matched {
					return route
				}
			}
		}
	}
	switch strings.ToLower(provider) {
	case "ollama", "vllm", "llamacpp", "llama.cpp", "lmstudio":
		return "codemode"
	}
	return "native"
}

// usesPatchTool 判断模型是否更适合补丁式编辑。
func usesPatchTool(model string) bool {
	id := strings.ToLower(model)
	return strings.Contains(id, "gpt-5") || strings.Contains(id, "gpt5")
}
