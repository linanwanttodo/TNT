// Profile 生命周期管理：缓存/加载某个 profile 的配置，并串行化并发加载。
// 来源：core/config/ProfileLifecycleManager.ts
package config

import (
	"context"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// FullSlug 对应 @tnt/config-yaml 的 FullSlug。
type FullSlug struct {
	OwnerSlug   string `json:"ownerSlug"`
	PackageSlug string `json:"packageSlug"`
	VersionSlug string `json:"versionSlug"`
}

// ConfigResult 对应 @tnt/config-yaml 的 ConfigResult<T>。
type ConfigResult[T any] struct {
	Config                *T                      `json:"config,omitempty"`
	Errors                []ConfigValidationError `json:"errors,omitempty"`
	ConfigLoadInterrupted bool                    `json:"configLoadInterrupted"`
	ConfigName            string                  `json:"configName,omitempty"`
}

// ProfileDescription 描述一个配置 profile。
type ProfileDescription struct {
	FullSlug FullSlug                `json:"fullSlug"`
	Title    string                  `json:"title"`
	ID       string                  `json:"id"`
	IconURL  string                  `json:"iconUrl"`
	Errors   []ConfigValidationError `json:"errors,omitempty"`
	URI      string                  `json:"uri"`
	RawYaml  *string                 `json:"rawYaml,omitempty"`
}

// IProfileLoader 是 profile 加载器接口（对应 profile/IProfileLoader.ts）。
// shortcut: 03.2 的 profile 子包尚未落盘，先在此定义窄接口；落盘后对齐命名。
type IProfileLoader interface {
	Description() ProfileDescription
	DoLoadConfig(ctx context.Context) (ConfigResult[core.TntConfig], error)
	SetIsActive(isActive bool)
}

// ProfileLifecycleManager 管理单个 profile 的配置缓存与加载。
type ProfileLifecycleManager struct {
	profileLoader IProfileLoader
	ide           core.IDE

	mu                       sync.Mutex
	savedConfigResult        *ConfigResult[core.TntConfig]
	savedBrowserConfigResult *ConfigResult[core.BrowserSerializedTntConfig]
	pending                  chan struct{}
	pendingResult            *ConfigResult[core.TntConfig]
}

// NewProfileLifecycleManager 创建 profile 生命周期管理器。
func NewProfileLifecycleManager(profileLoader IProfileLoader, ide core.IDE) *ProfileLifecycleManager {
	return &ProfileLifecycleManager{profileLoader: profileLoader, ide: ide}
}

// ProfileDescription 返回底层加载器的 profile 描述。
func (p *ProfileLifecycleManager) ProfileDescription() ProfileDescription {
	return p.profileLoader.Description()
}

// ClearConfig 清空缓存的配置结果。
func (p *ProfileLifecycleManager) ClearConfig() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.savedConfigResult = nil
	p.savedBrowserConfigResult = nil
	p.pending = nil
}

// ReloadConfig 清除缓存并强制重新加载。
func (p *ProfileLifecycleManager) ReloadConfig(ctx context.Context, additionalContextProviders []core.IContextProvider) ConfigResult[core.TntConfig] {
	p.mu.Lock()
	p.savedConfigResult = nil
	p.savedBrowserConfigResult = nil
	p.pending = nil
	p.mu.Unlock()
	return p.LoadConfig(ctx, additionalContextProviders, true)
}

// LoadConfig 加载配置；非强制时复用缓存或正在进行的加载（并发安全）。
func (p *ProfileLifecycleManager) LoadConfig(ctx context.Context, additionalContextProviders []core.IContextProvider, forceReload bool) ConfigResult[core.TntConfig] {
	p.mu.Lock()
	if !forceReload {
		if p.savedConfigResult != nil {
			result := *p.savedConfigResult
			p.mu.Unlock()
			return result
		}
		if p.pending != nil {
			wait := p.pending
			p.mu.Unlock()
			<-wait
			p.mu.Lock()
			result := *p.pendingResult
			p.mu.Unlock()
			return result
		}
	}
	wait := make(chan struct{})
	p.pending = wait
	p.mu.Unlock()

	result := p.loadConfigUncached(ctx, additionalContextProviders)

	p.mu.Lock()
	p.pendingResult = &result
	p.savedConfigResult = &result
	p.pending = nil
	close(wait)
	p.mu.Unlock()
	return result
}

func (p *ProfileLifecycleManager) loadConfigUncached(ctx context.Context, additionalContextProviders []core.IContextProvider) ConfigResult[core.TntConfig] {
	result, err := p.profileLoader.DoLoadConfig(ctx)
	if err != nil {
		util.GetLogger().Error(err, "context", "profile_config_loading")
		message := "Error loading config"
		if err.Error() != "" {
			message = err.Error() + "\n"
		}
		return ConfigResult[core.TntConfig]{
			Errors:                []ConfigValidationError{{Fatal: true, Message: message}},
			ConfigLoadInterrupted: true,
		}
	}
	if result.Config != nil {
		result.Config.ContextProviders = append(result.Config.ContextProviders, additionalContextProviders...)
	}
	return result
}

// GetSerializedConfig 返回序列化后的浏览器端配置。
func (p *ProfileLifecycleManager) GetSerializedConfig(ctx context.Context, additionalContextProviders []core.IContextProvider) ConfigResult[core.BrowserSerializedTntConfig] {
	p.mu.Lock()
	if p.savedBrowserConfigResult != nil {
		result := *p.savedBrowserConfigResult
		p.mu.Unlock()
		return result
	}
	p.mu.Unlock()

	result := p.LoadConfig(ctx, additionalContextProviders, false)
	if result.Config == nil {
		return ConfigResult[core.BrowserSerializedTntConfig]{
			Errors:                result.Errors,
			ConfigLoadInterrupted: result.ConfigLoadInterrupted,
			ConfigName:            result.ConfigName,
		}
	}
	serialized, err := finalToBrowserConfig(ctx, *result.Config, p.ide)
	if err != nil {
		return ConfigResult[core.BrowserSerializedTntConfig]{
			Errors:                append(result.Errors, ConfigValidationError{Fatal: false, Message: err.Error()}),
			ConfigLoadInterrupted: result.ConfigLoadInterrupted,
			ConfigName:            result.ConfigName,
		}
	}
	return ConfigResult[core.BrowserSerializedTntConfig]{
		Config:                &serialized,
		Errors:                result.Errors,
		ConfigLoadInterrupted: result.ConfigLoadInterrupted,
		ConfigName:            result.ConfigName,
	}
}
