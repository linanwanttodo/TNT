// 文件用途：next-edit 通用工具的等价测试（翻译自 TS vitest）。
// 来源：core/nextEdit/utils.vitest.ts
package nextedit

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
)

func TestIsNextEditTest(t *testing.T) {
	cases := []struct {
		name  string
		value string
		set   bool
		want  bool
	}{
		{name: "returns true when NEXT_EDIT_TEST_ENABLED is 'true'", value: "true", set: true, want: true},
		{name: "returns false when NEXT_EDIT_TEST_ENABLED is 'false'", value: "false", set: true, want: false},
		{name: "returns false when NEXT_EDIT_TEST_ENABLED is undefined", set: false, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.set {
				t.Setenv("NEXT_EDIT_TEST_ENABLED", tc.value)
			} else {
				t.Setenv("NEXT_EDIT_TEST_ENABLED", "")
			}
			if got := IsNextEditTest(); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestIsWhitespaceOnlyDeletion(t *testing.T) {
	oldLine := func(line string) core.DiffLine {
		return core.DiffLine{DiffObject: core.DiffObject{Type: "old"}, Line: line}
	}
	newLine := func(line string) core.DiffLine {
		return core.DiffLine{DiffObject: core.DiffObject{Type: "new"}, Line: line}
	}
	cases := []struct {
		name      string
		diffLines []core.DiffLine
		want      bool
	}{
		{
			name:      "returns true for whitespace-only deletions",
			diffLines: []core.DiffLine{oldLine("   "), oldLine("\t")},
			want:      true,
		},
		{
			name:      "returns false for non-whitespace deletions",
			diffLines: []core.DiffLine{oldLine("code"), oldLine(" ")},
			want:      false,
		},
		{
			name:      "returns false for mixed content",
			diffLines: []core.DiffLine{oldLine("   "), oldLine("code")},
			want:      false,
		},
		{
			name:      "returns false for mixed type",
			diffLines: []core.DiffLine{oldLine("   "), newLine("")},
			want:      false,
		},
		{
			name:      "returns true for empty array",
			diffLines: []core.DiffLine{},
			want:      true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsWhitespaceOnlyDeletion(tc.diffLines); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestConvertNextEditModelNameToEnum(t *testing.T) {
	allModels := []llm.NextEditModel{llm.NextEditModelMercuryCoder, llm.NextEditModelInstinct}

	t.Run("returns correct enum for exact matches", func(t *testing.T) {
		for _, model := range allModels {
			got, ok := ConvertNextEditModelNameToEnum(model)
			if !ok || got != model {
				t.Fatalf("got (%q, %v), want %q", got, ok, model)
			}
		}
	})

	t.Run("returns correct enum when model name is contained in a longer string", func(t *testing.T) {
		if got, ok := ConvertNextEditModelNameToEnum("inception/mercury-coder"); !ok || got != llm.NextEditModelMercuryCoder {
			t.Fatalf("got (%q, %v), want mercury-coder", got, ok)
		}
		if got, ok := ConvertNextEditModelNameToEnum("blah/instinct"); !ok || got != llm.NextEditModelInstinct {
			t.Fatalf("got (%q, %v), want instinct", got, ok)
		}
	})

	t.Run("returns undefined for non-matching model names", func(t *testing.T) {
		for _, name := range []string{"unknown-model", "random-string", ""} {
			if got, ok := ConvertNextEditModelNameToEnum(name); ok {
				t.Fatalf("got (%q, true), want no match for %q", got, name)
			}
		}
	})

	t.Run("returns first match when multiple models could match", func(t *testing.T) {
		got, ok := ConvertNextEditModelNameToEnum("model-that-contains-multiple-matches")
		if ok {
			found := false
			for _, model := range allModels {
				if model == got {
					found = true
				}
			}
			if !found {
				t.Fatalf("result %q is not a NEXT_EDIT_MODELS value", got)
			}
		}
	})
}
