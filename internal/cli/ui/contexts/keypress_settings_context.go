// 文本缓冲依赖的最小设置面：TNT 没有 gemini 的设置存储，两个通用开关保持 false。
//
// 来源：extensions/cli/src/ui/contexts/KeypressSettingsContext.ts
package contexts

import "sync"

// KeypressGeneralSettings 是缓冲会读取的两个开关。
type KeypressGeneralSettings struct {
	DebugKeystrokeLogging bool
	OpenEditorInNewWindow bool
}

// KeypressMergedSettings 对应 settings.merged。
type KeypressMergedSettings struct {
	General KeypressGeneralSettings
}

// KeypressSettings 是设置上下文的值。
type KeypressSettings struct {
	Merged KeypressMergedSettings
}

// DefaultKeypressSettings 返回默认设置（两个开关均为 false）。
func DefaultKeypressSettings() KeypressSettings {
	return KeypressSettings{Merged: KeypressMergedSettings{General: KeypressGeneralSettings{
		DebugKeystrokeLogging: false,
		OpenEditorInNewWindow: false,
	}}}
}

// KeypressSettingsContext 是可在运行时替换的提供者。
type KeypressSettingsContext struct {
	mu       sync.RWMutex
	settings KeypressSettings
}

// NewKeypressSettingsContext 创建带默认值的上下文。
func NewKeypressSettingsContext() *KeypressSettingsContext {
	return &KeypressSettingsContext{settings: DefaultKeypressSettings()}
}

// Provide 覆盖当前设置（对应 Provider 组件）。
func (c *KeypressSettingsContext) Provide(settings KeypressSettings) {
	c.mu.Lock()
	c.settings = settings
	c.mu.Unlock()
}

// UseSettings 读取当前设置。
func (c *KeypressSettingsContext) UseSettings() KeypressSettings {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.settings
}
