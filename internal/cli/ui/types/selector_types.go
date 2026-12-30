// 选择器的选项类型定义（与现有 hook 接口兼容）。
//
// Type definitions for selectors - compatible with existing hook interfaces.
//
// 来源：extensions/cli/src/ui/types/selectorTypes.ts
package types

// SelectorOption 是列表项；与 internal/cli/ui 的 SelectorOption 字段一致，
// 这里独立声明以免子包反向依赖 ui 包。
type SelectorOption struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	DisplaySuffix string `json:"displaySuffix,omitempty"`
}

// ConfigOption 是配置选择器的条目。
type ConfigOption struct {
	SelectorOption
	Type string `json:"type"` // "local" | "assistant" | "create"
	Slug string `json:"slug,omitempty"`
}

// ModelOption 是模型选择器的条目。
type ModelOption struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Index    int    `json:"index"`
	Provider string `json:"provider"`
}
