// 测试：validateMultiEdit 共享校验与 executeMultiFindAndReplace 顺序执行。
//
// 来源：core/edit/searchAndReplace/multiEdit.vitest.ts
package searchandreplace

import (
	"errors"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools/definitions"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func boolPtr(v bool) *bool { return &v }

func TestValidateMultiEdit(t *testing.T) {
	t.Run("edits not an array", func(t *testing.T) {
		_, err := ValidateMultiEdit(map[string]any{"edits": "not an array"})
		expectTntReason(t, err, util.TntErrorReasonMultiEditEditsArrayRequired)
	})
	t.Run("edits missing", func(t *testing.T) {
		_, err := ValidateMultiEdit(map[string]any{})
		expectTntReason(t, err, util.TntErrorReasonMultiEditEditsArrayRequired)
	})
	t.Run("edits empty", func(t *testing.T) {
		_, err := ValidateMultiEdit(map[string]any{"edits": []any{}})
		expectTntReason(t, err, util.TntErrorReasonMultiEditEditsArrayEmpty)
	})
	t.Run("valid edits", func(t *testing.T) {
		edits := []any{map[string]any{"old_string": "hello", "new_string": "world"}}
		got, err := ValidateMultiEdit(map[string]any{"edits": edits})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(got) != 1 || got[0].OldString != "hello" || got[0].NewString != "world" {
			t.Fatalf("unexpected edits: %+v", got)
		}
	})

	invalid := []struct {
		name       string
		edits      []any
		wantReason util.TntErrorReason
	}{
		{"missing old_string", []any{map[string]any{"old_string": nil, "new_string": "Hi there"}}, util.TntErrorReasonFindAndReplaceMissingOldString},
		{"missing new_string", []any{map[string]any{"old_string": "Hello world", "new_string": nil}}, util.TntErrorReasonFindAndReplaceMissingNewString},
		{"identical strings", []any{map[string]any{"old_string": "Hello world", "new_string": "Hello world"}}, util.TntErrorReasonFindAndReplaceIdenticalOldAndNewStrings},
		{"non-first empty old_string", []any{
			map[string]any{"old_string": "Hello world", "new_string": "Hi there"},
			map[string]any{"old_string": "", "new_string": "Invalid insertion"},
		}, util.TntErrorReasonFindAndReplaceNonFirstEmptyOldString},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ValidateMultiEdit(map[string]any{"edits": tc.edits})
			expectTntReason(t, err, tc.wantReason)
		})
	}

	t.Run("first empty old_string allowed", func(t *testing.T) {
		_, err := ValidateMultiEdit(map[string]any{"edits": []any{
			map[string]any{"old_string": "", "new_string": "New content"},
		}})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}

func TestExecuteMultiFindAndReplace(t *testing.T) {
	originalContent := "Hello world\nThis is a test file\nGoodbye world"

	op := func(oldStr, newStr string, replaceAll *bool) definitions.EditOperation {
		return definitions.EditOperation{OldString: oldStr, NewString: newStr, ReplaceAll: replaceAll}
	}

	cases := []struct {
		name    string
		content string
		edits   []definitions.EditOperation
		want    string
	}{
		{"single edit", originalContent, []definitions.EditOperation{op("Hello world", "Hi there", nil)}, "Hi there\nThis is a test file\nGoodbye world"},
		{"multiple edits", originalContent, []definitions.EditOperation{op("Hello world", "Hi there", nil), op("Goodbye world", "See you later", nil)}, "Hi there\nThis is a test file\nSee you later"},
		{"replace_all", originalContent, []definitions.EditOperation{op("world", "universe", boolPtr(true))}, "Hello universe\nThis is a test file\nGoodbye universe"},
		{"empty old insertion", originalContent, []definitions.EditOperation{op("", "New first line\n", nil)}, "New first line\nHello world\nThis is a test file\nGoodbye world"},
		{"empty file insertion", "", []definitions.EditOperation{op("", "Content for empty file", nil)}, "Content for empty file"},
		{"sequential edits", originalContent, []definitions.EditOperation{op("Hello world", "Hi universe", nil), op("Hi universe", "Greetings cosmos", nil)}, "Greetings cosmos\nThis is a test file\nGoodbye world"},
		{"whitespace differences", "function test() {\n  return true;\n}", []definitions.EditOperation{op("function test(){return true;}", "function test() { return false; }", nil)}, "function test() { return false; }"},
		{"mixed replace_all", "x y x z x", []definitions.EditOperation{op("x", "a", boolPtr(true)), op("y", "b", nil)}, "a b a z a"},
		{"count edits correctly", originalContent, []definitions.EditOperation{op("Hello", "Hi", nil), op("world", "universe", boolPtr(true))}, "Hi universe\nThis is a test file\nGoodbye universe"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ExecuteMultiFindAndReplace(tc.content, tc.edits)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}

	t.Run("old_string not found", func(t *testing.T) {
		_, err := ExecuteMultiFindAndReplace(originalContent, []definitions.EditOperation{op("Not found", "Hi there", nil)})
		expectTntReason(t, err, util.TntErrorReasonFindAndReplaceOldStringNotFound)
	})
	t.Run("multiple occurrences without replace_all", func(t *testing.T) {
		_, err := ExecuteMultiFindAndReplace(originalContent, []definitions.EditOperation{op("world", "universe", boolPtr(false))})
		expectTntReason(t, err, util.TntErrorReasonFindAndReplaceMultipleOccurrences)
	})
	t.Run("not found in sequence", func(t *testing.T) {
		_, err := ExecuteMultiFindAndReplace("Hello world", []definitions.EditOperation{op("Hello", "Hi", nil), op("not found", "test", nil)})
		expectTntReason(t, err, util.TntErrorReasonFindAndReplaceOldStringNotFound)
	})
	t.Run("blames the earlier edit", func(t *testing.T) {
		_, err := ExecuteMultiFindAndReplace("Hello world\nGoodbye world", []definitions.EditOperation{
			op("Hello world", "Hi there", nil),
			op("Hello world", "Hey", nil),
		})
		var tntErr *util.TntError
		if !errors.As(err, &tntErr) {
			t.Fatalf("expected TntError, got %v", err)
		}
		if !strings.Contains(tntErr.Message, "Edit at index 1") {
			t.Fatalf("missing index: %s", tntErr.Message)
		}
		if !strings.Contains(tntErr.Message, EarlyEditCauseLine) {
			t.Fatalf("missing early edit cause: %s", tntErr.Message)
		}
	})
	t.Run("does not blame earlier edit for text never in file", func(t *testing.T) {
		_, err := ExecuteMultiFindAndReplace("Hello world\nGoodbye world", []definitions.EditOperation{
			op("Hello world", "Hi there", nil),
			op("never in the file", "Hey", nil),
		})
		var tntErr *util.TntError
		if !errors.As(err, &tntErr) {
			t.Fatalf("expected TntError, got %v", err)
		}
		if !strings.Contains(tntErr.Message, "Edit at index 1") {
			t.Fatalf("missing index: %s", tntErr.Message)
		}
		if strings.Contains(tntErr.Message, EarlyEditCauseLine) {
			t.Fatalf("unexpected early edit cause: %s", tntErr.Message)
		}
	})
}
