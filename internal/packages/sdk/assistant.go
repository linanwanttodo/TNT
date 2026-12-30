// 文件说明：包装 Assistant 配置并提供按名字查模型、拼接 system message 的工具方法。
// 来源：packages/sdk/typescript/src/Assistant.ts
package sdk

import (
	"errors"
	"fmt"
	"strings"
)

// AssistantConfig 对应 TS 的 AssistantUnrolled（@tnt/config-yaml 的 zod 推断类型）。
// Go 侧以解码后的 map 表示（yaml.v3/json 解码的 map[string]any），只强依赖
// Assistant 实际读取的 models 与 rules 字段。
type AssistantConfig = map[string]any

// Assistant 包装 assistant 配置并附带查询方法。
type Assistant struct {
	Config AssistantConfig
}

// NewAssistant 创建 Assistant；配置为 nil 时使用空配置（对应 TS 的 config ?? {}）。
func NewAssistant(config AssistantConfig) *Assistant {
	if config == nil {
		config = AssistantConfig{}
	}
	return &Assistant{Config: config}
}

// GetModel 按名字查找模型配置并返回完整模型名；未传名字返回第一个模型。
func (a *Assistant) GetModel(modelName string) (string, error) {
	models := assistantModels(a.Config)
	if len(models) == 0 || models[0] == "" {
		return "", errors.New("No models available in assistant configuration")
	}
	if modelName == "" {
		return models[0], nil
	}
	for _, model := range models {
		if model == modelName || strings.Contains(model, modelName) || strings.HasSuffix(model, "/"+modelName) {
			return model, nil
		}
	}
	return "", fmt.Errorf("Model %s not found in assistant configuration", modelName)
}

// SystemMessage 拼接配置里的 rules（字符串或 {rule} 对象），以换行连接。
func (a *Assistant) SystemMessage() string {
	rules := assistantRules(a.Config)
	if len(rules) == 0 {
		return ""
	}
	parts := make([]string, 0, len(rules))
	for _, rule := range rules {
		if rule == nil {
			continue
		}
		switch r := rule.(type) {
		case string:
			if r == "" {
				continue
			}
			parts = append(parts, r)
		case map[string]any:
			text, _ := r["rule"].(string)
			parts = append(parts, text)
		default:
			parts = append(parts, "")
		}
	}
	return strings.Join(parts, "\n")
}

// assistantModels 抽取配置里的模型名字列表，兼容 map 条目与纯字符串条目。
func assistantModels(config AssistantConfig) []string {
	if config == nil {
		return nil
	}
	raw, ok := config["models"]
	if !ok || raw == nil {
		return nil
	}
	switch list := raw.(type) {
	case []any:
		out := make([]string, 0, len(list))
		for _, item := range list {
			out = append(out, assistantModelName(item))
		}
		return out
	case []map[string]any:
		out := make([]string, 0, len(list))
		for _, item := range list {
			name, _ := item["model"].(string)
			out = append(out, name)
		}
		return out
	case []string:
		return append([]string(nil), list...)
	}
	return nil
}

func assistantModelName(item any) string {
	switch v := item.(type) {
	case nil:
		return ""
	case string:
		return v
	case map[string]any:
		name, _ := v["model"].(string)
		return name
	}
	return ""
}

// assistantRules 抽取配置里的 rules 原始条目。
func assistantRules(config AssistantConfig) []any {
	if config == nil {
		return nil
	}
	raw, ok := config["rules"]
	if !ok || raw == nil {
		return nil
	}
	switch list := raw.(type) {
	case []any:
		return list
	case []string:
		out := make([]any, 0, len(list))
		for _, item := range list {
			out = append(out, item)
		}
		return out
	}
	return nil
}
