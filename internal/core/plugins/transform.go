// 插件 transform SDK：插件在加载后向工具、agent、命令、provider 四个领域注册
// transform，卸载或重载时由 dispose 统一释放；同时提供 TUI 面板与命令的注册入口。
package plugins

import (
	"sync"
	"sync/atomic"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// PluginRef 标识发起注册的插件。
type PluginRef struct {
	ID   string
	Name string
	Path string
}

// TransformContext 是 transform 执行时宿主给出的上下文。
type TransformContext struct {
	Provider string
	Model    string
	CodeMode bool
}

// PluginProvider 是 provider 域中的提供商描述。
type PluginProvider struct {
	Name    string         `json:"name"`
	APIBase string         `json:"apiBase,omitempty"`
	Models  []string       `json:"models,omitempty"`
	Options map[string]any `json:"options,omitempty"`
}

// ToolTransformHook 重写或过滤工具清单。
type ToolTransformHook func(items []core.Tool, ctx TransformContext) []core.Tool

// AgentTransformHook 重写或过滤 agent 清单。
type AgentTransformHook func(items []PluginAgents, ctx TransformContext) []PluginAgents

// CommandTransformHook 重写或过滤命令清单。
type CommandTransformHook func(items []PluginCommands, ctx TransformContext) []PluginCommands

// ProviderTransformHook 重写或过滤 provider 清单。
type ProviderTransformHook func(items []PluginProvider, ctx TransformContext) []PluginProvider

type transformEntry[T any] struct {
	id     uint64
	plugin PluginRef
	hook   func([]T, TransformContext) []T
}

type transformSet[T any] struct {
	mu      sync.RWMutex
	entries []transformEntry[T]
}

var transformEntrySeq atomic.Uint64

func (s *transformSet[T]) add(plugin PluginRef, hook func([]T, TransformContext) []T) func() {
	if hook == nil {
		return func() {}
	}
	entry := transformEntry[T]{id: transformEntrySeq.Add(1), plugin: plugin, hook: hook}
	s.mu.Lock()
	s.entries = append(s.entries, entry)
	s.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			for i, candidate := range s.entries {
				if candidate.id == entry.id {
					s.entries = append(s.entries[:i], s.entries[i+1:]...)
					return
				}
			}
		})
	}
}

func (s *transformSet[T]) apply(items []T, ctx TransformContext) []T {
	s.mu.RLock()
	entries := append([]transformEntry[T](nil), s.entries...)
	s.mu.RUnlock()
	if len(entries) == 0 {
		return items
	}
	// 先复制一层，避免 transform 就地修改缓存的插件加载结果。
	out := append([]T(nil), items...)
	for _, entry := range entries {
		out = entry.hook(out, ctx)
	}
	return out
}

var pluginTransforms = struct {
	tools     transformSet[core.Tool]
	agents    transformSet[PluginAgents]
	commands  transformSet[PluginCommands]
	providers transformSet[PluginProvider]
}{}

// TransformSDK 是插件注册 transform 与 TUI 扩展的句柄；每个注册方法返回只撤销
// 本次注册的 dispose，Dispose 一次性释放该句柄的全部注册。
type TransformSDK struct {
	plugin    PluginRef
	mu        sync.Mutex
	disposers []func()
}

// NewTransformSDK 构造绑定到插件的注册句柄。
func NewTransformSDK(plugin PluginRef) *TransformSDK {
	if plugin.Name == "" {
		plugin.Name = plugin.ID
	}
	if plugin.Name == "" {
		plugin.Name = "anonymous"
	}
	return &TransformSDK{plugin: plugin}
}

// Plugin 返回该句柄所属的插件。
func (s *TransformSDK) Plugin() PluginRef { return s.plugin }

func (s *TransformSDK) track(dispose func()) func() {
	var once sync.Once
	release := func() { once.Do(dispose) }
	s.mu.Lock()
	s.disposers = append(s.disposers, release)
	s.mu.Unlock()
	return release
}

// Tool 注册工具域 transform。
func (s *TransformSDK) Tool(hook ToolTransformHook) func() {
	return s.track(pluginTransforms.tools.add(s.plugin, hook))
}

// Agent 注册 agent 域 transform。
func (s *TransformSDK) Agent(hook AgentTransformHook) func() {
	return s.track(pluginTransforms.agents.add(s.plugin, hook))
}

// Command 注册命令域 transform。
func (s *TransformSDK) Command(hook CommandTransformHook) func() {
	return s.track(pluginTransforms.commands.add(s.plugin, hook))
}

// Provider 注册 provider 域 transform。
func (s *TransformSDK) Provider(hook ProviderTransformHook) func() {
	return s.track(pluginTransforms.providers.add(s.plugin, hook))
}

// Dispose 释放该句柄登记的全部注册；可重复调用。
func (s *TransformSDK) Dispose() {
	s.mu.Lock()
	disposers := s.disposers
	s.disposers = nil
	s.mu.Unlock()
	for _, dispose := range disposers {
		dispose()
	}
}

// ApplyPluginToolTransforms 按注册顺序执行插件工具 transform。
func ApplyPluginToolTransforms(items []core.Tool, ctx TransformContext) []core.Tool {
	return pluginTransforms.tools.apply(items, ctx)
}

// ApplyPluginAgentTransforms 按注册顺序执行插件 agent transform。
func ApplyPluginAgentTransforms(items []PluginAgents, ctx TransformContext) []PluginAgents {
	return pluginTransforms.agents.apply(items, ctx)
}

// ApplyPluginCommandTransforms 按注册顺序执行插件命令 transform。
func ApplyPluginCommandTransforms(items []PluginCommands, ctx TransformContext) []PluginCommands {
	return pluginTransforms.commands.apply(items, ctx)
}

// ApplyPluginProviderTransforms 按注册顺序执行插件 provider transform。
func ApplyPluginProviderTransforms(items []PluginProvider, ctx TransformContext) []PluginProvider {
	return pluginTransforms.providers.apply(items, ctx)
}

// TransformModule 是插件加载后执行的注册函数；返回的 dispose 在卸载时调用。
type TransformModule func(sdk *TransformSDK) (dispose func(), err error)

type registeredTransformModule struct {
	token  uint64
	module TransformModule
}

var (
	transformModuleSeq atomic.Uint64
	transformReconcile sync.Mutex
	transformModules   = struct {
		mu      sync.Mutex
		modules map[string]registeredTransformModule
		active  map[string]func()
	}{
		modules: map[string]registeredTransformModule{},
		active:  map[string]func(){},
	}
)

// RegisterTransformModule 为插件名或插件 ID 登记加载钩子；插件加载后调用 module，
// 插件从加载结果消失时释放该模块的全部注册。返回的函数撤销登记。
func RegisterTransformModule(pluginName string, module TransformModule) func() {
	if pluginName == "" || module == nil {
		return func() {}
	}
	token := transformModuleSeq.Add(1)
	transformModules.mu.Lock()
	transformModules.modules[pluginName] = registeredTransformModule{token: token, module: module}
	transformModules.mu.Unlock()
	return func() {
		var dispose func()
		transformModules.mu.Lock()
		current, exists := transformModules.modules[pluginName]
		if exists && current.token == token {
			delete(transformModules.modules, pluginName)
			dispose = transformModules.active[pluginName]
			delete(transformModules.active, pluginName)
		}
		transformModules.mu.Unlock()
		if dispose != nil {
			dispose()
		}
	}
}

// reconcileTransformModules 让已加载插件与已登记模块对齐：新加载的执行注册，
// 不再加载的释放注册。每个插件加载路径都会调用，因此重载也能生效。
func reconcileTransformModules(loaded []LoadedPlugin) {
	transformReconcile.Lock()
	defer transformReconcile.Unlock()

	refs := make(map[string]PluginRef, len(loaded)*2)
	for _, plugin := range loaded {
		ref := PluginRef{ID: plugin.ID, Name: plugin.Name, Path: plugin.Path}
		refs[plugin.Name] = ref
		refs[plugin.ID] = ref
	}

	type pendingSetup struct {
		key    string
		module TransformModule
		ref    PluginRef
	}
	var releases []func()
	var setups []pendingSetup

	transformModules.mu.Lock()
	for key, dispose := range transformModules.active {
		if _, ok := refs[key]; !ok {
			releases = append(releases, dispose)
			delete(transformModules.active, key)
		}
	}
	for key, entry := range transformModules.modules {
		if _, active := transformModules.active[key]; active {
			continue
		}
		if ref, ok := refs[key]; ok {
			setups = append(setups, pendingSetup{key: key, module: entry.module, ref: ref})
		}
	}
	transformModules.mu.Unlock()

	for _, release := range releases {
		release()
	}

	for _, setup := range setups {
		sdk := NewTransformSDK(setup.ref)
		dispose, err := setup.module(sdk)
		if err != nil {
			util.GetLogger().Warn("Failed to register plugin transforms", map[string]any{"plugin": setup.key, "error": err.Error()})
			sdk.Dispose()
			continue
		}
		release := func() {
			if dispose != nil {
				dispose()
			}
			sdk.Dispose()
		}
		transformModules.mu.Lock()
		transformModules.active[setup.key] = release
		transformModules.mu.Unlock()
	}
}
