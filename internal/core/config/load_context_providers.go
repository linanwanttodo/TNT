// 按配置加载上下文提供者：始终加载默认提供者，并在配置里声明时加载其它提供者。
// 来源：core/config/loadContextProviders.ts
package config

import (
	"context"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
)

// ConfigContextProvider 是 assistant 配置里的 context 条目（对应 config-yaml 的 context 配置）。
type ConfigContextProvider struct {
	Provider string         `json:"provider"`
	Name     string         `json:"name,omitempty"`
	Params   map[string]any `json:"params,omitempty"`
}

// ContextProviderFactory 按选项构造一个上下文提供者实例。
type ContextProviderFactory func(options map[string]any) core.IContextProvider

// simpleContextProvider 是提供者注册表不可用时的最小回退实现：
// 只暴露标题，符合配置加载层对 description.title / deprecationMessage 的读取。
// shortcut: 仅在 providers 包未加载时使用，生产入口由 providers.init 注入真实工厂。
type simpleContextProvider struct {
	title string
}

func (p *simpleContextProvider) Description() core.ContextProviderDescription {
	return core.ContextProviderDescription{Title: p.title, DisplayTitle: p.title}
}
func (p *simpleContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	return nil, nil
}
func (p *simpleContextProvider) LoadSubmenuItems(ctx context.Context, args core.LoadSubmenuItemsArgs) ([]core.ContextSubmenuItem, error) {
	return nil, nil
}
func (p *simpleContextProvider) DeprecationMessage() *string { return nil }

func simpleProviderFactory(title string) ContextProviderFactory {
	return func(options map[string]any) core.IContextProvider {
		return &simpleContextProvider{title: title}
	}
}

// contextProviderClassFromName 由提供者注册表（core/context/providers）注入；
// 测试可替换本变量。
var contextProviderClassFromName = func(name string) ContextProviderFactory { return nil }

// SetContextProviderRegistry 由 providers 包注入真实提供者注册表与默认工厂。
// 传 nil 的项保持原值，便于测试单独替换。
func SetContextProviderRegistry(
	byName func(name string) ContextProviderFactory,
	defaults map[string]ContextProviderFactory,
	docs ContextProviderFactory,
) {
	if byName != nil {
		contextProviderClassFromName = byName
	}
	for name, factory := range defaults {
		if factory != nil {
			defaultProviderFactories[name] = factory
		}
	}
	if docs != nil {
		docsContextProviderFactory = docs
	}
}

type defaultProviderSpec struct {
	title   string
	factory ContextProviderFactory
}

// defaultProviderFactories 允许测试替换默认提供者工厂以记录构造调用。
var defaultProviderFactories = map[string]ContextProviderFactory{
	"file":         simpleProviderFactory("file"),
	"current-file": simpleProviderFactory("current-file"),
	"diff":         simpleProviderFactory("diff"),
	"terminal":     simpleProviderFactory("terminal"),
	"problems":     simpleProviderFactory("problems"),
	"rules":        simpleProviderFactory("rules"),
}

// defaultProviderSpecs 返回默认提供者顺序（与 TS 数组顺序一致）。
func defaultProviderSpecs() []defaultProviderSpec {
	titles := []string{"file", "current-file", "diff", "terminal", "problems", "rules"}
	specs := make([]defaultProviderSpec, 0, len(titles))
	for _, title := range titles {
		factory := defaultProviderFactories[title]
		if factory == nil {
			factory = simpleProviderFactory(title)
		}
		specs = append(specs, defaultProviderSpec{title: title, factory: factory})
	}
	return specs
}

// docsContextProviderFactory 是 docs 提供者工厂；仅在配置了 docs 时按需加载。
var docsContextProviderFactory = simpleProviderFactory("docs")

// LoadConfigContextProviders 加载上下文提供者。
// 资源/索引类提供者（MCPContextProvider）由 doLoadConfig 另行追加。
func LoadConfigContextProviders(
	configContext []ConfigContextProvider,
	hasDocs bool,
	ideType core.IdeType,
) (providers []core.IContextProvider, errs []ConfigValidationError, err error) {
	wantsDocsFromRegistry := false
	for _, config := range configContext {
		if config.Provider == "docs" {
			wantsDocsFromRegistry = true
			break
		}
	}
	needsDocs := hasDocs && !wantsDocsFromRegistry

	providers = []core.IContextProvider{}
	errs = []ConfigValidationError{}
	defaultSpecs := defaultProviderSpecs()
	defaultProviders := make([]core.IContextProvider, 0, len(defaultSpecs))
	for _, spec := range defaultSpecs {
		defaultProviders = append(defaultProviders, spec.factory(map[string]any{}))
	}

	for _, config := range configContext {
		var factory ContextProviderFactory
		if wantsRegistry := len(configContext) > 0; wantsRegistry {
			factory = contextProviderClassFromName(config.Provider)
		}
		defaultMatch := false
		for _, defaultProvider := range defaultProviders {
			if defaultProvider.Description().Title == config.Provider {
				defaultMatch = true
				break
			}
		}
		if factory == nil && !defaultMatch {
			errs = append(errs, ConfigValidationError{
				Fatal:   false,
				Message: "Unknown context provider " + config.Provider,
			})
			continue
		}
		if factory == nil {
			// TS 在此时会 `new undefined`；Go 侧回退到默认提供者工厂，避免崩溃。
			for _, spec := range defaultSpecs {
				if spec.title == config.Provider {
					factory = spec.factory
					break
				}
			}
		}
		options := map[string]any{"name": config.Name}
		for key, value := range config.Params {
			options[key] = value
		}
		provider, constructErr := constructProvider(factory, options)
		if constructErr != nil {
			return nil, nil, constructErr
		}
		providers = append(providers, provider)
	}

	for i, defaultProvider := range defaultProviders {
		title := defaultProvider.Description().Title
		found := false
		for _, provider := range providers {
			if provider.Description().Title == title {
				found = true
				break
			}
		}
		if !found {
			providers = append(providers, defaultProviders[i])
		}
	}

	if needsDocs && docsContextProviderFactory != nil {
		hasDocsProvider := false
		for _, provider := range providers {
			if provider.Description().Title == "docs" {
				hasDocsProvider = true
				break
			}
		}
		if !hasDocsProvider {
			providers = append(providers, docsContextProviderFactory(map[string]any{}))
		}
	}

	filtered := make([]core.IContextProvider, 0, len(providers))
	for _, provider := range providers {
		if ideType == "jetbrains" {
			title := provider.Description().Title
			if title == "terminal" || title == "problems" {
				continue
			}
		}
		filtered = append(filtered, provider)
	}

	return filtered, errs, nil
}

// constructProvider 调用工厂并把 panic 转成 error（对应 TS 构造器抛错导致 Promise 拒绝）。
func constructProvider(factory ContextProviderFactory, options map[string]any) (provider core.IContextProvider, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			if recoveredErr, ok := recovered.(error); ok {
				err = recoveredErr
			} else {
				err = fmt.Errorf("%v", recovered)
			}
		}
	}()
	return factory(options), nil
}
