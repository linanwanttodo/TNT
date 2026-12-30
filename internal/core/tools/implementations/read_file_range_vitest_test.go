// 行号参数解析测试：正整数、缺失、非法、向下取整与负数。
// 来源：core/tools/implementations/readFileRange.vitest.ts
package implementations

import (
	"strings"
	"testing"
)

func TestReadFileRangeValidatesPositiveLineNumberArguments(t *testing.T) {
	for _, args := range []map[string]any{
		{"startLine": float64(1)},
		{"startLine": "1"},
		{"startLine": float64(100)},
	} {
		if _, err := implNumberArg(args, "startLine"); err != nil {
			t.Errorf("implNumberArg(%v) unexpected error: %v", args, err)
		}
	}
	for _, args := range []map[string]any{
		{"endLine": float64(5)},
		{"endLine": "10"},
		{"endLine": float64(1000)},
	} {
		if _, err := implNumberArg(args, "endLine"); err != nil {
			t.Errorf("implNumberArg(%v) unexpected error: %v", args, err)
		}
	}

	cases := []struct {
		args map[string]any
		name string
		want string
	}{
		{map[string]any{}, "startLine", "Argument `startLine` is required (type number)"},
		{map[string]any{}, "endLine", "Argument `endLine` is required (type number)"},
		{map[string]any{"startLine": "not-a-number"}, "startLine", "Argument `startLine` must be a valid number"},
		{map[string]any{"endLine": true}, "endLine", "Argument `endLine` must be a valid number"},
	}
	for _, tc := range cases {
		_, err := implNumberArg(tc.args, tc.name)
		if err == nil {
			t.Errorf("implNumberArg(%v, %q) expected error", tc.args, tc.name)
			continue
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Errorf("implNumberArg(%v, %q) error = %q, want substring %q", tc.args, tc.name, err.Error(), tc.want)
		}
	}
}

func TestReadFileRangeHandlesLineNumberConversion(t *testing.T) {
	cases := []struct {
		args map[string]any
		want int64
	}{
		{map[string]any{"line": float64(1)}, 1},
		{map[string]any{"line": "5"}, 5},
		{map[string]any{"line": float64(10.7)}, 10},
		{map[string]any{"line": "15.9"}, 15},
	}
	for _, tc := range cases {
		got, err := implNumberArg(tc.args, "line")
		if err != nil {
			t.Errorf("implNumberArg(%v) error: %v", tc.args, err)
			continue
		}
		if got != tc.want {
			t.Errorf("implNumberArg(%v) = %d, want %d", tc.args, got, tc.want)
		}
	}
}

func TestReadFileRangeParsesNegativeNumbers(t *testing.T) {
	cases := []struct {
		args map[string]any
		want int64
	}{
		{map[string]any{"line": float64(-1)}, -1},
		{map[string]any{"line": float64(-10)}, -10},
		{map[string]any{"line": "-5"}, -5},
	}
	for _, tc := range cases {
		got, err := implNumberArg(tc.args, "line")
		if err != nil {
			t.Errorf("implNumberArg(%v) error: %v", tc.args, err)
			continue
		}
		if got != tc.want {
			t.Errorf("implNumberArg(%v) = %d, want %d", tc.args, got, tc.want)
		}
	}
}

func TestReadFileRangeHandlesOutOfBoundsRangesGracefully(t *testing.T) {
	startLine, err := implNumberArg(map[string]any{"startLine": float64(1000)}, "startLine")
	if err != nil || startLine != 1000 {
		t.Errorf("startLine = %d, err = %v, want 1000", startLine, err)
	}
	endLine, err := implNumberArg(map[string]any{"endLine": float64(2000)}, "endLine")
	if err != nil || endLine != 2000 {
		t.Errorf("endLine = %d, err = %v, want 2000", endLine, err)
	}
}
