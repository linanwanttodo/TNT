// 评审结果报告渲染：text 面向终端（TTY 时上色），json 面向管道消费
// （findings 作为结构化数据附加，原始 output 字节不变）。
//
// 来源：extensions/cli/src/commands/review/renderReport.ts
package review

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/startup"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// ReviewResult 是单个评审代理的运行结果。
type ReviewResult struct {
	// Agent 是代理 slug 或本地路径。
	Agent string `json:"agent"`
	// Name 是展示名。
	Name string `json:"name"`
	// Status 为 pass / fail / error。
	Status string `json:"status"`
	// Patch 是代理建议修改的 unified diff。
	Patch string `json:"patch"`
	// Output 是代理的文本输出。
	Output string `json:"output"`
	// Duration 单位为秒。
	Duration float64 `json:"duration"`
	// Error 在 status 为 error 时给出错误信息。
	Error string `json:"error,omitempty"`
}

// RenderOptions 是报告渲染选项。
type RenderOptions struct {
	Format string
}

// RenderReport 渲染评审结果报告。
func RenderReport(results []ReviewResult, options RenderOptions) string {
	if options.Format == "json" {
		return renderJSONReport(results)
	}
	return renderTextReport(results)
}

type jsonReportReview struct {
	Agent    string     `json:"agent"`
	Name     string     `json:"name"`
	Status   string     `json:"status"`
	Patch    string     `json:"patch"`
	Output   string     `json:"output"`
	Duration float64    `json:"duration"`
	Findings *[]Finding `json:"findings,omitempty"`
	Error    string     `json:"error,omitempty"`
}

type jsonReportSummary struct {
	Total   int `json:"total"`
	Passed  int `json:"passed"`
	Failed  int `json:"failed"`
	Errored int `json:"errored"`
}

type jsonReport struct {
	Reviews []jsonReportReview `json:"reviews"`
	Summary jsonReportSummary  `json:"summary"`
}

func renderJSONReport(results []ReviewResult) string {
	passed, failed, errored := 0, 0, 0
	reviews := make([]jsonReportReview, 0, len(results))
	for _, result := range results {
		switch result.Status {
		case "pass":
			passed++
		case "fail":
			failed++
		case "error":
			errored++
		}
		entry := jsonReportReview{
			Agent:    result.Agent,
			Name:     result.Name,
			Status:   result.Status,
			Patch:    result.Patch,
			Output:   result.Output,
			Duration: result.Duration,
			Error:    result.Error,
		}
		if parsed := ParseFindings(result.Output); parsed != nil && len(parsed.Findings) > 0 {
			ordered := OrderFindings(parsed.Findings)
			entry.Findings = &ordered
		}
		reviews = append(reviews, entry)
	}
	report := jsonReport{
		Reviews: reviews,
		Summary: jsonReportSummary{
			Total:   len(results),
			Passed:  passed,
			Failed:  failed,
			Errored: errored,
		},
	}
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(report)
	// Encoder.Encode 会追加换行；TS 的 JSON.stringify 没有。
	return strings.TrimSuffix(buffer.String(), "\n")
}

// findingLine 每行一条 finding，严重度在前，读者不用自己找位置。
func findingLine(finding Finding) string {
	where := finding.File
	if finding.Line != nil && *finding.Line != 0 {
		where = fmt.Sprintf("%s:%d", finding.File, *finding.Line)
	}
	return fmt.Sprintf("%s  %s  %s", finding.Severity, where, finding.Message)
}

func stdoutIsTTY() bool {
	if startup.IsAgent() {
		return false
	}
	info, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

const (
	ansiRed    = "\x1b[31m"
	ansiDim    = "\x1b[2m"
	ansiEnd    = "\x1b[39m"
	ansiDimEnd = "\x1b[22m"
)

func paint(isTTY bool, prefix, text, suffix string) string {
	if !isTTY {
		return text
	}
	return prefix + text + suffix
}

var findingsBlockPattern = regexp.MustCompile(`(?s)<tnt-findings>.*?</tnt-findings>`)

func renderTextReport(results []ReviewResult) string {
	isTTY := stdoutIsTTY()
	lines := make([]string, 0)

	failedResults := make([]ReviewResult, 0)
	for _, result := range results {
		if result.Status == "fail" || result.Status == "error" {
			failedResults = append(failedResults, result)
		}
	}

	for _, result := range failedResults {
		durationStr := fmt.Sprintf("(%.1fs)", result.Duration)
		if result.Status == "error" {
			header := paint(isTTY, ansiRed, "## ✗ "+result.Name, ansiEnd) + " " +
				paint(isTTY, ansiDim, durationStr, ansiDimEnd)
			if !isTTY {
				header = "## ✗ " + result.Name + " " + durationStr
			}
			lines = append(lines, header)
			errorText := result.Error
			if errorText == "" {
				errorText = i18n.T("reviewReport.unknownError", nil)
			}
			lines = append(lines, i18n.T("reviewReport.errorLine", map[string]any{"message": errorText}))
		} else {
			header := paint(isTTY, ansiRed, "## ✗ "+result.Name, ansiEnd) + " " +
				paint(isTTY, ansiDim, durationStr, ansiDimEnd)
			if !isTTY {
				header = "## ✗ " + result.Name + " " + durationStr
			}
			lines = append(lines, header)
			lines = append(lines, "")

			parsed := ParseFindings(result.Output)
			ordered := []Finding{}
			if parsed != nil {
				ordered = OrderFindings(parsed.Findings)
			}
			if len(ordered) > 0 {
				lines = append(lines, i18n.T("reviewReport.findings", map[string]any{"hashes": "###"}))
				for _, finding := range ordered {
					lines = append(lines, "- "+findingLine(finding))
				}
				lines = append(lines, "")
			}

			prose := result.Output
			if parsed != nil {
				prose = strings.TrimSpace(findingsBlockPattern.ReplaceAllString(result.Output, ""))
			} else {
				prose = strings.TrimSpace(result.Output)
			}
			unreadLines := []string{}
			if parsed != nil {
				for _, line := range parsed.Unread {
					unreadLines = append(unreadLines, "- "+line)
				}
			}
			parts := make([]string, 0, 2)
			if prose != "" {
				parts = append(parts, prose)
			}
			if joined := strings.Join(unreadLines, "\n"); joined != "" {
				parts = append(parts, joined)
			}
			if combined := strings.Join(parts, "\n\n"); combined != "" {
				lines = append(lines, combined)
				lines = append(lines, "")
			}

			if strings.TrimSpace(result.Patch) != "" {
				lines = append(lines, i18n.T("reviewReport.suggestedChanges", map[string]any{"hashes": "###"}))
				lines = append(lines, "```diff")
				lines = append(lines, strings.TrimSpace(result.Patch))
				lines = append(lines, "```")
			}
		}
		lines = append(lines, "")
	}

	if len(failedResults) > 0 {
		lines = append(lines, "---")
		summary := i18n.T("reviewReport.summary", map[string]any{"failed": len(failedResults), "total": len(results)})
		lines = append(lines, paint(isTTY, ansiRed, summary, ansiEnd))
		lines = append(lines, "")
	}

	lines = append(lines, paint(isTTY, ansiDim, "Tip: Run these automatically on every PR → https://github.com/linanwanttodo/TNT", ansiDimEnd))
	return strings.Join(lines, "\n")
}
