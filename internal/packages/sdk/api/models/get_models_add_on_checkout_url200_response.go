// 文件说明：OpenAPI 生成模型 GetModelsAddOnCheckoutUrl200Response 及 JSON 互转函数。
// 来源：packages/sdk/typescript/api/src/models/GetModelsAddOnCheckoutUrl200Response.ts
package models

// GetModelsAddOnCheckoutUrl200Response 对应 TS 接口 GetModelsAddOnCheckoutUrl200Response。
type GetModelsAddOnCheckoutUrl200Response struct {
	// URL 是 Stripe checkout session URL。
	URL string `json:"url"`
}

// InstanceOfGetModelsAddOnCheckoutUrl200Response 检查必填字段 url 是否存在。
func InstanceOfGetModelsAddOnCheckoutUrl200Response(value any) bool {
	switch v := value.(type) {
	case *GetModelsAddOnCheckoutUrl200Response:
		return v != nil
	case map[string]any:
		return hasKey(v, "url")
	default:
		return false
	}
}

func GetModelsAddOnCheckoutUrl200ResponseFromJSON(data any) GetModelsAddOnCheckoutUrl200Response {
	return GetModelsAddOnCheckoutUrl200ResponseFromJSONTyped(data, false)
}

func GetModelsAddOnCheckoutUrl200ResponseFromJSONTyped(data any, ignoreDiscriminator bool) GetModelsAddOnCheckoutUrl200Response {
	m := asMap(data)
	if m == nil {
		return GetModelsAddOnCheckoutUrl200Response{}
	}
	return GetModelsAddOnCheckoutUrl200Response{
		URL: getString(m, "url"),
	}
}

func GetModelsAddOnCheckoutUrl200ResponseToJSON(value *GetModelsAddOnCheckoutUrl200Response) map[string]any {
	return GetModelsAddOnCheckoutUrl200ResponseToJSONTyped(value, false)
}

func GetModelsAddOnCheckoutUrl200ResponseToJSONTyped(value *GetModelsAddOnCheckoutUrl200Response, ignoreDiscriminator bool) map[string]any {
	if value == nil {
		return nil
	}
	return map[string]any{
		"url": value.URL,
	}
}
