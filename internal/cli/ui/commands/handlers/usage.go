// /usage 处理器：输出本地账本跨会话用量，再附上当前会话的消费与上下文占用，
// 一个命令回答"我用过什么"和"我正在用什么"；宽度取自终端让热力图利用空间。
//
// 来源：extensions/cli/src/ui/commands/handlers/usage.ts
package handlers

import (
	"os"
	"strings"

	"golang.org/x/term"

	cliusage "github.com/linanwanttodo/TNT/internal/cli/usage"
	coreusage "github.com/linanwanttodo/TNT/internal/core/usage"
)

func usageTerminalColumns() int {
	width, _, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil || width <= 0 {
		return 0
	}
	return width
}

// HandleUsage 渲染用量报告并打开用量屏。
func HandleUsage() SlashCommandResult {
	summary := coreusage.ReadUsageSummary(coreusage.ReadUsageSummaryOptions{})
	width := usageTerminalColumns()
	if width <= 0 {
		width = 80
	}
	lines := cliusage.RenderUsageReport(summary, cliusage.UsageReportOptions{
		Width:     width,
		LedgerDir: coreusage.UsageLedgerDir(),
	})

	// 会话区段尽力而为：没有模型或会话时（headless、测试、首次运行）/usage 仍要列出账本。
	cost := HandleCost()
	if strings.TrimSpace(cost.Output) != "" {
		lines = append(lines, "", cost.Output)
	}
	contextResult := HandleContext([]string{})
	if strings.TrimSpace(contextResult.Output) != "" {
		lines = append(lines, "", contextResult.Output)
	}

	return SlashCommandResult{Output: strings.Join(lines, "\n"), OpenUsageScreen: true}
}
