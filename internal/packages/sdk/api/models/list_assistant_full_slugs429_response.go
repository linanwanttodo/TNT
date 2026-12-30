// 文件说明：OpenAPI 生成模型 ListAssistantFullSlugs429Response 及 JSON 互转函数。
// 来源：packages/sdk/typescript/api/src/models/ListAssistantFullSlugs429Response.ts
package models

// ListAssistantFullSlugs429Response 对应 TS 接口 ListAssistantFullSlugs429Response。
type ListAssistantFullSlugs429Response struct {
	Message *string `json:"message,omitempty"`
}

// InstanceOfListAssistantFullSlugs429Response 判断值是否满足该模型（TS 侧恒为 true）。
func InstanceOfListAssistantFullSlugs429Response(value any) bool {
	return true
}

func ListAssistantFullSlugs429ResponseFromJSON(data any) ListAssistantFullSlugs429Response {
	return ListAssistantFullSlugs429ResponseFromJSONTyped(data, false)
}

func ListAssistantFullSlugs429ResponseFromJSONTyped(data any, ignoreDiscriminator bool) ListAssistantFullSlugs429Response {
	m := asMap(data)
	if m == nil {
		return ListAssistantFullSlugs429Response{}
	}
	return ListAssistantFullSlugs429Response{
		Message: getStringPtr(m, "message"),
	}
}

func ListAssistantFullSlugs429ResponseToJSON(value *ListAssistantFullSlugs429Response) map[string]any {
	return ListAssistantFullSlugs429ResponseToJSONTyped(value, false)
}

func ListAssistantFullSlugs429ResponseToJSONTyped(value *ListAssistantFullSlugs429Response, ignoreDiscriminator bool) map[string]any {
	if value == nil {
		return nil
	}
	out := map[string]any{}
	if value.Message != nil {
		out["message"] = *value.Message
	}
	return out
}
