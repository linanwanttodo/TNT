// 请求头规范化、逐字段比较与折叠的测试。
//
// 来源：extensions/cli/src/cache/requestHeader.test.ts
package cache_test

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/cache"
)

func requestHeaderBase() cache.RequestHeader {
	system := "base prompt"
	temp := 0.0
	mode := "default"
	return cache.RequestHeader{
		Model:         "deepseek-chat",
		SystemMessage: &system,
		Tools:         []any{map[string]any{"name": "Read"}},
		Temperature:   &temp,
		Mode:          &mode,
	}
}

func headerVariant(base cache.RequestHeader, mutate func(*cache.RequestHeader)) cache.RequestHeader {
	clone := base
	if base.Tools != nil {
		clone.Tools = append([]any(nil), base.Tools...)
	}
	mutate(&clone)
	return clone
}

func TestCanonicalHeader(t *testing.T) {
	base := requestHeaderBase()

	t.Run("normalizes an empty tool list to an absent field", func(t *testing.T) {
		emptyTools := headerVariant(base, func(h *cache.RequestHeader) { h.Tools = []any{} })
		missingTools := headerVariant(base, func(h *cache.RequestHeader) { h.Tools = nil })
		if !reflect.DeepEqual(cache.CanonicalHeader(emptyTools), cache.CanonicalHeader(missingTools)) {
			t.Errorf("canonical(empty tools) = %+v, canonical(missing) = %+v",
				cache.CanonicalHeader(emptyTools), cache.CanonicalHeader(missingTools))
		}
	})

	t.Run("keeps a non-empty tool list", func(t *testing.T) {
		canonical := cache.CanonicalHeader(base)
		if !reflect.DeepEqual(canonical.Tools, []any{map[string]any{"name": "Read"}}) {
			t.Errorf("tools = %#v", canonical.Tools)
		}
	})

	t.Run("drops undefined optional fields", func(t *testing.T) {
		canonical := cache.CanonicalHeader(cache.RequestHeader{Model: "m"})
		encoded, _ := json.Marshal(canonical)
		if strings.Contains(string(encoded), `"temperature":`) {
			t.Errorf("canonical JSON = %s, want no temperature field", encoded)
		}
		if canonical.Temperature != nil || canonical.SystemMessage != nil {
			t.Errorf("canonical = %+v, want nil optional fields", canonical)
		}
	})
}

func TestHeaderEquals(t *testing.T) {
	base := requestHeaderBase()

	t.Run("is equal for an empty tool list and a missing one", func(t *testing.T) {
		emptyTools := headerVariant(base, func(h *cache.RequestHeader) { h.Tools = []any{} })
		missingTools := headerVariant(base, func(h *cache.RequestHeader) { h.Tools = nil })
		result := cache.HeaderEquals(emptyTools, missingTools)
		if !result.Equal || len(result.DifferingFields) != 0 {
			t.Errorf("result = %+v, want equal with no differing fields", result)
		}
	})

	t.Run("names the field that differs", func(t *testing.T) {
		other := headerVariant(base, func(h *cache.RequestHeader) { h.Model = "other" })
		result := cache.HeaderEquals(base, other)
		if result.Equal || !reflect.DeepEqual(result.DifferingFields, []string{"model"}) {
			t.Errorf("result = %+v, want model to differ", result)
		}
	})

	t.Run("detects a system prompt change", func(t *testing.T) {
		changed := headerVariant(base, func(h *cache.RequestHeader) { value := "changed"; h.SystemMessage = &value })
		result := cache.HeaderEquals(base, changed)
		if result.Equal || !reflect.DeepEqual(result.DifferingFields, []string{"systemMessage"}) {
			t.Errorf("result = %+v, want systemMessage to differ", result)
		}
	})

	t.Run("detects a tool set change", func(t *testing.T) {
		changed := headerVariant(base, func(h *cache.RequestHeader) {
			h.Tools = []any{map[string]any{"name": "Bash"}}
		})
		result := cache.HeaderEquals(base, changed)
		if result.Equal || !reflect.DeepEqual(result.DifferingFields, []string{"tools"}) {
			t.Errorf("result = %+v, want tools to differ", result)
		}
	})

	t.Run("detects an appended system prompt update", func(t *testing.T) {
		first := headerVariant(base, func(h *cache.RequestHeader) { h.SystemMessageUpdates = []string{"new"} })
		second := headerVariant(base, func(h *cache.RequestHeader) { h.SystemMessageUpdates = []string{"newer"} })
		result := cache.HeaderEquals(first, second)
		if result.Equal || !reflect.DeepEqual(result.DifferingFields, []string{"systemMessageUpdates"}) {
			t.Errorf("result = %+v, want systemMessageUpdates to differ", result)
		}
	})

	t.Run("detects a tool reorder", func(t *testing.T) {
		changed := headerVariant(base, func(h *cache.RequestHeader) {
			h.Tools = []any{map[string]any{"name": "Bash"}, map[string]any{"name": "Read"}}
		})
		if cache.HeaderEquals(base, changed).Equal {
			t.Error("equal = true, want false for a reordered tool list")
		}
	})

	t.Run("reports every differing field", func(t *testing.T) {
		changed := headerVariant(base, func(h *cache.RequestHeader) {
			mode := "plan"
			maxTokens := 4096
			h.Mode = &mode
			h.MaxTokens = &maxTokens
		})
		differing := cache.HeaderEquals(base, changed).DifferingFields
		sort.Strings(differing)
		if !reflect.DeepEqual(differing, []string{"maxTokens"}) {
			t.Errorf("differingFields = %v, want [maxTokens]", differing)
		}
	})

	t.Run("is equal for the same header", func(t *testing.T) {
		if !cache.HeaderEquals(base, base).Equal {
			t.Error("equal = false, want true")
		}
	})
}

func TestFoldRequestHeader(t *testing.T) {
	base := requestHeaderBase()

	t.Run("leaves the permission mode out of the identity", func(t *testing.T) {
		plan := headerVariant(base, func(h *cache.RequestHeader) { value := "plan"; h.Mode = &value })
		canonical := cache.CanonicalHeader(plan)
		if canonical.Mode != nil {
			t.Errorf("canonical.Mode = %q, want nil", *canonical.Mode)
		}
		encoded, _ := json.Marshal(canonical)
		if strings.Contains(string(encoded), `"mode":`) {
			t.Errorf("canonical JSON = %s, want no mode field", encoded)
		}
	})

	t.Run("lists the fields in a stable order", func(t *testing.T) {
		fields := cache.FoldRequestHeader(base).Fields
		want := []string{"model", "systemMessage", "temperature", "tools"}
		if !reflect.DeepEqual(fields, want) {
			t.Errorf("fields = %v, want %v", fields, want)
		}
	})

	t.Run("does not list fields that were never set", func(t *testing.T) {
		fields := cache.FoldRequestHeader(cache.RequestHeader{Model: "m"}).Fields
		if !reflect.DeepEqual(fields, []string{"model"}) {
			t.Errorf("fields = %v, want [model]", fields)
		}
	})

	t.Run("produces the same key for headers that differ only in field order", func(t *testing.T) {
		a := cache.FoldRequestHeader(base)
		rebuilt := cache.RequestHeader{
			Mode:          base.Mode,
			Model:         base.Model,
			Temperature:   base.Temperature,
			SystemMessage: base.SystemMessage,
			Tools:         base.Tools,
		}
		b := cache.FoldRequestHeader(rebuilt)
		if a.Key != b.Key {
			t.Errorf("key a = %s, key b = %s", a.Key, b.Key)
		}
	})

	t.Run("produces different keys when the prompt differs", func(t *testing.T) {
		a := cache.FoldRequestHeader(base)
		other := headerVariant(base, func(h *cache.RequestHeader) { value := "other"; h.SystemMessage = &value })
		b := cache.FoldRequestHeader(other)
		if a.Key == b.Key {
			t.Errorf("keys equal: %s", a.Key)
		}
	})
}
