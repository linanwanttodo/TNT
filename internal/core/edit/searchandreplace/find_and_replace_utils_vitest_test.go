// 测试：validateSingleEdit 参数校验与 trimEmptyLines 空行裁剪。
//
// 来源：core/edit/searchAndReplace/findAndReplaceUtils.vitest.ts
package searchandreplace

import (
	"errors"
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

func intPtr(v int) *int { return &v }

func TestValidateSingleEditValidInputs(t *testing.T) {
	cases := []struct {
		name       string
		oldStr     any
		newStr     any
		replaceAll any
		want       ValidatedSingleEdit
	}{
		{"valid strings", "old", "new", Undefined, ValidatedSingleEdit{OldString: "old", NewString: "new"}},
		{"empty old for creation", "", "new content", Undefined, ValidatedSingleEdit{OldString: "", NewString: "new content"}},
		{"empty new for deletion", "delete me", "", Undefined, ValidatedSingleEdit{OldString: "delete me", NewString: ""}},
		{"multiline", "line1\nline2", "newline1\nnewline2", Undefined, ValidatedSingleEdit{OldString: "line1\nline2", NewString: "newline1\nnewline2"}},
		{"special chars", "/[a-z]+/g", "/[A-Z]+/g", Undefined, ValidatedSingleEdit{OldString: "/[a-z]+/g", NewString: "/[A-Z]+/g"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ValidateSingleEdit(tc.oldStr, tc.newStr, tc.replaceAll, nil)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}

	trueVal := true
	got, err := ValidateSingleEdit("old", "new", true, nil)
	if err != nil || got.ReplaceAll == nil || *got.ReplaceAll != trueVal {
		t.Fatalf("replaceAll true not preserved: %+v, err=%v", got, err)
	}
	falseVal := false
	got, err = ValidateSingleEdit("old", "new", false, nil)
	if err != nil || got.ReplaceAll == nil || *got.ReplaceAll != falseVal {
		t.Fatalf("replaceAll false not preserved: %+v, err=%v", got, err)
	}
	got, err = ValidateSingleEdit("old", "new", Undefined, nil)
	if err != nil || got.ReplaceAll != nil {
		t.Fatalf("replaceAll undefined not preserved: %+v, err=%v", got, err)
	}
}

func TestValidateSingleEditInvalidInputs(t *testing.T) {
	cases := []struct {
		name       string
		oldStr     any
		newStr     any
		replaceAll any
		index      *int
		wantReason util.TntErrorReason
	}{
		{"old_string null", nil, "new", Undefined, nil, util.TntErrorReasonFindAndReplaceMissingOldString},
		{"old_string undefined", Undefined, "new", Undefined, nil, util.TntErrorReasonFindAndReplaceMissingOldString},
		{"new_string undefined", "old", Undefined, Undefined, nil, util.TntErrorReasonFindAndReplaceMissingNewString},
		{"identical", "same", "same", Undefined, nil, util.TntErrorReasonFindAndReplaceIdenticalOldAndNewStrings},
		{"both empty", "", "", Undefined, nil, util.TntErrorReasonFindAndReplaceIdenticalOldAndNewStrings},
		{"replaceAll string", "old", "new", "invalid", nil, util.TntErrorReasonFindAndReplaceInvalidReplaceAll},
		{"replaceAll null", "old", "new", nil, intPtr(3), util.TntErrorReasonFindAndReplaceInvalidReplaceAll},
		{"replaceAll number", "old", "new", 1, nil, util.TntErrorReasonFindAndReplaceInvalidReplaceAll},
		{"indexed missing old", nil, "new", Undefined, intPtr(2), util.TntErrorReasonFindAndReplaceMissingOldString},
		{"indexed missing new", "old", Undefined, Undefined, intPtr(0), util.TntErrorReasonFindAndReplaceMissingNewString},
		{"indexed identical", "same", "same", Undefined, intPtr(4), util.TntErrorReasonFindAndReplaceIdenticalOldAndNewStrings},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ValidateSingleEdit(tc.oldStr, tc.newStr, tc.replaceAll, tc.index)
			var tntErr *util.TntError
			if !errors.As(err, &tntErr) || tntErr.Reason != tc.wantReason {
				t.Fatalf("expected reason %s, got %v", tc.wantReason, err)
			}
		})
	}

	// 注意：TS 的 replaceAll === null 会触发 "invalid boolean"（因为 !== undefined），
	// 而 undefined 表示省略；Go 侧 nil 表示省略，用非法类型覆盖该分支已被上表覆盖。
}

func TestTrimEmptyLines(t *testing.T) {
	cases := []struct {
		name    string
		input   []string
		fromEnd bool
		want    []string
	}{
		{"trims leading", []string{"", "", "a", "", "b"}, false, []string{"a", "", "b"}},
		{"trims trailing", []string{"a", "", "b", "", ""}, true, []string{"a", "", "b"}},
		{"all empty", []string{"", "", ""}, false, []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := TrimEmptyLines(tc.input, tc.fromEnd)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}
