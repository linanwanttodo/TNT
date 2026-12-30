// 客户端密钥渲染：把 unrolled 配置里的 secrets 模板替换为用户密钥值或具体密钥位置。
//
// 来源：packages/config-yaml/src/load/clientRender.ts
package load

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/interfaces"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

// RenderSecrets 渲染 unrolled 配置里的密钥模板并重新校验配置。
func RenderSecrets(
	packageIdentifier interfaces.PackageIdentifier,
	unrolledConfigContent string,
	clientSecretStore interfaces.SecretStore,
	platformClient interfaces.PlatformClient,
) (schemas.AssistantUnrolled, error) {
	secrets := GetTemplateVariables(unrolledConfigContent)

	secretsTemplateData := map[string]string{}
	unresolvedFQSNs := make([]interfaces.FQSN, 0, len(secrets))
	for _, secret := range secrets {
		fqsn, err := interfaces.DecodeFQSN(strings.Replace(secret, "secrets.", "", 1))
		if err != nil {
			return nil, err
		}
		unresolvedFQSNs = append(unresolvedFQSNs, fqsn)
	}

	// 本地模式不使用 platformClient。
	if platformClient != nil {
		secretResults, err := platformClient.ResolveFQSNs(unresolvedFQSNs)
		if err != nil {
			return nil, err
		}
		for _, secretResult := range secretResults {
			if secretResult == nil {
				continue
			}
			encodedFQSN := interfaces.EncodeFQSN(secretResult.FQSN)
			if secretResult.Value != nil {
				secretsTemplateData[encodedFQSN] = *secretResult.Value
			}
			if secretResult.Value != nil {
				secretsTemplateData["secrets."+encodedFQSN] = *secretResult.Value
			} else {
				encodedLocation, err := interfaces.EncodeSecretLocation(secretResult.SecretLocation)
				if err != nil {
					return nil, err
				}
				secretsTemplateData["secrets."+encodedFQSN] = "${{ secrets." + encodedLocation + " }}"
			}
		}
	}

	renderedYAML := FillTemplateVariables(unrolledConfigContent, secretsTemplateData)
	return ParseAssistantUnrolled(renderedYAML)
}

// PackageIdentifierToShorthandSlug 返回短 slug：slug 型为 owner/package，文件型为 "/"。
func PackageIdentifierToShorthandSlug(id interfaces.PackageIdentifier) string {
	switch id.URIType {
	case interfaces.URITypeSlug:
		return id.FullSlug.OwnerSlug + "/" + id.FullSlug.PackageSlug
	case interfaces.URITypeFile:
		return "/"
	}
	return ""
}

// GetUnrenderedSecretLocation 提取字符串中唯一 secrets 模板对应的密钥位置；
// 不是合法密钥位置时返回 nil。
func GetUnrenderedSecretLocation(value *string) *interfaces.SecretLocation {
	if value == nil || *value == "" {
		return nil
	}
	templateVars := GetTemplateVariables(*value)
	if len(templateVars) != 1 {
		return nil
	}
	parts := strings.Split(templateVars[0], "secrets.")
	if len(parts) < 2 {
		return nil
	}
	location, err := interfaces.DecodeSecretLocation(parts[1])
	if err != nil {
		return nil
	}
	return &location
}
