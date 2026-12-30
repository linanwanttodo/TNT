// 括号匹配服务补充测试（TS 侧用例在 sharedImplementations.vitest.ts，属其它批次）。
// 来源：core/util/BracketMatchingService.ts
package util

import (
	"iter"
	"slices"
	"testing"
)

func chunkStream(chunks ...string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for _, chunk := range chunks {
			if !yield(chunk) {
				return
			}
		}
	}
}

func collectStream(stream iter.Seq[string]) []string {
	var out []string
	for chunk := range stream {
		out = append(out, chunk)
	}
	return out
}

func TestBracketMatchingServiceStopOnUnmatchedClosingBracket(t *testing.T) {
	t.Run("stops at an unmatched closing bracket", func(t *testing.T) {
		service := &BracketMatchingService{}
		got := collectStream(service.StopOnUnmatchedClosingBracket(
			chunkStream("hello ", "world", ")"), "", "", "a.ts", false,
		))
		want := []string{"", "hello ", "world", ""}
		if !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("allows closing brackets opened on the current line", func(t *testing.T) {
		service := &BracketMatchingService{}
		got := collectStream(service.StopOnUnmatchedClosingBracket(
			chunkStream("bar", ") baz"), "foo(", "", "a.ts", false,
		))
		// 首个非空白字符前的前缀会被单独产出一次（与 TS 相同）。
		want := []string{"", "bar", ") baz"}
		if !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("cuts the chunk at a mismatched closing bracket", func(t *testing.T) {
		service := &BracketMatchingService{}
		got := collectStream(service.StopOnUnmatchedClosingBracket(
			chunkStream("bar}", "more"), "foo(", "", "a.ts", false,
		))
		want := []string{"", "bar"}
		if !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("carries opening brackets from the previous completion in multiline mode", func(t *testing.T) {
		service := &BracketMatchingService{}
		service.HandleAcceptedCompletion("func() {", "a.go")
		got := collectStream(service.StopOnUnmatchedClosingBracket(
			chunkStream("x", "}"), "", "", "a.go", true,
		))
		want := []string{"", "x", "}"}
		if !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("does not reuse brackets from another file", func(t *testing.T) {
		service := &BracketMatchingService{}
		service.HandleAcceptedCompletion("func() {", "a.go")
		got := collectStream(service.StopOnUnmatchedClosingBracket(
			chunkStream("x", "}"), "", "", "b.go", true,
		))
		want := []string{"", "x", ""}
		if !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("stacks opening brackets for closing brackets in the suffix", func(t *testing.T) {
		service := &BracketMatchingService{}
		got := collectStream(service.StopOnUnmatchedClosingBracket(
			chunkStream(")"), "", ")", "a.ts", true,
		))
		want := []string{")"}
		if !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("lets leading whitespace and closing brackets through", func(t *testing.T) {
		service := &BracketMatchingService{}
		got := collectStream(service.StopOnUnmatchedClosingBracket(
			chunkStream(" )", "x"), "", "", "a.ts", true,
		))
		want := []string{" )", "", "x"}
		if !slices.Equal(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	})
}
