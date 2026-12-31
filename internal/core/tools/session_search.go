// 文件用途：SessionSearch 工具：在本地会话历史的全文索引里检索过去的对话。
package tools

import (
	"fmt"
	"math"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// SessionSearchFunc 由会话包注入检索实现（会话包已依赖 tools，不能反向导入）。
var SessionSearchFunc func(query string, limit int) (string, error)

// SessionSearchTool 是 SessionSearch 工具定义。
var SessionSearchTool = &Tool{
	Name:        "SessionSearch",
	DisplayName: "Session Search",
	Description: "Search the text of past local chat sessions (user messages, assistant replies and tool output). Returns matching messages with their session id, title, role and a short snippet. Use it to recall earlier conversations or find what was tried before.",
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"query"},
		Properties: map[string]ParameterSchema{
			"query": {
				Type:        "string",
				Description: "Words or phrase to look for in past session messages",
			},
			"n": {
				Type:        "number",
				Description: "Maximum number of matches to return (default 8)",
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySignal,
	Preprocess: func(args map[string]any) (PreprocessToolCallResult, error) {
		query := strings.TrimSpace(fmt.Sprint(valueOrEmpty(args["query"])))
		if query == "" {
			return PreprocessToolCallResult{}, util.NewTntError(util.TntErrorReasonUnspecified, "query is required")
		}
		shown := query
		if runes := []rune(query); len(runes) > 50 {
			shown = string(runes[:50]) + "..."
		}
		return PreprocessToolCallResult{
			Args:    args,
			Preview: []ToolCallPreview{{Type: "text", Content: fmt.Sprintf(`Will search past sessions for: "%s"`, shown)}},
		}, nil
	},
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		if runCtx != nil {
			if err := ThrowIfAborted(runCtx.Signal); err != nil {
				return nil, err
			}
		}
		query := strings.TrimSpace(fmt.Sprint(valueOrEmpty(args["query"])))
		if query == "" {
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, "query is required")
		}
		limit := 8
		if requested, ok := asFloat(args["n"]); ok && !math.IsNaN(requested) && !math.IsInf(requested, 0) && requested > 0 {
			limit = int(math.Floor(requested))
		}
		if SessionSearchFunc == nil {
			return formatToolError(
				"session search is unavailable",
				"no local session search backend is registered in this build",
				"start the session from the CLI or the TUI so the session store is wired",
			), nil
		}
		output, err := SessionSearchFunc(query, limit)
		if err != nil {
			return formatToolError(
				fmt.Sprintf("searching past sessions for %q failed", query),
				err.Error(),
				"check that the session state directory is readable, or retry with a simpler query",
			), nil
		}
		return output, nil
	},
}
