// 文件说明：OpenAPI 生成模型 GetModelsAddOnCheckoutUrl500Response 及 JSON 互转函数。
// 来源：packages/sdk/typescript/api/src/models/GetModelsAddOnCheckoutUrl500Response.ts
package models

// GetModelsAddOnCheckoutUrl500Response 对应 TS 接口 GetModelsAddOnCheckoutUrl500Response。
type GetModelsAddOnCheckoutUrl500Response struct {
	Message *string `json:"message,omitempty"`
}

// InstanceOfGetModelsAddOnCheckoutUrl500Response 判断值是否满足该模型（TS 侧恒为 true）。
func InstanceOfGetModelsAddOnCheckoutUrl500Response(value any) bool {
	return true
}

func GetModelsAddOnCheckoutUrl500ResponseFromJSON(data any) GetModelsAddOnCheckoutUrl500Response {
	return GetModelsAddOnCheckoutUrl500ResponseFromJSONTyped(data, false)
}

func GetModelsAddOnCheckoutUrl500ResponseFromJSONTyped(data any, ignoreDiscriminator bool) GetModelsAddOnCheckoutUrl500Response {
	m := asMap(data)
	if m == nil {
		return GetModelsAddOnCheckoutUrl500Response{}
	}
	return GetModelsAddOnCheckoutUrl500Response{
		Message: getStringPtr(m, "message"),
	}
}

func GetModelsAddOnCheckoutUrl500ResponseToJSON(value *GetModelsAddOnCheckoutUrl500Response) map[string]any {
	return GetModelsAddOnCheckoutUrl500ResponseToJSONTyped(value, false)
}

func GetModelsAddOnCheckoutUrl500ResponseToJSONTyped(value *GetModelsAddOnCheckoutUrl500Response, ignoreDiscriminator bool) map[string]any {
	if value == nil {
		return nil
	}
	out := map[string]any{}
	if value.Message != nil {
		out["message"] = *value.Message
	}
	return out
}
