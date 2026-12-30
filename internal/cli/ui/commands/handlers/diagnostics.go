// /diagnostics 处理器：报告插件声明的语言服务器对某个文件的诊断。
// 服务器按需启动；没有插件声明时直接说明，而不是看起来像失败。
//
// 来源：extensions/cli/src/ui/commands/handlers/diagnostics.ts
package handlers

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/lsp"
)

var diagnosticSeverityKeys = []string{
	"diagnostics.severity.error",
	"diagnostics.severity.warning",
	"diagnostics.severity.info",
	"diagnostics.severity.hint",
}

func severityLabel(severity *int) string {
	index := 1
	if severity != nil {
		index = *severity
	}
	keyIndex := index - 1
	if keyIndex < 0 || keyIndex >= len(diagnosticSeverityKeys) {
		keyIndex = 0
	}
	return i18n.T(diagnosticSeverityKeys[keyIndex], nil)
}

// HandleDiagnostics 处理 /diagnostics <file>。
func HandleDiagnostics(args []string) SlashCommandResult {
	target := strings.TrimSpace(strings.Join(args, " "))
	if target == "" {
		return SlashCommandResult{Output: i18n.T("diagnostics.usage", nil)}
	}
	absolute, err := filepath.Abs(target)
	if err != nil {
		absolute = target
	}
	if _, err := os.Stat(absolute); err != nil {
		return SlashCommandResult{Output: i18n.T("diagnostics.missing", map[string]any{"path": target})}
	}

	cwd, _ := os.Getwd()
	manager := lsp.GetLspManager("")
	running, err := manager.EnsureStarted(cwd, absolute)
	if err != nil {
		running = 0
	}
	if running == 0 {
		return SlashCommandResult{Output: i18n.T("diagnostics.noServers", nil)}
	}

	diagnostics, err := manager.CollectDiagnostics(absolute)
	if err != nil {
		diagnostics = nil
	}
	if len(diagnostics) == 0 {
		return SlashCommandResult{Output: i18n.T("diagnostics.clean", map[string]any{"path": target})}
	}

	lines := []string{i18n.T("diagnostics.header", map[string]any{
		"count": len(diagnostics),
		"path":  target,
	})}
	for _, diagnostic := range diagnostics {
		where := ""
		if line, character, ok := diagnosticStart(diagnostic.Range); ok {
			where = ":" + strconv.Itoa(line+1) + ":" + strconv.Itoa(character+1)
		}
		lines = append(lines, "  "+severityLabel(diagnostic.Severity)+where+" "+diagnostic.Message)
	}
	return SlashCommandResult{Output: strings.Join(lines, "\n")}
}

// diagnosticStart 从 LSP 诊断的 range 对象（JSON 解出的 map）读取 0 基的行与列。
func diagnosticStart(rng any) (int, int, bool) {
	rangeMap, ok := rng.(map[string]any)
	if !ok {
		return 0, 0, false
	}
	start, ok := rangeMap["start"].(map[string]any)
	if !ok {
		return 0, 0, false
	}
	line, ok := numericField(start["line"])
	if !ok {
		return 0, 0, false
	}
	character, _ := numericField(start["character"])
	return line, character, true
}

func numericField(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		return int(typed), true
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil {
			return 0, false
		}
		return int(parsed), true
	default:
		return 0, false
	}
}
