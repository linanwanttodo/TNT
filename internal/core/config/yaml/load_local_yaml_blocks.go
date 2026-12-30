// 本地 YAML block 的展开方式：把所有本地块组成一个 assistant，再按本地 assistant 展开。
//
// 展开逻辑依赖 @tnt/config-yaml（batch 04，尚未落盘），此处通过可替换钩子接入。
//
// 来源：core/config/yaml/loadLocalYamlBlocks.ts
package yaml

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
)

// PlatformClient 是平台密钥解析端口（LocalPlatformClient 实现）。
type PlatformClient interface {
	ResolveFQSNs(ctx context.Context, fqsns []FQSN) []*SecretResult
}

// UnrollOptions 是 config-yaml 展开调用选项。
type UnrollOptions struct {
	CurrentUserSlug string
	PlatformClient  PlatformClient
	RenderSecrets   bool
	InjectBlocks    []PackageIdentifier
}

// UnrollAssistantFromContentFn 是 config-yaml unrollAssistantFromContent 的钩子。
var UnrollAssistantFromContentFn = func(
	ctx context.Context,
	identifier PackageIdentifier,
	content string,
	registryClient *RegistryClient,
	options UnrollOptions,
) (ConfigResult, error) {
	return ConfigResult{}, nil
}

// UnrollLocalYamlBlocks 展开全部本地 YAML 块。
func UnrollLocalYamlBlocks(ctx context.Context, packageIdentifiers []PackageIdentifier, ide core.IDE, registryClient *RegistryClient) ConfigResult {
	result, err := UnrollAssistantFromContentFn(ctx,
		PackageIdentifier{URIType: "file", FileURI: ""},
		"name: FILLER\nschema: v1\nversion: 0.0.1",
		registryClient,
		UnrollOptions{
			CurrentUserSlug: "",
			PlatformClient:  NewLocalPlatformClient(ide),
			RenderSecrets:   true,
			InjectBlocks:    packageIdentifiers,
		},
	)
	if err != nil {
		message := "An unknown error occurred while loading local YAML blocks"
		if err != nil {
			message += ": " + err.Error()
		}
		return ConfigResult{
			Config: nil,
			Errors: []ConfigValidationError{{Message: message, Fatal: false}},
		}
	}
	return ConfigResult{
		Config:                result.Config,
		Errors:                result.Errors,
		ConfigLoadInterrupted: false,
	}
}
