// 文件说明：OpenAPI 生成模型 GetPolicy200Response 及 JSON 互转函数。
// 来源：packages/sdk/typescript/api/src/models/GetPolicy200Response.ts
package models

// GetPolicy200Response 对应 TS 接口 GetPolicy200Response。
type GetPolicy200Response struct {
	// Policy 是组织策略配置（任意 JSON 对象）。
	Policy  any     `json:"policy,omitempty"`
	OrgSlug *string `json:"orgSlug,omitempty"`
}

// InstanceOfGetPolicy200Response 判断值是否满足该模型（TS 侧恒为 true）。
func InstanceOfGetPolicy200Response(value any) bool {
	return true
}

func GetPolicy200ResponseFromJSON(data any) GetPolicy200Response {
	return GetPolicy200ResponseFromJSONTyped(data, false)
}

func GetPolicy200ResponseFromJSONTyped(data any, ignoreDiscriminator bool) GetPolicy200Response {
	m := asMap(data)
	if m == nil {
		return GetPolicy200Response{}
	}
	out := GetPolicy200Response{
		OrgSlug: getStringPtr(m, "orgSlug"),
	}
	if v, ok := m["policy"]; ok && v != nil {
		out.Policy = v
	}
	return out
}

func GetPolicy200ResponseToJSON(value *GetPolicy200Response) map[string]any {
	return GetPolicy200ResponseToJSONTyped(value, false)
}

func GetPolicy200ResponseToJSONTyped(value *GetPolicy200Response, ignoreDiscriminator bool) map[string]any {
	if value == nil {
		return nil
	}
	out := map[string]any{
		"policy": value.Policy,
	}
	if value.OrgSlug != nil {
		out["orgSlug"] = *value.OrgSlug
	}
	return out
}
