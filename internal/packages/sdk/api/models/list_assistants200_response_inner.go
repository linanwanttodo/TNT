// 文件说明：OpenAPI 生成模型 ListAssistants200ResponseInner 及 JSON 互转函数。
// 来源：packages/sdk/typescript/api/src/models/ListAssistants200ResponseInner.ts
package models

// ListAssistants200ResponseInner 对应 TS 接口 ListAssistants200ResponseInner。
type ListAssistants200ResponseInner struct {
	ConfigResult   ListAssistants200ResponseInnerConfigResult `json:"configResult"`
	OwnerSlug      string                                     `json:"ownerSlug"`
	PackageSlug    string                                     `json:"packageSlug"`
	IconURL        *string                                    `json:"iconUrl,omitempty"`
	OnPremProxyURL *string                                    `json:"onPremProxyUrl,omitempty"`
	UseOnPremProxy *bool                                      `json:"useOnPremProxy,omitempty"`
	RawYAML        *string                                    `json:"rawYaml,omitempty"`
}

// InstanceOfListAssistants200ResponseInner 检查必填字段是否存在。
func InstanceOfListAssistants200ResponseInner(value any) bool {
	switch v := value.(type) {
	case *ListAssistants200ResponseInner:
		return v != nil
	case map[string]any:
		return hasKey(v, "configResult") && hasKey(v, "ownerSlug") && hasKey(v, "packageSlug")
	default:
		return false
	}
}

func ListAssistants200ResponseInnerFromJSON(data any) ListAssistants200ResponseInner {
	return ListAssistants200ResponseInnerFromJSONTyped(data, false)
}

func ListAssistants200ResponseInnerFromJSONTyped(data any, ignoreDiscriminator bool) ListAssistants200ResponseInner {
	m := asMap(data)
	if m == nil {
		return ListAssistants200ResponseInner{}
	}
	return ListAssistants200ResponseInner{
		ConfigResult:   ListAssistants200ResponseInnerConfigResultFromJSON(m["configResult"]),
		OwnerSlug:      getString(m, "ownerSlug"),
		PackageSlug:    getString(m, "packageSlug"),
		IconURL:        getStringPtr(m, "iconUrl"),
		OnPremProxyURL: getStringPtr(m, "onPremProxyUrl"),
		UseOnPremProxy: getBoolPtr(m, "useOnPremProxy"),
		RawYAML:        getStringPtr(m, "rawYaml"),
	}
}

func ListAssistants200ResponseInnerToJSON(value *ListAssistants200ResponseInner) map[string]any {
	return ListAssistants200ResponseInnerToJSONTyped(value, false)
}

func ListAssistants200ResponseInnerToJSONTyped(value *ListAssistants200ResponseInner, ignoreDiscriminator bool) map[string]any {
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
