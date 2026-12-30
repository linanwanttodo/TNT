// 键匹配器与键绑定配置的上下文：没有 Provider 时回退到内置默认值，
// 让测试无需显式包裹即可运行。
//
// 来源：extensions/cli/src/ui/hooks/useKeyMatchers.tsx
package hooks

import (
	"sync"

	"github.com/linanwanttodo/TNT/internal/cli/ui/key"
)

// KeyMatchersContext 同时持有当前匹配器与生成它们的绑定配置（TS 的两个 Context 合并为一个状态对象）。
type KeyMatchersContext struct {
	mu       sync.RWMutex
	matchers key.KeyMatchers
	config   key.KeyBindingConfig
}

// NewKeyMatchersContext 创建上下文；matchers 为 nil 时用内置默认匹配器，
// config 为 nil 时用内置默认绑定配置。
func NewKeyMatchersContext(matchers key.KeyMatchers, config key.KeyBindingConfig) *KeyMatchersContext {
	if matchers == nil {
		matchers = key.DefaultKeyMatchers
	}
	if config == nil {
		config = key.DefaultKeyBindingConfig
	}
	return &KeyMatchersContext{matchers: matchers, config: config}
}

// DefaultKeyMatchersContext 返回未包裹 Provider 时的默认上下文。
func DefaultKeyMatchersContext() *KeyMatchersContext {
	return NewKeyMatchersContext(nil, nil)
}

// Provide 覆盖匹配器与绑定配置（对应 KeyMatchersProvider）；config 为 nil 时保持默认。
func (c *KeyMatchersContext) Provide(matchers key.KeyMatchers, config key.KeyBindingConfig) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if matchers == nil {
		matchers = key.DefaultKeyMatchers
	}
	if config == nil {
		config = key.DefaultKeyBindingConfig
	}
	c.matchers = matchers
	c.config = config
}

// UseKeyMatchers 读取当前匹配器；nil 上下文返回默认值。
func (c *KeyMatchersContext) UseKeyMatchers() key.KeyMatchers {
	if c == nil {
		return key.DefaultKeyMatchers
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.matchers == nil {
		return key.DefaultKeyMatchers
	}
	return c.matchers
}

// UseKeyBindingConfig 读取当前绑定配置；nil 上下文返回默认值。
func (c *KeyMatchersContext) UseKeyBindingConfig() key.KeyBindingConfig {
	if c == nil {
		return key.DefaultKeyBindingConfig
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.config == nil {
		return key.DefaultKeyBindingConfig
	}
	return c.config
}
