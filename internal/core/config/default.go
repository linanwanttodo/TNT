// 默认 config.yaml 配置。
// 来源：core/config/default.ts
package config

// DefaultConfig 是 config.yaml 的初始内容：名称为 Main Config，模型列表为空。
var DefaultConfig = ConfigYaml{
	Raw:    map[string]any{"name": "Main Config"},
	Models: []OnboardingModel{},
}
