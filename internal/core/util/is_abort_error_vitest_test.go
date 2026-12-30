// 中止错误识别的 parity 测试。
// 来源：core/util/isAbortError.vitest.ts
package util

import (
	"context"
	"errors"
	"testing"
)

type namedError struct{ name string }

func (e namedError) Error() string { return "x" }
func (e namedError) Name() string  { return e.name }

type codedError struct{ code string }

func (e codedError) Error() string { return "x" }
func (e codedError) Code() string  { return e.code }

type fieldError struct {
	Name string
	Code string
}

func (e fieldError) Error() string { return "x" }

func TestIsAbortErrorPositiveCases(t *testing.T) {
	if !IsAbortError("cancel") {
		t.Error(`IsAbortError("cancel") = false`)
	}
	if !IsAbortError(namedError{name: "AbortError"}) {
		t.Error("named error AbortError = false")
	}
	if !IsAbortError(codedError{code: "ABORT_ERR"}) {
		t.Error("coded error ABORT_ERR = false")
	}
	if !IsAbortError(fieldError{Name: "AbortError", Code: "ABORT_ERR"}) {
		t.Error("field error with both = false")
	}
	if !IsAbortError(fieldError{Name: "AbortError"}) {
		t.Error("field error with Name = false")
	}
	if !IsAbortError(fieldError{Code: "ABORT_ERR"}) {
		t.Error("field error with Code = false")
	}
	if !IsAbortError(map[string]any{"name": "AbortError"}) {
		t.Error("plain object AbortError = false")
	}
	if !IsAbortError(context.Canceled) {
		t.Error("context.Canceled = false")
	}
}

func TestIsAbortErrorNegativeCases(t *testing.T) {
	cases := []struct {
		name  string
		input any
	}{
		{"substring name on error", namedError{name: "NetworkAbortError"}},
		{"partial name Abort", namedError{name: "Abort"}},
		{"plain object substring name", map[string]any{"name": "AbortErrorWrapper"}},
		{"Cancel capital C", "Cancel"},
		{"CANCEL all caps", "CANCEL"},
		{"plain object code only", map[string]any{"code": "ABORT_ERR"}},
		{"plain object numeric name", map[string]any{"name": 123}},
		{"plain object null name", map[string]any{"name": nil}},
		{"nil", nil},
		{"empty string", ""},
		{"number", 42},
		{"boolean false", false},
		{"boolean true", true},
		{"regular error", errors.New("network error")},
		{"plain object without name", map[string]any{"message": "error"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if IsAbortError(tc.input) {
				t.Fatalf("IsAbortError(%#v) = true, want false", tc.input)
			}
		})
	}
}
