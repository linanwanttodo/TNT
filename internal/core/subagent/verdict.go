// 子代理裁决（verdict）：把“验证类”子代理的结论从正文里读出来，让调用方
// 可以直接分支判断，而不是重读整段叙述。
//
// 裁决行必须独立成行：前缀后恰好一个关键字。行内匹配会让
// “there is no VERDICT: PASS here” 这类句子也被判为结果，而报告里引用的
// 模板也会在第一行命中，所以取最后一条独立成行的裁决。
//
// 来源：core/subagent/verdict.ts
package subagent

import (
	"regexp"
	"strings"
)

// SubAgentVerdict 是一次验证性委派的结果分类（由 report/executor 共用）。
type SubAgentVerdict string

const (
	VerdictPass    SubAgentVerdict = "pass"
	VerdictFail    SubAgentVerdict = "fail"
	VerdictPartial SubAgentVerdict = "partial"
)

// verdictLine 对应 TS 的 /^[ \t]*VERDICT:[ \t]*(PASS|FAIL|PARTIAL)[ \t]*$/gim。
var verdictLine = regexp.MustCompile(`(?im)^[ \t]*VERDICT:[ \t]*(PASS|FAIL|PARTIAL)[ \t]*$`)

// ParseVerdict 返回报告里最后一条独立成行的裁决；没有时 ok 为 false。
func ParseVerdict(report string) (SubAgentVerdict, bool) {
	verdict := SubAgentVerdict("")
	found := false
	for _, match := range verdictLine.FindAllStringSubmatch(report, -1) {
		verdict = SubAgentVerdict(strings.ToLower(match[1]))
		found = true
	}
	return verdict, found
}
