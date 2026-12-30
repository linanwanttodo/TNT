// 文件用途：六态收口词汇表的测试（词表固定、首行读取、dropped 变更记录）。
//
// 来源：extensions/cli/src/team/closure.test.ts
package team

import (
	"reflect"
	"testing"
)

func TestClosureVocabularyFixesDesignStatuses(t *testing.T) {
	want := []ClosureStatus{"progress", "waiting", "ready", "blocked", "failed", "dropped"}
	if !reflect.DeepEqual(ClosureStatuses, want) {
		t.Fatalf("ClosureStatuses = %v, want %v", ClosureStatuses, want)
	}
}

func TestClosureStatusOfReadsFirstLine(t *testing.T) {
	cases := []struct {
		name   string
		report string
		want   ClosureStatus
	}{
		{"english ready", "ready\nPRD 状态更新：R1 已实现", ClosureReady},
		{"english progress", "progress：完成 R1，R2 进行中", ClosureProgress},
		{"chinese blocked", "受阻：缺部署授权", ClosureBlocked},
		{"chinese dropped", "无需处理：需求与目标矛盾", ClosureDropped},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClosureStatusOf(tc.report); got != tc.want {
				t.Errorf("ClosureStatusOf(%q) = %q, want %q", tc.report, got, tc.want)
			}
		})
	}
}

func TestClosureStatusOfRejectsNonStatusFirstLine(t *testing.T) {
	cases := []struct {
		name   string
		report string
	}{
		{"prose only", "我做完了所有条目，测试都过了。"},
		{"empty", ""},
		{"buried in second line", "一些叙述\nready：这才轮到状态词"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ClosureStatusOf(tc.report); got != "" {
				t.Errorf("ClosureStatusOf(%q) = %q, want empty", tc.report, got)
			}
		})
	}
}

func TestClosureStatusOfAcceptsPartialDraftAsProgress(t *testing.T) {
	report := "progress\nR1、R2 完成，R3 剩余；下一轮继续 R3。"
	if got := ClosureStatusOf(report); got != ClosureProgress {
		t.Errorf("ClosureStatusOf(partial draft) = %q, want progress", got)
	}
}

func TestRequiresChangeRecordOnlyForDropped(t *testing.T) {
	for _, status := range ClosureStatuses {
		want := status == ClosureDropped
		if got := RequiresChangeRecord(status); got != want {
			t.Errorf("RequiresChangeRecord(%q) = %v, want %v", status, got, want)
		}
	}
}
