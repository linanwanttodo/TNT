// 评审发现项（findings）的机器可读契约与解析：评审代理在回答末尾写一个
// <tnt-findings> 块，每行一条 finding；解析后可按严重度/文件/行号稳定排序，
// 没有该块时散文原样保留。
//
// 来源：extensions/cli/src/commands/review/findings.ts
package review

import (
	"regexp"
	"sort"
	"strings"
)

// FindingSeverity 是 finding 的严重度。
type FindingSeverity string

const (
	SeverityCritical FindingSeverity = "critical"
	SeverityHigh     FindingSeverity = "high"
	SeverityMedium   FindingSeverity = "medium"
	SeverityLow      FindingSeverity = "low"
)

// Finding 是一条评审发现项。
type Finding struct {
	Severity FindingSeverity `json:"severity"`
	// File 是评审代理写下的仓库相对路径。
	File string `json:"file"`
	// Line 省略表示评审只点名了文件。
	Line    *int   `json:"line,omitempty"`
	Message string `json:"message"`
}

// ParsedFindings 是解析结果。
type ParsedFindings struct {
	Findings []Finding `json:"findings"`
	// Unread 是块内无法解析的行，保留下来避免信息丢失。
	Unread []string `json:"unread"`
}

// severityRank 与 TS 的 SEVERITY_RANK 顺序一致：越靠前越严重。
var severityRank = map[FindingSeverity]int{
	SeverityCritical: 0,
	SeverityHigh:     1,
	SeverityMedium:   2,
	SeverityLow:      3,
}

var (
	findingBlockPattern = regexp.MustCompile(`(?s)<tnt-findings>(.*?)</tnt-findings>`)
	findingLinePattern  = regexp.MustCompile(`^(critical|high|medium|low)\|([^\s|:]+)(?::(\d+))?\|(.+)$`)
)

// FINDINGS_CONTRACT 是发给评审代理的静态契约文本，形状不能每次运行都变。
const FINDINGS_CONTRACT = `Report what you found as one machine-readable block at the end of your answer, one finding per line:

<tnt-findings>
critical|src/payments.ts:123|what is wrong, and why it matters
</tnt-findings>

The severity is critical, high, medium or low; critical means data loss, a security hole, or a build that no longer runs. The path is relative to the repository and the line number is optional. Keep each finding on one line. Anything that is not a finding - context, a question, a note about what looked fine - stays in prose, which is printed as you wrote it.`

// ParseFindings 解析输出里的 findings 块；没有块时返回 nil。
func ParseFindings(output string) *ParsedFindings {
	block := findingBlockPattern.FindStringSubmatch(output)
	if block == nil {
		return nil
	}

	findings := make([]Finding, 0)
	unread := make([]string, 0)
	for _, raw := range strings.Split(block[1], "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		parsed := findingLinePattern.FindStringSubmatch(line)
		if parsed == nil {
			unread = append(unread, line)
			continue
		}
		finding := Finding{
			Severity: FindingSeverity(parsed[1]),
			File:     parsed[2],
			Message:  strings.TrimSpace(parsed[4]),
		}
		if parsed[3] != "" {
			value := 0
			for _, digit := range parsed[3] {
				value = value*10 + int(digit-'0')
			}
			finding.Line = &value
		}
		findings = append(findings, finding)
	}
	return &ParsedFindings{Findings: findings, Unread: unread}
}

// OrderFindings 按严重度、文件、行号排序，保证同一 diff 两次运行结果一致。
// 与 TS Array.sort 一样保持稳定：完全相等的项维持输入顺序。
func OrderFindings(findings []Finding) []Finding {
	ordered := make([]Finding, len(findings))
	copy(ordered, findings)
	sort.SliceStable(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		bySeverity := severityRank[a.Severity] - severityRank[b.Severity]
		if bySeverity != 0 {
			return bySeverity < 0
		}
		if a.File != b.File {
			return a.File < b.File
		}
		lineA := maxSafeInt
		if a.Line != nil {
			lineA = *a.Line
		}
		lineB := maxSafeInt
		if b.Line != nil {
			lineB = *b.Line
		}
		return lineA < lineB
	})
	return ordered
}

// maxSafeInt 对应 TS 的 Number.MAX_SAFE_INTEGER（行号缺失时排最后）。
const maxSafeInt = 9007199254740991
