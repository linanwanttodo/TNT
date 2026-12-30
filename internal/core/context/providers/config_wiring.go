// 把上下文提供者注册表接入配置加载层（legacy JSON 配置路径的 default/custom 提供者）。
package providers

import (
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
)

func init() {
	byName := func(name string) config.ContextProviderFactory {
		cls := ContextProviderClassFromName(core.ContextProviderName(name))
		if cls == nil {
			return nil
		}
		class := *cls
		return func(options map[string]any) core.IContextProvider { return class.New(options) }
	}
	defaults := map[string]config.ContextProviderFactory{}
	for _, name := range []string{"file", "current-file", "diff", "terminal", "problems", "rules", "docs"} {
		if factory := byName(name); factory != nil {
			defaults[name] = factory
		}
	}
	config.SetContextProviderRegistry(byName, defaults, byName("docs"))
}
