// 解析代理模型名（owner/package/provider/model），供代理层按模型名路由。
//
// 来源：packages/config-yaml/src/modelName.ts
package config_yaml

import (
	"errors"
	"strings"
)

// ProxyModelName 是解析后的代理模型名各段。
type ProxyModelName struct {
	OwnerSlug   string `json:"ownerSlug"   yaml:"ownerSlug"`
	PackageSlug string `json:"packageSlug" yaml:"packageSlug"`
	Provider    string `json:"provider"    yaml:"provider"`
	Model       string `json:"model"       yaml:"model"`
}

// ParseProxyModelName 把 "owner/package/provider/model[/more]" 拆成各段；
// provider 或 model 缺失时返回 "Invalid model format"。
func ParseProxyModelName(modelName string) (ProxyModelName, error) {
	parts := strings.Split(modelName, "/")
	var ownerSlug, packageSlug, provider string
	if len(parts) > 0 {
		ownerSlug = parts[0]
	}
	if len(parts) > 1 {
		packageSlug = parts[1]
	}
	if len(parts) > 2 {
		provider = parts[2]
	}
	model := ""
	if len(parts) > 3 {
		model = strings.Join(parts[3:], "/")
	}
	if provider == "" || model == "" {
		return ProxyModelName{}, errors.New("Invalid model format")
	}
	return ProxyModelName{
		Provider:    provider,
		Model:       model,
		OwnerSlug:   ownerSlug,
		PackageSlug: packageSlug,
	}, nil
}
