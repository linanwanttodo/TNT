// 文件说明：OpenAPI 生成模型 ListAssistants200ResponseInnerConfigResult 及 JSON 互转函数。
// 来源：packages/sdk/typescript/api/src/models/ListAssistants200ResponseInnerConfigResult.ts
package models

// ListAssistants200ResponseInnerConfigResult 对应 TS 接口 ListAssistants200ResponseInnerConfigResult。
type ListAssistants200ResponseInnerConfigResult struct {
	// Config 是 unroll 后的 assistant 配置（任意 JSON 对象，可为 null）。
	Config                any      `json:"config"`
	ConfigLoadInterrupted bool     `json:"configLoadInterrupted"`
	Errors                []string `json:"errors,omitempty"`
}

// InstanceOfListAssistants200ResponseInnerConfigResult 检查必填字段是否存在。
func InstanceOfListAssistants200ResponseInnerConfigResult(value any) bool {
	switch v := value.(type) {
	case *ListAssistants200ResponseInnerConfigResult:
		return v != nil
	case map[string]any:
		return hasKey(v, "config") && hasKey(v, "configLoadInterrupted")
	default:
		return false
	}
}

func ListAssistants200ResponseInnerConfigResultFromJSON(data any) ListAssistants200ResponseInnerConfigResult {
	return ListAssistants200ResponseInnerConfigResultFromJSONTyped(data, false)
}

func ListAssistants200ResponseInnerConfigResultFromJSONTyped(data any, ignoreDiscriminator bool) ListAssistants200ResponseInnerConfigResult {
	m := asMap(data)
	if m == nil {
		return ListAssistants200ResponseInnerConfigResult{}
	}
	out := ListAssistants200ResponseInnerConfigResult{
		Config: m["config"],
		Errors: getStringSlice(m, "errors"),
	}
	if b, ok := m["configLoadInterrupted"].(bool); ok {
		out.ConfigLoadInterrupted = b
	}
	return out
}

func ListAssistants200ResponseInnerConfigResultToJSON(value *ListAssistants200ResponseInnerConfigResult) map[string]any {
	return ListAssistants200ResponseInnerConfigResultToJSONTyped(value, false)
}

func ListAssistants200ResponseInnerConfigResultToJSONTyped(value *ListAssistants200ResponseInnerConfigResult, ignoreDiscriminator bool) map[string]any {
	if value == nil {
		return nil
	}
	out := map[string]any{
		"config":                value.Config,
		"configLoadInterrupted": value.ConfigLoadInterrupted,
	}
	if value.Errors != nil {
		out["errors"] = value.Errors
	}
	return out
}
