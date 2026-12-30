// /think 处理器测试（翻译自 think.test.ts）。
package handlers

import (
	"strings"
	"testing"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

type thinkWriteCall struct {
	path  string
	key   string
	value string
}

func setupThinkTest(t *testing.T, effort string) *[]thinkWriteCall {
	t.Helper()
	session.SetReasoningOverride(nil)
	calls := &[]thinkWriteCall{}
	originalPath := thinkUserSettingsPath
	originalWrite := thinkWriteSettingsValue
	originalOptions := modelReasoningOptionsOf
	thinkUserSettingsPath = func() string { return "/tmp/settings.json" }
	thinkWriteSettingsValue = func(filePath, key string, value any) error {
		text, _ := value.(string)
		*calls = append(*calls, thinkWriteCall{path: filePath, key: key, value: text})
		return nil
	}
	modelReasoningOptionsOf = func(model *coreconfig.ModelConfig) *modelReasoningOptions {
		if effort == "" {
			return &modelReasoningOptions{}
		}
		return &modelReasoningOptions{ReasoningEffort: effort}
	}
	t.Cleanup(func() {
		thinkUserSettingsPath = originalPath
		thinkWriteSettingsValue = originalWrite
		modelReasoningOptionsOf = originalOptions
		session.SetReasoningOverride(nil)
	})
	return calls
}

func TestThinkHandler(t *testing.T) {
	t.Run("reports the model default when no override is set", func(t *testing.T) {
		setupThinkTest(t, "medium")
		if out := HandleThink(nil).Output; !strings.Contains(out, "medium") {
			t.Fatalf("output = %q", out)
		}
	})

	t.Run("reports the session override once set", func(t *testing.T) {
		setupThinkTest(t, "medium")
		high := session.ReasoningHigh
		session.SetReasoningOverride(&high)
		if out := HandleThink(nil).Output; !strings.Contains(out, "high") {
			t.Fatalf("output = %q", out)
		}
	})

	t.Run("sets the override and persists it", func(t *testing.T) {
		calls := setupThinkTest(t, "")
		result := HandleThink([]string{"low"})
		if !strings.Contains(result.Output, "low") {
			t.Fatalf("output = %q", result.Output)
		}
		if len(*calls) != 1 || (*calls)[0].path != "/tmp/settings.json" || (*calls)[0].key != "reasoningEffort" || (*calls)[0].value != "low" {
			t.Fatalf("write calls = %+v", *calls)
		}
	})

	t.Run("rejects an unknown depth", func(t *testing.T) {
		calls := setupThinkTest(t, "")
		result := HandleThink([]string{"super"})
		if !strings.Contains(result.Output, "super") {
			t.Fatalf("output = %q", result.Output)
		}
		if len(*calls) != 0 {
			t.Fatalf("write calls = %+v, want none", *calls)
		}
	})

	t.Run("accepts the zh label it printed as the depth", func(t *testing.T) {
		calls := setupThinkTest(t, "")
		result := HandleThink([]string{"高"})
		if !strings.Contains(result.Output, "high") {
			t.Fatalf("output = %q", result.Output)
		}
		if len(*calls) != 1 || (*calls)[0].path != "/tmp/settings.json" || (*calls)[0].key != "reasoningEffort" || (*calls)[0].value != "high" {
			t.Fatalf("write calls = %+v", *calls)
		}
	})

	t.Run("lists every depth in the rejection message", func(t *testing.T) {
		setupThinkTest(t, "")
		result := HandleThink([]string{"super"})
		for _, value := range []string{"off", "low", "medium", "high", "xhigh", "max", "default"} {
			if !strings.Contains(result.Output, value) {
				t.Fatalf("output = %q, want %q", result.Output, value)
			}
		}
	})

	t.Run("effectiveReasoningDepth prefers the override", func(t *testing.T) {
		setupThinkTest(t, "")
		model := &coreconfig.ModelConfig{}
		if got := EffectiveReasoningDepth(model); got != "default" {
			t.Fatalf("depth = %q, want default", got)
		}
		off := session.ReasoningOff
		session.SetReasoningOverride(&off)
		if got := EffectiveReasoningDepth(model); got != "off" {
			t.Fatalf("depth = %q, want off", got)
		}
	})
}
