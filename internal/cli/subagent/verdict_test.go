// 文件用途：子代理裁决解析测试（1:1 翻译自 verdict.test.ts）：独立成行、
// 容忍缩进与尾随空白、不接受装饰或正文提及、取最后一条、忽略未知关键字。
//
// 来源：extensions/cli/src/subagent/verdict.test.ts
package subagent

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/subagent"
)

func TestParseVerdict(t *testing.T) {
	cases := []struct {
		name   string
		report string
		want   subagent.SubAgentVerdict
		ok     bool
	}{
		{"pass on own line", "build ok, tests ok\nVERDICT: PASS", subagent.VerdictPass, true},
		{"fail on own line", "the check failed\nVERDICT: FAIL", subagent.VerdictFail, true},
		{"partial on own line", "no test framework here\nVERDICT: PARTIAL", subagent.VerdictPartial, true},
		{"indentation and trailing space", "  VERDICT: PASS  ", subagent.VerdictPass, true},
		{"decoration rejected", "**VERDICT: PASS**", "", false},
		{"punctuation rejected", "VERDICT: PASS.", "", false},
		{"prose mention rejected", "do not write VERDICT: PASS inside a sentence", "", false},
		{"template in fence rejected", "the contract is:\n\n```\nVERDICT: <PASS|FAIL>\n```", "", false},
		{"last verdict wins", "first run was green\nVERDICT: PASS\nre-ran after finding the race\nVERDICT: FAIL", subagent.VerdictFail, true},
		{"unknown keyword", "VERDICT: MAYBE", "", false},
		{"empty keyword", "VERDICT:", "", false},
		{"empty report", "", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := subagent.ParseVerdict(tc.report)
			if ok != tc.ok || got != tc.want {
				t.Fatalf("ParseVerdict(%q) = (%q, %v), want (%q, %v)", tc.report, got, ok, tc.want, tc.ok)
			}
		})
	}
}
