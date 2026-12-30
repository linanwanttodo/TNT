// FIM 设置解析的单元测试（对应 TS 的 fimSettings.vitest.ts）。
//
// 来源：core/autocomplete/fimSettings.vitest.ts
package autocomplete

import (
	"math"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func fptr(v float64) *float64 { return &v }
func sptr(v string) *string   { return &v }

func intPtrIs(v *int, want int) bool { return v != nil && *v == want }

func TestClampFimHostSettings(t *testing.T) {
	t.Run("clamps out-of-range values and rounds integer fields", func(t *testing.T) {
		got := ClampFimHostSettings(&FimHostSettings{
			DebounceDelayMs:  fptr(99999.6),
			MaxPromptTokens:  fptr(10),
			PrefixPercentage: fptr(1.5),
		})
		if !intPtrIs(got.DebounceDelayMs, 2000) || !intPtrIs(got.MaxPromptTokens, 128) ||
			got.PrefixPercentage == nil || *got.PrefixPercentage != 0.95 {
			t.Fatalf("unexpected clamp result: %+v", got)
		}

		got = ClampFimHostSettings(&FimHostSettings{
			DebounceDelayMs:  fptr(-50),
			MaxPromptTokens:  fptr(999999),
			PrefixPercentage: fptr(0),
		})
		if !intPtrIs(got.DebounceDelayMs, 0) || !intPtrIs(got.MaxPromptTokens, 32768) ||
			got.PrefixPercentage == nil || *got.PrefixPercentage != 0.05 {
			t.Fatalf("unexpected clamp result: %+v", got)
		}
	})

	t.Run("drops unset and non-finite values instead of overriding lower layers", func(t *testing.T) {
		got := ClampFimHostSettings(&FimHostSettings{
			DebounceDelayMs:  nil,
			MaxPromptTokens:  fptr(math.NaN()),
			PrefixPercentage: fptr(math.Inf(1)),
			ModelTitle:       sptr("  "),
		})
		if got.DebounceDelayMs != nil || got.MaxPromptTokens != nil || got.PrefixPercentage != nil || got.ModelTitle != nil {
			t.Fatalf("expected empty result, got %+v", got)
		}
		if got := ClampFimHostSettings(nil); got.DebounceDelayMs != nil || got.MaxPromptTokens != nil || got.PrefixPercentage != nil || got.ModelTitle != nil {
			t.Fatalf("expected empty result for nil, got %+v", got)
		}
		got = ClampFimHostSettings(&FimHostSettings{ModelTitle: sptr(" fim-a ")})
		if got.ModelTitle == nil || *got.ModelTitle != "fim-a" || got.DebounceDelayMs != nil || got.MaxPromptTokens != nil || got.PrefixPercentage != nil {
			t.Fatalf("expected trimmed title only, got %+v", got)
		}
	})
}

func TestResolveFimOptionsPriority(t *testing.T) {
	defaults := FimResolvedOptions{DebounceDelay: 350, MaxPromptTokens: 1024, PrefixPercentage: 0.3}

	t.Run("defaults < config < host < model options", func(t *testing.T) {
		resolved := ResolveFimOptions(ResolveFimOptionsInput{
			Defaults: defaults,
			ConfigOptions: &FimNumericOptions{
				DebounceDelay:    fptr(500),
				MaxPromptTokens:  fptr(2048),
				PrefixPercentage: fptr(0.4),
			},
			HostSettings: &FimHostSettings{
				DebounceDelayMs: fptr(120),
				MaxPromptTokens: fptr(4096),
				// prefixPercentage 未设置，应保留 config 层的值
			},
			ModelOptions: &FimNumericOptions{DebounceDelay: fptr(80)},
		})
		want := FimResolvedOptions{DebounceDelay: 80, MaxPromptTokens: 4096, PrefixPercentage: 0.4}
		if resolved != want {
			t.Fatalf("got %+v, want %+v", resolved, want)
		}
	})

	t.Run("falls back layer by layer and clamps every layer", func(t *testing.T) {
		if got := ResolveFimOptions(ResolveFimOptionsInput{Defaults: defaults}); got != defaults {
			t.Fatalf("got %+v, want %+v", got, defaults)
		}
		got := ResolveFimOptions(ResolveFimOptionsInput{
			Defaults:      defaults,
			ConfigOptions: &FimNumericOptions{DebounceDelay: fptr(100000)},
			ModelOptions:  &FimNumericOptions{MaxPromptTokens: fptr(1), PrefixPercentage: fptr(2)},
		})
		want := FimResolvedOptions{DebounceDelay: 2000, MaxPromptTokens: 128, PrefixPercentage: 0.95}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})
}

func TestPickFimModel(t *testing.T) {
	roleModel := core.ModelDescription{Title: "role-model"}
	otherModel := core.ModelDescription{Title: "other-model"}
	selected := core.ModelDescription{Title: "selected-model"}

	t.Run("prefers the autocomplete role candidates over all models", func(t *testing.T) {
		roleCopy := core.ModelDescription{Title: "dup", Provider: "role"}
		allCopy := core.ModelDescription{Title: "dup", Provider: "all"}
		result := PickFimModel(PickFimModelInput{
			ModelTitle:                sptr("dup"),
			AutocompleteModels:        []core.ModelDescription{roleCopy},
			AllModels:                 []core.ModelDescription{allCopy},
			SelectedAutocompleteModel: &selected,
		})
		if result.Source != FimModelSourceFimSetting || result.Model == nil || result.Model.Provider != "role" {
			t.Fatalf("unexpected result: %+v", result)
		}
	})

	t.Run("matches in all models when the role candidates miss", func(t *testing.T) {
		result := PickFimModel(PickFimModelInput{
			ModelTitle:                sptr("other-model"),
			AutocompleteModels:        []core.ModelDescription{roleModel},
			AllModels:                 []core.ModelDescription{roleModel, otherModel},
			SelectedAutocompleteModel: &selected,
		})
		if result.Source != FimModelSourceFimSetting || result.Model == nil || result.Model.Title != "other-model" {
			t.Fatalf("unexpected result: %+v", result)
		}
	})

	t.Run("errors explicitly without silent fallback when the title is unknown", func(t *testing.T) {
		result := PickFimModel(PickFimModelInput{
			ModelTitle:                sptr("missing-model"),
			AutocompleteModels:        []core.ModelDescription{roleModel},
			AllModels:                 []core.ModelDescription{otherModel},
			SelectedAutocompleteModel: &selected,
		})
		if result.Model != nil {
			t.Fatalf("expected no model, got %+v", result.Model)
		}
		if result.Source != FimModelSourceNone {
			t.Fatalf("expected source none, got %s", result.Source)
		}
		if !strings.Contains(result.Error, "missing-model") {
			t.Fatalf("expected error to mention missing-model, got %q", result.Error)
		}
	})

	t.Run("uses the selected autocomplete model when no title is set", func(t *testing.T) {
		got := PickFimModel(PickFimModelInput{
			ModelTitle:                sptr(""),
			AutocompleteModels:        []core.ModelDescription{roleModel},
			SelectedAutocompleteModel: &selected,
		})
		if got.Source != FimModelSourceAutocompleteRole || got.Model == nil || got.Model.Title != "selected-model" {
			t.Fatalf("unexpected result: %+v", got)
		}
		got = PickFimModel(PickFimModelInput{})
		if got.Source != FimModelSourceNone || got.Model != nil {
			t.Fatalf("unexpected result: %+v", got)
		}
	})
}
