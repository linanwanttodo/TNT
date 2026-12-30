// ImportGraph 工具：查询持久化的文件级 import 图（某文件依赖谁、谁依赖它，支持传递边）。
// 符号解析与调用边属于 language-server 工具，这里不需要服务器即可回答模块图。
//
// 来源：core/tools/importGraph.ts
package tools

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

const maxImportGraphHits = 100

// ImportGraphHit 是 import 图的一条命中边。
type ImportGraphHit struct {
	Path  string
	Depth int
	Via   string
}

// ImportGraphService 是持久化 import 图服务（core/indexing/importGraph.ts）。
type ImportGraphService interface {
	Refresh() error
	Dependencies(filePath string, depth int) ([]ImportGraphHit, error)
	Dependents(filePath string, depth int) ([]ImportGraphHit, error)
	Unresolved(filePath string) ([]string, error)
}

// ImportGraphDeps 允许替换 import 图服务来源；默认由 12 批次 indexing/importGraph 注入。
var ImportGraphDeps = struct {
	Service func() ImportGraphService
}{
	Service: func() ImportGraphService { return nil },
}

func importGraphLabel(action string, count int) string {
	if action == "dependencies" {
		if count == 1 {
			return "dependency"
		}
		return "dependencies"
	}
	if count == 1 {
		return "dependent"
	}
	return "dependents"
}

func formatImportGraphHit(hit ImportGraphHit) string {
	if hit.Depth > 1 {
		via := ""
		if hit.Via != "" {
			via = ", via " + hit.Via
		}
		return fmt.Sprintf("%s (depth %d%s)", hit.Path, hit.Depth, via)
	}
	if hit.Via != "" {
		return fmt.Sprintf("%s (via %s)", hit.Path, hit.Via)
	}
	return hit.Path
}

// importGraphNumber 近似 JS 的 Number(value)：数字原样，字符串按数值解析，bool 转 0/1。
func importGraphNumber(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case float32:
		return float64(v), true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case bool:
		if v {
			return 1, true
		}
		return 0, true
	case string:
		trimmed := strings.TrimSpace(v)
		if trimmed == "" {
			return 0, true
		}
		parsed, err := strconv.ParseFloat(trimmed, 64)
		if err != nil {
			return math.NaN(), true
		}
		return parsed, true
	}
	return math.NaN(), true
}

// ImportGraphTool 是 ImportGraph 工具定义。
var ImportGraphTool = &Tool{
	Name:          "ImportGraph",
	DisplayName:   "Import Graph",
	Description:   importGraphDescription,
	Parameters:    importGraphParameters(),
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		action, _ := args["action"].(string)
		if action != "dependencies" && action != "dependents" {
			return formatToolError(
				`ImportGraph action must be "dependencies" or "dependents".`,
				"action selects which direction of the import graph to follow",
				`pass action as "dependencies" or "dependents"`,
			), nil
		}
		filePath, isString := args["file_path"].(string)
		if !isString || strings.TrimSpace(filePath) == "" {
			return formatToolError(
				"ImportGraph needs a file_path argument.",
				"the graph is walked from one file",
				"pass file_path as a string relative to the workspace root",
			), nil
		}
		requested := 1.0
		if rawDepth, exists := args["depth"]; exists && rawDepth != nil {
			value, ok := importGraphNumber(rawDepth)
			if !ok {
				value = math.NaN()
			}
			requested = value
		}
		if math.IsNaN(requested) || math.IsInf(requested, 0) || math.Trunc(requested) != requested || requested < 1 || requested > 5 {
			return formatToolError(
				"ImportGraph depth must be between 1 and 5.",
				"deeper walks grow the result quickly",
				"pass depth as a whole number from 1 to 5, or omit it for 1",
			), nil
		}
		depth := int(requested)

		service := ImportGraphDeps.Service()
		if service == nil {
			return formatToolError(
				"the import graph service is not available",
				"the workspace index has not been built",
				"retry after the workspace index finishes building",
			), nil
		}
		if err := service.Refresh(); err != nil {
			return formatToolError(
				"the import graph could not be refreshed",
				err.Error(),
				"check that the workspace files are readable, then retry",
			), nil
		}
		var hits []ImportGraphHit
		var err error
		if action == "dependencies" {
			hits, err = service.Dependencies(filePath, depth)
		} else {
			hits, err = service.Dependents(filePath, depth)
		}
		if err != nil {
			return formatToolError(
				"the import graph lookup failed",
				err.Error(),
				"check the file path and retry",
			), nil
		}
		external := []string{}
		if action == "dependencies" && depth == 1 {
			external, err = service.Unresolved(filePath)
			if err != nil {
				return formatToolError(
					"the import graph lookup failed",
					err.Error(),
					"check the file path and retry",
				), nil
			}
		}

		if len(hits) == 0 && len(external) == 0 {
			return fmt.Sprintf("No %s recorded for %s.", importGraphLabel(action, 0), filePath), nil
		}

		label := importGraphLabel(action, len(hits))
		shown := hits
		if len(shown) > maxImportGraphHits {
			shown = shown[:maxImportGraphHits]
		}
		lines := make([]string, 0, len(shown))
		for _, hit := range shown {
			lines = append(lines, formatImportGraphHit(hit))
		}
		cut := ""
		if len(hits) > len(shown) {
			cut = fmt.Sprintf("\n[showing %d of %d; use a shallower depth]", len(shown), len(hits))
		}
		externalLine := ""
		if len(external) > 0 {
			externalLine = "\nExternal: " + strings.Join(external, ", ")
		}
		return fmt.Sprintf("%d %s of %s:\n%s%s%s", len(hits), label, filePath, strings.Join(lines, "\n"), externalLine, cut), nil
	},
}

const importGraphDescription = `Read the workspace's persisted import graph.
dependencies lists the workspace files a file imports; dependents lists the files that import it. depth (1-5) follows resolved edges transitively. External package specifiers are reported separately.
The graph is built from line-anchored import declarations and refreshed from changed file contents on each call; it does not resolve symbols or calls.`

func importGraphParameters() ToolParametersSchema {
	return ToolParametersSchema{
		Type:     "object",
		Required: []string{"action", "file_path"},
		Properties: map[string]ParameterSchema{
			"action": {
				Type:        "string",
				Enum:        []string{"dependencies", "dependents"},
				Description: "dependencies or dependents",
			},
			"file_path": {
				Type:        "string",
				Description: "Path to the file, absolute or relative to the project",
			},
			"depth": {
				Type:        "number",
				Description: "How many resolved edges to follow, 1 to 5; default 1",
			},
		},
	}
}
