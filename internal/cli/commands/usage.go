// `tnt usage`：本地 token 用量、成本、每日热力图与会话开销；`--json` 输出机器可读 schema。
//
// 来源：extensions/cli/src/commands/usage.ts
package commands

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"

	cliusage "github.com/linanwanttodo/TNT/internal/cli/usage"
	coreusage "github.com/linanwanttodo/TNT/internal/core/usage"
	"golang.org/x/term"
)

// UsageCommandOptions 是 usage 命令的入参；数值仍以字符串传入，和对应的 argv 一样解析。
type UsageCommandOptions struct {
	JSON  bool
	Days  string
	Width string
}

// parsePositiveInt 复刻 JS Number.parseInt(value, 10) 的前缀解析，并要求结果为正。
func parsePositiveInt(value string) (int, bool) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return 0, false
	}
	index := 0
	if trimmed[index] == '+' || trimmed[index] == '-' {
		index++
	}
	start := index
	for index < len(trimmed) && trimmed[index] >= '0' && trimmed[index] <= '9' {
		index++
	}
	if index == start {
		return 0, false
	}
	parsed, err := strconv.Atoi(trimmed[:index])
	if err != nil || parsed <= 0 {
		return 0, false
	}
	return parsed, true
}

func terminalColumns() int {
	width, _, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || width <= 0 {
		return 0
	}
	return width
}

// UsageCommand 渲染本地用量报表或 JSON 导出。
func UsageCommand(options UsageCommandOptions) error {
	if options.JSON {
		days := 30
		if parsed, ok := parsePositiveInt(options.Days); ok {
			days = parsed
		}
		if days > 371 {
			days = 371
		}
		summary := coreusage.ReadUsageSummary(coreusage.ReadUsageSummaryOptions{WindowDays: &days})
		encoded, err := json.MarshalIndent(cliusage.BuildUsageExport(summary), "", "  ")
		if err != nil {
			return err
		}
		_, _ = fmt.Fprint(os.Stdout, string(encoded)+"\n")
		return nil
	}
	summary := coreusage.ReadUsageSummary(coreusage.ReadUsageSummaryOptions{})
	width := 80
	if parsed, ok := parsePositiveInt(options.Width); ok {
		width = parsed
	} else if columns := terminalColumns(); columns > 0 {
		width = columns
	}
	lines := cliusage.RenderUsageReport(summary, cliusage.UsageReportOptions{
		Width:     width,
		LedgerDir: coreusage.UsageLedgerDir(),
	})
	_, _ = fmt.Fprint(os.Stdout, strings.Join(lines, "\n")+"\n")
	return nil
}
