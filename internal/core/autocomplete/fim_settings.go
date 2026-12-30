// 行内补全（FIM）设置的纯函数层：与宿主无关，可单测。
//
// 来源：core/autocomplete/fimSettings.ts
//
// 选项优先级（低 → 高，后者覆盖前者）：
//  1. 内置默认值（DEFAULT_AUTOCOMPLETE_OPTS）
//  2. 配置文件的 tabAutocompleteOptions
//  3. 宿主设置（如编辑器里的 fim.* 设置，经注入回调传入）
//  4. 模型自身的 autocompleteOptions
//
// 宿主设置未填（nil）时不覆盖下层；任一层出现越界值都会被 clamp 到
// FimLimits 范围内，非有限数值直接忽略（视为未设置）。
package autocomplete

import (
	"math"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// FimHostSettings 是宿主传入的补全设置；nil 字段表示未设置。
type FimHostSettings struct {
	// ModelTitle 指定补全模型 title；空字符串/未设置表示跟随 autocomplete 角色所选模型。
	ModelTitle       *string  `json:"modelTitle,omitempty"`
	DebounceDelayMs  *float64 `json:"debounceDelayMs,omitempty"`
	MaxPromptTokens  *float64 `json:"maxPromptTokens,omitempty"`
	PrefixPercentage *float64 `json:"prefixPercentage,omitempty"`
}

// FimIdeSettings 是宿主与界面之间传递的完整补全设置。
type FimIdeSettings struct {
	Enabled          bool     `json:"enabled"`
	ModelTitle       string   `json:"modelTitle"`
	DebounceDelayMs  *float64 `json:"debounceDelayMs"`
	MaxPromptTokens  *float64 `json:"maxPromptTokens"`
	PrefixPercentage *float64 `json:"prefixPercentage"`
}

// FimLimit 是一个数值选项的合法区间。
type FimLimit struct {
	Min float64
	Max float64
}

// FimLimits 是三档数值选项的合法区间（对应 TS 的 FIM_LIMITS）。
var FimLimits = struct {
	DebounceDelayMs  FimLimit
	MaxPromptTokens  FimLimit
	PrefixPercentage FimLimit
}{
	DebounceDelayMs:  FimLimit{Min: 0, Max: 2000},
	MaxPromptTokens:  FimLimit{Min: 128, Max: 32768},
	PrefixPercentage: FimLimit{Min: 0.05, Max: 0.95},
}

// FimNumericOptions 是一层可选的数值选项。
type FimNumericOptions struct {
	DebounceDelay    *float64 `json:"debounceDelay,omitempty"`
	MaxPromptTokens  *float64 `json:"maxPromptTokens,omitempty"`
	PrefixPercentage *float64 `json:"prefixPercentage,omitempty"`
}

// FimResolvedOptions 是按优先级解析后的三个数值选项。
type FimResolvedOptions struct {
	DebounceDelay    int     `json:"debounceDelay"`
	MaxPromptTokens  int     `json:"maxPromptTokens"`
	PrefixPercentage float64 `json:"prefixPercentage"`
}

// FimClampedHostSettings 是只保留合法且已 clamp 的宿主数值设置；未设置项为 nil。
type FimClampedHostSettings struct {
	DebounceDelayMs  *int
	MaxPromptTokens  *int
	PrefixPercentage *float64
	ModelTitle       *string
}

// clampValue 把一层数值 clamp 到 limits 内；非数字/非有限值返回 nil（视为未设置）。
func clampValue(value *float64, limits FimLimit, round bool) *float64 {
	if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) {
		return nil
	}
	clamped := math.Min(limits.Max, math.Max(limits.Min, *value))
	if round {
		clamped = math.Round(clamped)
	}
	return &clamped
}

// ClampFimHostSettings 只保留合法且已 clamp 的宿主数值设置；未设置项不出现在结果里。
func ClampFimHostSettings(raw *FimHostSettings) FimClampedHostSettings {
	var result FimClampedHostSettings
	if raw == nil {
		return result
	}
	if v := clampValue(raw.DebounceDelayMs, FimLimits.DebounceDelayMs, true); v != nil {
		n := int(*v)
		result.DebounceDelayMs = &n
	}
	if v := clampValue(raw.MaxPromptTokens, FimLimits.MaxPromptTokens, true); v != nil {
		n := int(*v)
		result.MaxPromptTokens = &n
	}
	if v := clampValue(raw.PrefixPercentage, FimLimits.PrefixPercentage, false); v != nil {
		result.PrefixPercentage = v
	}
	if raw.ModelTitle != nil {
		if trimmed := strings.TrimSpace(*raw.ModelTitle); trimmed != "" {
			result.ModelTitle = &trimmed
		}
	}
	return result
}

// mergeFimLayer 把一层数值选项 clamp 后并入累积结果（后层覆盖前层）。
func mergeFimLayer(acc *FimResolvedOptions, layer *FimNumericOptions) {
	if layer == nil {
		return
	}
	if v := clampValue(layer.DebounceDelay, FimLimits.DebounceDelayMs, true); v != nil {
		acc.DebounceDelay = int(*v)
	}
	if v := clampValue(layer.MaxPromptTokens, FimLimits.MaxPromptTokens, true); v != nil {
		acc.MaxPromptTokens = int(*v)
	}
	if v := clampValue(layer.PrefixPercentage, FimLimits.PrefixPercentage, false); v != nil {
		acc.PrefixPercentage = *v
	}
}

// ResolveFimOptionsInput 是 ResolveFimOptions 的输入。
type ResolveFimOptionsInput struct {
	Defaults      FimResolvedOptions
	ConfigOptions *FimNumericOptions
	HostSettings  *FimHostSettings
	ModelOptions  *FimNumericOptions
}

// ResolveFimOptions 按文件头注明的优先级解析三个数值选项，结果必定在合法范围内。
// Defaults 本身也过一遍 clamp，避免内置值改坏时越界传播。
func ResolveFimOptions(input ResolveFimOptionsInput) FimResolvedOptions {
	acc := FimResolvedOptions{
		DebounceDelay:    0,
		MaxPromptTokens:  int(FimLimits.MaxPromptTokens.Min),
		PrefixPercentage: FimLimits.PrefixPercentage.Min,
	}
	mergeFimLayer(&acc, &FimNumericOptions{
		DebounceDelay:    floatPtr(float64(input.Defaults.DebounceDelay)),
		MaxPromptTokens:  floatPtr(float64(input.Defaults.MaxPromptTokens)),
		PrefixPercentage: floatPtr(input.Defaults.PrefixPercentage),
	})
	mergeFimLayer(&acc, input.ConfigOptions)
	host := ClampFimHostSettings(input.HostSettings)
	hostLayer := &FimNumericOptions{PrefixPercentage: host.PrefixPercentage}
	if host.DebounceDelayMs != nil {
		v := float64(*host.DebounceDelayMs)
		hostLayer.DebounceDelay = &v
	}
	if host.MaxPromptTokens != nil {
		v := float64(*host.MaxPromptTokens)
		hostLayer.MaxPromptTokens = &v
	}
	mergeFimLayer(&acc, hostLayer)
	mergeFimLayer(&acc, input.ModelOptions)
	return acc
}

// FimModelSource 说明补全模型来自哪一层。
type FimModelSource string

const (
	FimModelSourceFimSetting       FimModelSource = "fim-setting"
	FimModelSourceAutocompleteRole FimModelSource = "autocomplete-role"
	FimModelSourceNone             FimModelSource = "none"
)

// PickFimModelInput 是 PickFimModel 的输入。
type PickFimModelInput struct {
	ModelTitle *string
	// AutocompleteModels 是 autocomplete 角色下的候选模型，优先在此匹配。
	AutocompleteModels []core.ModelDescription
	// AllModels 是全部已配置模型，角色候选里找不到时再在此匹配。
	AllModels []core.ModelDescription
	// SelectedAutocompleteModel 是 autocomplete 角色当前所选模型，title 为空时使用。
	SelectedAutocompleteModel *core.ModelDescription
}

// PickFimModelResult 是选中的补全模型与来源。
type PickFimModelResult struct {
	Model  *core.ModelDescription
	Source FimModelSource
	// Error 是「指定了 title 却找不到模型」时的明确错误；此时不静默回退到角色模型。
	Error string
}

// PickFimModel 选择补全模型：
//   - 设置了 title：先在 autocomplete 角色候选中按 title 匹配，
//     再在全部模型中匹配；都找不到则返回 error 且不回退。
//   - 未设置 title：使用 autocomplete 角色所选模型；没有则 source 为 none。
func PickFimModel(input PickFimModelInput) PickFimModelResult {
	title := ""
	if input.ModelTitle != nil {
		title = strings.TrimSpace(*input.ModelTitle)
	}
	if title != "" {
		for i := range input.AutocompleteModels {
			if input.AutocompleteModels[i].Title == title {
				model := input.AutocompleteModels[i]
				return PickFimModelResult{Model: &model, Source: FimModelSourceFimSetting}
			}
		}
		for i := range input.AllModels {
			if input.AllModels[i].Title == title {
				model := input.AllModels[i]
				return PickFimModelResult{Model: &model, Source: FimModelSourceFimSetting}
			}
		}
		return PickFimModelResult{
			Source: FimModelSourceNone,
			// 待补 i18n key：autocomplete.fim.modelNotFound（zh-CN/en）。
			Error: "补全模型「" + title + "」未找到：请检查 models.fim 设置，或到模型配置页重新选择。",
		}
	}
	if input.SelectedAutocompleteModel != nil {
		model := *input.SelectedAutocompleteModel
		return PickFimModelResult{Model: &model, Source: FimModelSourceAutocompleteRole}
	}
	return PickFimModelResult{Source: FimModelSourceNone}
}

func floatPtr(v float64) *float64 { return &v }
