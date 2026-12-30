// 文件说明：OpenAPI 生成模型 GetAssistant404Response 及 JSON 互转函数。
// 来源：packages/sdk/typescript/api/src/models/GetAssistant404Response.ts
package models

// GetAssistant404Response 对应 TS 接口 GetAssistant404Response。
type GetAssistant404Response struct {
	Message *string `json:"message,omitempty"`
}

// InstanceOfGetAssistant404Response 判断值是否满足该模型（TS 侧恒为 true）。
func InstanceOfGetAssistant404Response(value any) bool {
	return true
}

func GetAssistant404ResponseFromJSON(data any) GetAssistant404Response {
	return GetAssistant404ResponseFromJSONTyped(data, false)
}

func GetAssistant404ResponseFromJSONTyped(data any, ignoreDiscriminator bool) GetAssistant404Response {
	m := asMap(data)
	if m == nil {
		return GetAssistant404Response{}
	}
	return GetAssistant404Response{
		Message: getStringPtr(m, "message"),
	}
}

func GetAssistant404ResponseToJSON(value *GetAssistant404Response) map[string]any {
	return GetAssistant404ResponseToJSONTyped(value, false)
}

func GetAssistant404ResponseToJSONTyped(value *GetAssistant404Response, ignoreDiscriminator bool) map[string]any {
	if value == nil {
		return nil
	}
	out := map[string]any{}
	if value.Message != nil {
		out["message"] = *value.Message
	}
	return out
}
