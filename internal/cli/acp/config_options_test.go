// 来源：extensions/cli/src/acp/configOptions.test.ts
package acp

import (
	"os"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

func modelConfig(effort string, reasoningOff bool) *schemas.ModelConfig {
	options := &schemas.CompletionOptions{}
	if effort != "" {
		options.ReasoningEffort = &effort
	}
	if reasoningOff {
		reasoning := false
		options.Reasoning = &reasoning
	}
	return &schemas.ModelConfig{DefaultCompletionOptions: options}
}

func TestACPConfigOptions(t *testing.T) {
	models := []ConfigOptionModel{
		{Index: 0, Name: "alpha", Provider: "openai"},
		{Index: 1, Name: "beta", Provider: "anthropic"},
	}
	workDir := t.TempDir()
	previousDir, _ := os.Getwd()
	_ = os.Chdir(workDir)
	t.Cleanup(func() { _ = os.Chdir(previousDir) })
	t.Setenv("TNT_GLOBAL_DIR", workDir)

	t.Run("returns model, mode and thought_level with their current values", func(t *testing.T) {
		options := BuildConfigOptions(BuildConfigOptionsInput{
			Models:            models,
			CurrentModelIndex: 1,
			Mode:              permissions.PermissionModePlan,
			ThoughtLevel:      session.ReasoningHigh,
		})
		ids := []string{}
		for _, option := range options {
			ids = append(ids, option.ID)
		}
		if len(ids) != 3 || ids[0] != "model" || ids[1] != "mode" || ids[2] != "thought_level" {
			t.Errorf("ids = %v", ids)
		}
		categories := []string{}
		for _, option := range options {
			categories = append(categories, option.Category)
		}
		if len(categories) != 3 || categories[0] != "model" || categories[1] != "mode" || categories[2] != "thought_level" {
			t.Errorf("categories = %v", categories)
		}
		modelOption := options[0]
		if modelOption.Type != "select" || modelOption.CurrentValue != "1" {
			t.Errorf("model option = %+v", modelOption)
		}
		if len(modelOption.Options) != 2 || modelOption.Options[0].Value != "0" || modelOption.Options[0].Name != "alpha (openai)" ||
			modelOption.Options[1].Value != "1" || modelOption.Options[1].Name != "beta (anthropic)" {
			t.Errorf("model options = %+v", modelOption.Options)
		}
		if options[1].Type != "select" || options[1].CurrentValue != "plan" {
			t.Errorf("mode option = %+v", options[1])
		}
		modeValues := []string{}
		for _, option := range options[1].Options {
			modeValues = append(modeValues, option.Value)
		}
		if len(modeValues) != 4 || modeValues[0] != "default" || modeValues[1] != "plan" || modeValues[2] != "auto" || modeValues[3] != "bypassPermissions" {
			t.Errorf("mode values = %v", modeValues)
		}
		if options[2].Type != "select" || options[2].CurrentValue != "high" {
			t.Errorf("thought option = %+v", options[2])
		}
		thoughtValues := []string{}
		for _, option := range options[2].Options {
			thoughtValues = append(thoughtValues, option.Value)
		}
		want := []string{"default", "off", "low", "medium", "high", "xhigh", "max"}
		if len(thoughtValues) != len(want) {
			t.Errorf("thought values = %v", thoughtValues)
		} else {
			for index := range want {
				if thoughtValues[index] != want[index] {
					t.Errorf("thought values = %v, want %v", thoughtValues, want)
					break
				}
			}
		}
	})

	t.Run("keeps mode and thought_level when no chat model is configured", func(t *testing.T) {
		options := BuildConfigOptions(BuildConfigOptionsInput{
			Models:            []ConfigOptionModel{},
			CurrentModelIndex: -1,
			Mode:              permissions.PermissionModeAuto,
			ThoughtLevel:      session.ReasoningDefault,
		})
		if len(options) != 2 || options[0].ID != "mode" || options[1].ID != "thought_level" {
			t.Fatalf("ids = %+v", options)
		}
		if options[0].CurrentValue != "auto" || options[1].CurrentValue != "default" {
			t.Errorf("current values = %s/%s", options[0].CurrentValue, options[1].CurrentValue)
		}
	})

	t.Run("falls back to the default mode for an unknown current mode", func(t *testing.T) {
		options := BuildConfigOptions(BuildConfigOptionsInput{
			Models:            models,
			CurrentModelIndex: -1,
			Mode:              permissions.PermissionMode("bogus"),
			ThoughtLevel:      session.ReasoningLow,
		})
		if options[0].CurrentValue != "0" {
			t.Errorf("model currentValue = %s, want 0", options[0].CurrentValue)
		}
		if options[1].CurrentValue != "default" {
			t.Errorf("mode currentValue = %s, want default", options[1].CurrentValue)
		}
		if state := ModeState(permissions.PermissionMode("bogus")); state.CurrentModeID != "default" {
			t.Errorf("currentModeId = %s", state.CurrentModeID)
		}
	})

	t.Run("reports the thought level in effect, like /think does", func(t *testing.T) {
		session.SetReasoningOverride(nil)
		t.Cleanup(func() { session.SetReasoningOverride(nil) })
		if got := EffectiveThoughtLevel(modelConfig("medium", false)); got != session.ReasoningMedium {
			t.Errorf("effort medium = %s", got)
		}
		if got := EffectiveThoughtLevel(modelConfig("", true)); got != session.ReasoningOff {
			t.Errorf("reasoning false = %s", got)
		}
		if got := EffectiveThoughtLevel(modelConfig("", false)); got != session.ReasoningDefault {
			t.Errorf("empty = %s", got)
		}
		if got := EffectiveThoughtLevel(nil); got != session.ReasoningDefault {
			t.Errorf("nil = %s", got)
		}
		xhigh := session.ReasoningXHigh
		session.SetReasoningOverride(&xhigh)
		if got := EffectiveThoughtLevel(modelConfig("medium", false)); got != session.ReasoningXHigh {
			t.Errorf("override xhigh = %s", got)
		}
		off := session.ReasoningOff
		session.SetReasoningOverride(&off)
		if got := EffectiveThoughtLevel(modelConfig("medium", false)); got != session.ReasoningOff {
			t.Errorf("override off = %s", got)
		}
		def := session.ReasoningDefault
		session.SetReasoningOverride(&def)
		if got := EffectiveThoughtLevel(modelConfig("medium", false)); got != session.ReasoningMedium {
			t.Errorf("override default = %s", got)
		}
		if got := EffectiveThoughtLevel(modelConfig("", false)); got != session.ReasoningDefault {
			t.Errorf("override default empty = %s", got)
		}
	})

	t.Run("pins a thought level live and in project settings, like /think", func(t *testing.T) {
		session.SetReasoningOverride(nil)
		t.Cleanup(func() { session.SetReasoningOverride(nil) })
		type writeCall struct {
			path  string
			key   string
			value any
		}
		calls := []writeCall{}
		originalPathHook := GetProjectSettingsPathHook
		originalWriteHook := WriteSettingsValueHook
		GetProjectSettingsPathHook = func() string { return "/tmp/project/.tnt/settings.json" }
		WriteSettingsValueHook = func(filePath, key string, value any) error {
			calls = append(calls, writeCall{path: filePath, key: key, value: value})
			return nil
		}
		t.Cleanup(func() {
			GetProjectSettingsPathHook = originalPathHook
			WriteSettingsValueHook = originalWriteHook
		})
		if err := ApplyThoughtLevel(session.ReasoningLow); err != nil {
			t.Fatal(err)
		}
		if override := session.GetReasoningOverride(); override == nil || *override != session.ReasoningLow {
			t.Errorf("override = %v", override)
		}
		if len(calls) != 1 || calls[0].path != "/tmp/project/.tnt/settings.json" || calls[0].key != "reasoningEffort" || calls[0].value != "low" {
			t.Errorf("calls = %+v", calls)
		}
	})

	t.Run("applies a model, mode and thought_level change", func(t *testing.T) {
		switchedModel := -1
		switchedMode := permissions.PermissionMode("")
		switchedThought := session.ReasoningDepth("")
		applied := ApplyConfigOptionDeps{
			AvailableModelCount: len(models),
			SwitchModel: func(index int) error {
				switchedModel = index
				return nil
			},
			SwitchMode:      func(mode permissions.PermissionMode) { switchedMode = mode },
			SetThoughtLevel: func(depth session.ReasoningDepth) { switchedThought = depth },
		}
		result, err := ApplyConfigOption("model", "1", applied)
		if err != nil || result.ConfigID != "model" || result.ModelIndex != 1 {
			t.Errorf("model result = %+v err=%v", result, err)
		}
		if switchedModel != 1 {
			t.Errorf("switchedModel = %d", switchedModel)
		}
		result, err = ApplyConfigOption("mode", "plan", applied)
		if err != nil || result.ConfigID != "mode" || result.Mode != permissions.PermissionModePlan {
			t.Errorf("mode result = %+v err=%v", result, err)
		}
		if switchedMode != permissions.PermissionModePlan {
			t.Errorf("switchedMode = %s", switchedMode)
		}
		result, err = ApplyConfigOption("thought_level", "max", applied)
		if err != nil || result.ConfigID != "thought_level" || result.ThoughtLevel != session.ReasoningMax {
			t.Errorf("thought result = %+v err=%v", result, err)
		}
		if switchedThought != session.ReasoningMax {
			t.Errorf("switchedThought = %s", switchedThought)
		}
	})

	t.Run("applies thought_level through the real /think persistence path", func(t *testing.T) {
		session.SetReasoningOverride(nil)
		t.Cleanup(func() { session.SetReasoningOverride(nil) })
		written := []any{}
		originalPathHook := GetProjectSettingsPathHook
		originalWriteHook := WriteSettingsValueHook
		GetProjectSettingsPathHook = func() string { return "/tmp/project/.tnt/settings.json" }
		WriteSettingsValueHook = func(filePath, key string, value any) error {
			written = append(written, value)
			return nil
		}
		t.Cleanup(func() {
			GetProjectSettingsPathHook = originalPathHook
			WriteSettingsValueHook = originalWriteHook
		})
		_, err := ApplyConfigOption("thought_level", "high", ApplyConfigOptionDeps{
			AvailableModelCount: len(models),
			SetThoughtLevel:     func(depth session.ReasoningDepth) { _ = ApplyThoughtLevel(depth) },
		})
		if err != nil {
			t.Fatal(err)
		}
		if override := session.GetReasoningOverride(); override == nil || *override != session.ReasoningHigh {
			t.Errorf("override = %v", override)
		}
		if len(written) != 1 || written[0] != "high" {
			t.Errorf("written = %v", written)
		}
		if got := EffectiveThoughtLevel(modelConfig("medium", false)); got != session.ReasoningHigh {
			t.Errorf("effective = %s, want high", got)
		}
	})

	t.Run("rejects unknown ids and values as invalidParams", func(t *testing.T) {
		modelCalls, modeCalls, thoughtCalls := 0, 0, 0
		applied := ApplyConfigOptionDeps{
			AvailableModelCount: len(models),
			SwitchModel:         func(int) error { modelCalls++; return nil },
			SwitchMode:          func(permissions.PermissionMode) { modeCalls++ },
			SetThoughtLevel:     func(session.ReasoningDepth) { thoughtCalls++ },
		}
		invalid := []struct {
			configID string
			value    any
		}{
			{"temperature", "1"},
			{"model", "2"},
			{"model", "-1"},
			{"model", "1abc"},
			{"model", ""},
			{"model", true},
			{"mode", "bogus"},
			{"mode", true},
			{"thought_level", "super"},
			{"thought_level", "HIGH"},
			{"thought_level", true},
		}
		for _, item := range invalid {
			_, err := ApplyConfigOption(item.configID, item.value, applied)
			requestErr, ok := err.(*RequestError)
			if !ok || requestErr.Code != -32602 {
				t.Errorf("ApplyConfigOption(%s, %v) err = %v, want -32602", item.configID, item.value, err)
			}
		}
		if modelCalls != 0 || modeCalls != 0 || thoughtCalls != 0 {
			t.Errorf("deps called: model=%d mode=%d thought=%d", modelCalls, modeCalls, thoughtCalls)
		}
	})
}
