// 文件说明：OpenAPI 生成模型 GetAssistant200Response 及 JSON 互转函数。
// 来源：packages/sdk/typescript/api/src/models/GetAssistant200Response.ts
package models

// GetAssistant200Response 对应 TS 接口 GetAssistant200Response。
type GetAssistant200Response struct {
	ConfigResult   ListAssistants200ResponseInnerConfigResult `json:"configResult"`
	OwnerSlug      string                                     `json:"ownerSlug"`
	PackageSlug    string                                     `json:"packageSlug"`
	IconURL        *string                                    `json:"iconUrl,omitempty"`
	OnPremProxyURL *string                                    `json:"onPremProxyUrl,omitempty"`
	UseOnPremProxy *bool                                      `json:"useOnPremProxy,omitempty"`
	RawYAML        *string                                    `json:"rawYaml,omitempty"`
}

// InstanceOfGetAssistant200Response 检查必填字段是否存在。
func InstanceOfGetAssistant200Response(value any) bool {
	switch v := value.(type) {
	case *GetAssistant200Response:
		return v != nil
	case map[string]any:
		return hasKey(v, "configResult") && hasKey(v, "ownerSlug") && hasKey(v, "packageSlug")
	default:
		return false
	}
}

func GetAssistant200ResponseFromJSON(data any) GetAssistant200Response {
	return GetAssistant200ResponseFromJSONTyped(data, false)
}

func GetAssistant200ResponseFromJSONTyped(data any, ignoreDiscriminator bool) GetAssistant200Response {
	m := asMap(data)
	if m == nil {
		return GetAssistant200Response{}
	}
	return GetAssistant200Response{
		ConfigResult:   ListAssistants200ResponseInnerConfigResultFromJSON(m["configResult"]),
		OwnerSlug:      getString(m, "ownerSlug"),
		PackageSlug:    getString(m, "packageSlug"),
		IconURL:        getStringPtr(m, "iconUrl"),
		OnPremProxyURL: getStringPtr(m, "onPremProxyUrl"),
		UseOnPremProxy: getBoolPtr(m, "useOnPremProxy"),
		RawYAML:        getStringPtr(m, "rawYaml"),
	}
}

func GetAssistant200ResponseToJSON(value *GetAssistant200Response) map[string]any {
	return GetAssistant200ResponseToJSONTyped(value, false)
}

func GetAssistant200ResponseToJSONTyped(value *GetAssistant200Response, ignoreDiscriminator bool) map[string]any {
	if value == nil {
		return nil
	}
	out := map[string]any{
		"configResult": ListAssistants200ResponseInnerConfigResultToJSON(&value.ConfigResult),
		"ownerSlug":    value.OwnerSlug,
		"packageSlug":  value.PackageSlug,
	}
	if value.IconURL != nil {
		out["iconUrl"] = *value.IconURL
	}
	if value.OnPremProxyURL != nil {
		out["onPremProxyUrl"] = *value.OnPremProxyURL
	}
	if value.UseOnPremProxy != nil {
		out["useOnPremProxy"] = *value.UseOnPremProxy
	}
	if value.RawYAML != nil {
		out["rawYaml"] = *value.RawYAML
	}
	return out
}
