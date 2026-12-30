// 文件说明：OpenAPI 生成模型 ListAssistants401Response 及 JSON 互转函数。
// 来源：packages/sdk/typescript/api/src/models/ListAssistants401Response.ts
package models

// ListAssistants401Response 对应 TS 接口 ListAssistants401Response。
type ListAssistants401Response struct {
	Message *string `json:"message,omitempty"`
}

// InstanceOfListAssistants401Response 判断值是否满足该模型（TS 侧恒为 true）。
func InstanceOfListAssistants401Response(value any) bool {
	return true
}

func ListAssistants401ResponseFromJSON(data any) ListAssistants401Response {
	return ListAssistants401ResponseFromJSONTyped(data, false)
}

func ListAssistants401ResponseFromJSONTyped(data any, ignoreDiscriminator bool) ListAssistants401Response {
	m := asMap(data)
	if m == nil {
		return ListAssistants401Response{}
	}
	return ListAssistants401Response{
		Message: getStringPtr(m, "message"),
	}
}

func ListAssistants401ResponseToJSON(value *ListAssistants401Response) map[string]any {
	return ListAssistants401ResponseToJSONTyped(value, false)
}

func ListAssistants401ResponseToJSONTyped(value *ListAssistants401Response, ignoreDiscriminator bool) map[string]any {
	if value == nil {
		return nil
	}
	out := map[string]any{}
	if value.Message != nil {
		out["message"] = *value.Message
	}
	return out
}
