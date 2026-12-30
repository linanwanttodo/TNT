// Profile 加载器接口：抽象不同的配置获取方式（本地文件、hub 等）。
//
// 来源：core/config/profile/IProfileLoader.ts
package profile

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
)

// ProfileSlug 是 profile 的包标识三元组。
type ProfileSlug struct {
	OwnerSlug   string `json:"ownerSlug"`
	PackageSlug string `json:"packageSlug"`
	VersionSlug string `json:"versionSlug"`
}

// ProfileDescription 是 profile 选择器展示的描述。
type ProfileDescription struct {
	ID       string                             `json:"id"`
	FullSlug ProfileSlug                        `json:"fullSlug"`
	IconURL  string                             `json:"iconUrl"`
	Title    string                             `json:"title"`
	Errors   []coreconfig.ConfigValidationError `json:"errors,omitempty"`
	URI      string                             `json:"uri"`
	RawYAML  string                             `json:"rawYaml,omitempty"`
}

// ConfigResult 是加载配置的结果（Config 为 nil 表示加载中断）。
type ConfigResult struct {
	Config                *core.TntConfig
	Errors                []coreconfig.ConfigValidationError
	ConfigLoadInterrupted bool
	ConfigName            string
}

// IProfileLoader 管理一个 profile 的配置加载与激活状态。
type IProfileLoader interface {
	GetDescription() *ProfileDescription
	DoLoadConfig(ctx context.Context) (ConfigResult, error)
	SetIsActive(isActive bool)
}
