// 本文件：把 OpenAI 的 tool_choice 转成 Vercel AI SDK 的 toolChoice 形状。
// 来源：packages/openai-adapters/src/convertToolChoiceToVercel.ts
package openai_adapters

import "encoding/json"

// VercelToolChoice 是 Vercel AI SDK 的对象形式 toolChoice（{type:"tool", toolName}）。
type VercelToolChoice struct {
	Type     string `json:"type"`
	ToolName string `json:"toolName"`
}

// ConvertToolChoiceToVercel 把 OpenAI tool_choice 转成 Vercel AI SDK 的 toolChoice：
// 字符串 auto/none/required 原样透传；{type:"function", function:{name}} 转成
// {type:"tool", toolName}；未知形状返回 nil 由 Vercel 自行处理。
func ConvertToolChoiceToVercel(toolChoice any) any {
	if toolChoice == nil {
		return nil
	}
	if value, ok := toolChoice.(string); ok {
		return value
	}
	if m, ok := toolChoice.(map[string]any); ok {
		if m["type"] == "function" {
			if function, ok := m["function"].(map[string]any); ok {
				if name, ok := function["name"].(string); ok {
					return VercelToolChoice{Type: "tool", ToolName: name}
				}
			}
		}
		return nil
	}
	raw, err := json.Marshal(toolChoice)
	if err != nil {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	if m["type"] == "function" {
		if function, ok := m["function"].(map[string]any); ok {
			if name, ok := function["name"].(string); ok {
				return VercelToolChoice{Type: "tool", ToolName: name}
			}
		}
	}
	return nil
}
