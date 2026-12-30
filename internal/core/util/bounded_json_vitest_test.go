// 有界 JSON 解析测试。
// 来源：core/util/boundedJson.vitest.ts
package util

import (
	"reflect"
	"strings"
	"testing"
)

func intPtrForTest(v int) *int { return &v }

func TestParseJSONWithLimits(t *testing.T) {
	t.Run("parses ordinary JSON", func(t *testing.T) {
		got, err := ParseJSONWithLimits[any](`{"a":[1,{"b":"}"}]}`, JsonParseLimits{})
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"a": []any{float64(1), map[string]any{"b": "}"}}}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("got %#v, want %#v", got, want)
		}
	})

	t.Run("rejects nesting beyond the depth limit", func(t *testing.T) {
		_, err := ParseJSONWithLimits[any]("[[[[]]]]", JsonParseLimits{MaxDepth: intPtrForTest(3)})
		if err == nil || !strings.Contains(err.Error(), "nesting") {
			t.Errorf("error = %v, want nesting error", err)
		}
	})

	t.Run("rejects input beyond the byte limit", func(t *testing.T) {
		_, err := ParseJSONWithLimits[any](`{"a":"xxxxxxxxxx"}`, JsonParseLimits{MaxBytes: intPtrForTest(10)})
		if err == nil || !strings.Contains(err.Error(), "bytes") {
			t.Errorf("error = %v, want bytes error", err)
		}
	})

	t.Run("ignores brackets inside strings", func(t *testing.T) {
		_, err := ParseJSONWithLimits[any](`{"a":"[[[[[[[[[[[[[[[[[[["}`, JsonParseLimits{MaxDepth: intPtrForTest(2)})
		if err != nil {
			t.Errorf("unexpected error: %v", err)
		}
	})
}
