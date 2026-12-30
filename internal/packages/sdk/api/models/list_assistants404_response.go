// 文件说明：OpenAPI 生成模型 ListAssistants404Response 及 JSON 互转函数。
// 来源：packages/sdk/typescript/api/src/models/ListAssistants404Response.ts
package models

// ListAssistants404Response 对应 TS 接口 ListAssistants404Response。
type ListAssistants404Response struct {
	Message *string `json:"message,omitempty"`
}

// InstanceOfListAssistants404Response 判断值是否满足该模型（TS 侧恒为 true）。
func InstanceOfListAssistants404Response(value any) bool {
	return true
}

func ListAssistants404ResponseFromJSON(data any) ListAssistants404Response {
	return ListAssistants404ResponseFromJSONTyped(data, false)
}

func ListAssistants404ResponseFromJSONTyped(data any, ignoreDiscriminator bool) ListAssistants404Response {
	m := asMap(data)
	if m == nil {
		return ListAssistants404Response{}
	}
	return ListAssistants404Response{
		Message: getStringPtr(m, "message"),
	}
}

func ListAssistants404ResponseToJSON(value *ListAssistants404Response) map[string]any {
	return ListAssistants404ResponseToJSONTyped(value, false)
}

func ListAssistants404ResponseToJSONTyped(value *ListAssistants404Response, ignoreDiscriminator bool) map[string]any {
	if value == nil {
		return nil
	}
	out := map[string]any{}
	if value.Message != nil {
		out["message"] = *value.Message
	}
	return out
}
