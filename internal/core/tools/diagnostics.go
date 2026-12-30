// Diagnostics 工具：用项目语言服务器检查单个文件并返回诊断。
// 结果写给模型，不是终端，保持纯文本。
//
// 来源：core/tools/diagnostics.ts
package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var diagnosticSeverityNames = []string{"error", "warning", "info", "hint"}

// LSPDiagnostic 是语言服务器诊断（core/lsp/client.ts 的 LspDiagnostic 最小子集）。
type LSPDiagnostic struct {
	Range    *lspRange
	Severity *int
	Source   string
	Message  string
}

// lspDiagnosticsPort 是诊断能力的可选扩展接口（core/lsp/manager.ts 提供）。
type lspDiagnosticsPort interface {
	CollectDiagnostics(file string) ([]LSPDiagnostic, error)
}

// FormatDiagnostic 把一条诊断格式化给模型：file:line:column severity source。
func FormatDiagnostic(filePath string, diagnostic LSPDiagnostic) string {
	where := "?"
	if diagnostic.Range != nil && diagnostic.Range.Start != nil {
		start := diagnostic.Range.Start
		where = fmt.Sprintf("%d:%d", start.Line+1, start.Character+1)
	}
	severityIndex := 0
	if diagnostic.Severity != nil {
		severityIndex = *diagnostic.Severity - 1
	}
	severity := "error"
	if severityIndex >= 0 && severityIndex < len(diagnosticSeverityNames) {
		severity = diagnosticSeverityNames[severityIndex]
	}
	source := ""
	if diagnostic.Source != "" {
		source = " [" + diagnostic.Source + "]"
	}
	return fmt.Sprintf("%s:%s %s%s: %s", filePath, where, severity, source, diagnostic.Message)
}

// DiagnosticsTool 是 Diagnostics 工具定义。
var DiagnosticsTool = &Tool{
	Name:        "Diagnostics",
	DisplayName: "Diagnostics",
	Description: `Run the project's language servers over one file and return their diagnostics.
Use it after changing code to see errors and warnings before reporting the work as done.
Returns nothing useful when the project has no language server configured.`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"file_path"},
		Properties: map[string]ParameterSchema{
			"file_path": {
				Type:        "string",
				Description: "Path to the file to check, absolute or relative to the project",
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		filePath, _ := args["file_path"].(string)
		if filePath == "" || isBlank(filePath) {
			return formatToolError(
				"Diagnostics needs a file_path argument.",
				"diagnostics are reported per file",
				"pass file_path as a string relative to the workspace root",
			), nil
		}
		root := workspaceRoot()
		absolute := resolveToolPath(root, filePath)
		if _, err := os.Stat(absolute); err != nil {
			return formatToolError(
				"No such file: "+filePath,
				"there is no file at that path to check",
				"check the path with Glob or List and pass the path it returns",
			), nil
		}

		manager := getLspManager()
		running := 0
		if manager != nil {
			started, err := manager.EnsureStarted(root, absolute)
			if err != nil {
				return formatToolError(
					"The language server could not be started.",
					err.Error(),
					"check the lspServers configuration and retry",
				), nil
			}
			running = started
		}
		if running == 0 {
			return noLanguageServerGuidance, nil
		}

		port, ok := manager.(lspDiagnosticsPort)
		if !ok {
			return noLanguageServerGuidance, nil
		}
		diagnostics, err := port.CollectDiagnostics(absolute)
		if err != nil {
			return formatToolError(
				"The language server did not answer the request.",
				err.Error(),
				"retry once, or use the language server's own command",
			), nil
		}
		if len(diagnostics) == 0 {
			return fmt.Sprintf("No diagnostics for %s.", filePath), nil
		}

		lines := make([]string, 0, len(diagnostics))
		for _, diagnostic := range diagnostics {
			lines = append(lines, FormatDiagnostic(filePath, diagnostic))
		}
		return fmt.Sprintf("%d diagnostic(s) for %s:\n%s", len(diagnostics), filePath, strings.Join(lines, "\n")), nil
	},
}

// isBlank 报告字符串是否只含空白（对应 TS 的 !value.trim()）。
func isBlank(value string) bool {
	for _, r := range value {
		if r != ' ' && r != '\t' && r != '\n' && r != '\r' && r != '\v' && r != '\f' {
			return false
		}
	}
	return true
}

// resolveToolPath 把相对路径解析到工作区根下（对应 path.resolve(root, filePath)）。
func resolveToolPath(root, filePath string) string {
	if filepath.IsAbs(filePath) {
		return filepath.Clean(filePath)
	}
	return filepath.Clean(filepath.Join(root, filePath))
}
