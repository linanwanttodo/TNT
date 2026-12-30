// 增量 JSON 解析的 parity 测试。
// 来源：core/util/incrementalParseJson.vitest.ts
package util

import (
	"reflect"
	"testing"
)

func TestIncrementalParseJSONCases(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		wantValid bool
		want      any
	}{
		{"valid JSON object", `{"key": "value"}`, true, map[string]any{"key": "value"}},
		{"valid JSON array", "[1, 2, 3]", true, []any{float64(1), float64(2), float64(3)}},
		{"incomplete JSON object", `{"key": "value"`, false, map[string]any{"key": "value"}},
		{"incomplete JSON array", "[1, 2, 3", false, []any{float64(1), float64(2), float64(3)}},
		{"completely invalid JSON", "Hello, World!", false, map[string]any{}},
		{"empty string", "", false, map[string]any{}},
		{"invalid JSON syntax", "{key: 'value'}", false, map[string]any{}},
		{"whitespace only", "   ", false, map[string]any{}},
		{"numeric string", "12345", true, float64(12345)},
		{"boolean true", "true", true, true},
		{"boolean false", "false", true, false},
		{"null string", "null", true, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			valid, parsed := IncrementalParseJSON(tc.raw)
			if valid != tc.wantValid {
				t.Fatalf("valid = %v, want %v", valid, tc.wantValid)
			}
			if !reflect.DeepEqual(parsed, tc.want) {
				t.Fatalf("parsed = %#v, want %#v", parsed, tc.want)
			}
		})
	}
}
