// `tnt serve` 的启动横幅：端点列表是整块翻译（列对齐），而不是七个 key。
//
// 来源：extensions/cli/src/commands/serve.help.ts
package commands

import "github.com/linanwanttodo/TNT/internal/core/i18n"

// RenderServerStartupHelp 生成启动横幅的逐行文本。
func RenderServerStartupHelp(port int, timeoutSeconds int, tokenGateActive bool, sessionID string) []string {
	lines := []string{i18n.T("serve.started", map[string]any{"port": port})}
	if sessionID != "" {
		lines = append(lines, i18n.T("serve.session", map[string]any{"id": sessionID}))
	}
	lines = append(lines, i18n.T("serve.endpoints", nil))
	lines = append(lines, splitLines(i18n.T("serve.endpointList", nil))...)
	if timeoutSeconds > 0 {
		lines = append(lines, i18n.T("serve.inactivity", map[string]any{"seconds": timeoutSeconds}))
	} else {
		lines = append(lines, i18n.T("serve.inactivityDisabled", nil))
	}
	if tokenGateActive {
		lines = append(lines, i18n.T("serve.tokenGateActive", nil))
	}
	return lines
}

func splitLines(text string) []string {
	lines := make([]string, 0)
	start := 0
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			lines = append(lines, text[start:i])
			start = i + 1
		}
	}
	lines = append(lines, text[start:])
	return lines
}
