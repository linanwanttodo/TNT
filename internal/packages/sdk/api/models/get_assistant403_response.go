// 文件说明：OpenAPI 生成模型 GetAssistant403Response 及 JSON 互转函数。
// 来源：packages/sdk/typescript/api/src/models/GetAssistant403Response.ts
package models

// GetAssistant403Response 对应 TS 接口 GetAssistant403Response。
type GetAssistant403Response struct {
	Message *string `json:"message,omitempty"`
}

// InstanceOfGetAssistant403Response 判断值是否满足该模型（TS 侧恒为 true）。
func InstanceOfGetAssistant403Response(value any) bool {
	return true
}

func GetAssistant403ResponseFromJSON(data any) GetAssistant403Response {
	return GetAssistant403ResponseFromJSONTyped(data, false)
}

func GetAssistant403ResponseFromJSONTyped(data any, ignoreDiscriminator bool) GetAssistant403Response {
	m := asMap(data)
	if m == nil {
		return GetAssistant403Response{}
	}
	return GetAssistant403Response{
		Message: getStringPtr(m, "message"),
	}
}

func GetAssistant403ResponseToJSON(value *GetAssistant403Response) map[string]any {
	return GetAssistant403ResponseToJSONTyped(value, false)
}

func GetAssistant403ResponseToJSONTyped(value *GetAssistant403Response, ignoreDiscriminator bool) map[string]any {
	if value == nil {
		return nil
	}
	out := map[string]any{}
	if value.Message != nil {
		out["message"] = *value.Message
	}
	return out
}
