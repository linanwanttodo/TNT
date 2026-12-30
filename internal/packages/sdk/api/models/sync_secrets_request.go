// 文件说明：OpenAPI 生成模型 SyncSecretsRequest 及 JSON 互转函数。
// 来源：packages/sdk/typescript/api/src/models/SyncSecretsRequest.ts
package models

// SyncSecretsRequest 对应 TS 接口 SyncSecretsRequest。
type SyncSecretsRequest struct {
	// Fqsns 是待解析的 Fully Qualified Secret Names。
	Fqsns        []any   `json:"fqsns"`
	OrgScopeID   *string `json:"orgScopeId,omitempty"`
	OrgScopeSlug *string `json:"orgScopeSlug,omitempty"`
}

// InstanceOfSyncSecretsRequest 检查必填字段 fqsns 是否存在。
func InstanceOfSyncSecretsRequest(value any) bool {
	switch v := value.(type) {
	case *SyncSecretsRequest:
		return v != nil
	case map[string]any:
		return hasKey(v, "fqsns")
	default:
		return false
	}
}

func SyncSecretsRequestFromJSON(data any) SyncSecretsRequest {
	return SyncSecretsRequestFromJSONTyped(data, false)
}

func SyncSecretsRequestFromJSONTyped(data any, ignoreDiscriminator bool) SyncSecretsRequest {
	m := asMap(data)
	if m == nil {
		return SyncSecretsRequest{}
	}
	out := SyncSecretsRequest{
		OrgScopeID:   getStringPtr(m, "orgScopeId"),
		OrgScopeSlug: getStringPtr(m, "orgScopeSlug"),
	}
	if arr, ok := m["fqsns"].([]any); ok {
		out.Fqsns = arr
	}
	return out
}

func SyncSecretsRequestToJSON(value *SyncSecretsRequest) map[string]any {
	return SyncSecretsRequestToJSONTyped(value, false)
}

func SyncSecretsRequestToJSONTyped(value *SyncSecretsRequest, ignoreDiscriminator bool) map[string]any {
	if value == nil {
		return nil
	}
	out := map[string]any{
		"fqsns": value.Fqsns,
	}
	if value.OrgScopeID != nil {
		out["orgScopeId"] = *value.OrgScopeID
	}
	if value.OrgScopeSlug != nil {
		out["orgScopeSlug"] = *value.OrgScopeSlug
	}
	return out
}
