// 文件用途：Definition 工具（向语言服务器查询符号声明或实现位置）；
// 同时内联本包当前依赖的跨模块最小辅助函数（toolOutput/types/formatters/workspacePath/
// findSearchMatch 等），待对应子批次落盘后改为引用其导出实现。
//
// 来源：core/tools/definition.ts
package tools

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	corecontext "github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/retrieval"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const maxDefinitionLocations = 50

const noLanguageServerGuidance = "No language server is configured. Install the bundled LSP plugin with /plugins install lsp@tnt --yes, or declare a server under lspServers in a plugin manifest."

// -----------------------------------------------------------------------------
// 内联跨模块辅助（toolOutput / types / formatters / workspacePath / findSearchMatch）
// -----------------------------------------------------------------------------

// formatToolError 复用 tool_output.go 的三段式错误文案（保持本地调用简洁）。
func formatToolError(what, why, nextStep string) string {
	return FormatToolError(FormatToolErrorOptions{What: what, Why: why, NextStep: nextStep})
}

// inlineToolResultMaxChars 复用 tool_output.go 的内联上限。
func inlineToolResultMaxChars() int {
	return InlineToolResultMaxChars()
}

// formatToolArgument 复用 formatters.go 的展示格式。
func formatToolArgument(value any) string {
	return FormatToolArgument(value)
}

// workspaceRoot 返回当前工作区根目录。
func workspaceRoot() string {
	return permissions.WorkspaceRoot()
}

// isWithinWorkspace 判断路径是否位于工作区内。
func isWithinWorkspace(filePath any, root string) bool {
	if root == "" {
		root = workspaceRoot()
	}
	return permissions.IsWithinWorkspace(filePath, root)
}

// resolveWithinWorkspace 把路径解析到工作区根下；越界返回 nil。
func resolveWithinWorkspace(filePath string) *string {
	return permissions.ResolveWithinWorkspace(filePath)
}

// throwIfFileIsSecurityConcern 拒绝读取/编辑敏感文件。
func throwIfFileIsSecurityConcern(filePath string) error {
	if !corecontext.IsSecurityConcern(filePath) {
		return nil
	}
	return util.NewTntError(
		util.TntErrorReasonFileIsSecurityConcern,
		fmt.Sprintf("Reading or Editing %s is not allowed because it is a security concern. Do not attempt to read or edit this file in any way.", filePath),
	)
}

// 与其它子批次（fileState / retrieval.writeRefresh / session.checkpoints）的钩子；
// 落盘后改为调用对应导出函数。
var (
	markFileAsSeenHook      func(path string)
	scheduleFileRefreshHook func(path string)
	snapshotBeforeWriteHook func(path string)
)

func markFileAsSeen(path string) {
	if markFileAsSeenHook != nil {
		markFileAsSeenHook(path)
		return
	}
	MarkFileAsSeen(path)
}

func scheduleFileRefresh(path string) {
	if scheduleFileRefreshHook != nil {
		scheduleFileRefreshHook(path)
		return
	}
	retrieval.ScheduleFileRefresh(context.Background(), path)
}

func snapshotBeforeWrite(path string) {
	if snapshotBeforeWriteHook != nil {
		snapshotBeforeWriteHook(path)
	}
}

// describeLspURI 复用 lsp_locations.go 的 URI 展示路径。
func describeLspURI(uri string) string {
	return DescribeLSPURI(uri)
}

// describeSearchFailure 在 "oldString 未找到" 错误里给出最相近的行。
func describeSearchFailure(fileContent, oldString string) string {
	lines := strings.Split(fileContent, "\n")
	firstLine := ""
	for _, line := range strings.Split(oldString, "\n") {
		if strings.TrimSpace(line) != "" {
			firstLine = line
			break
		}
	}
	anchor := strings.TrimSpace(firstLine)
	quoted := anchor
	if len([]rune(quoted)) > 120 {
		quoted = string([]rune(quoted)[:120]) + "..."
	}
	bestLine := -1
	bestScore := 0.0
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		score := jaroWinklerSimilarity(anchor, trimmed)
		if score > bestScore {
			bestScore = score
			bestLine = i
		}
	}
	if bestLine == -1 || bestScore < 0.5 {
		return fmt.Sprintf("Searched for the line %q, and nothing in the file's %d lines is close to it. Read the file again and copy the exact text.", quoted, len(lines))
	}
	from := bestLine - 2
	if from < 0 {
		from = 0
	}
	to := bestLine + 2
	if to > len(lines)-1 {
		to = len(lines) - 1
	}
	snippets := make([]string, 0, to-from+1)
	for i := from; i <= to; i++ {
		shown := lines[i]
		if len([]rune(shown)) > 160 {
			shown = string([]rune(shown)[:160]) + "..."
		}
		snippets = append(snippets, fmt.Sprintf("%4d| %s", i+1, shown))
	}
	return fmt.Sprintf("Searched for the line %q. The closest line is %d%% similar, at line %d:\n%s\nRead the file again and copy the exact text, including its indentation.",
		quoted, int(math.Round(bestScore*100)), bestLine+1, strings.Join(snippets, "\n"))
}

func jaroSimilarity(s1, s2 string) float64 {
	if s1 == s2 {
		return 1.0
	}
	r1 := []rune(s1)
	r2 := []rune(s2)
	if len(r1) == 0 || len(r2) == 0 {
		return 0.0
	}
	matchDistance := int(math.Floor(float64(max(len(r1), len(r2)))/2)) - 1
	if matchDistance < 0 {
		return 0.0
	}
	s1Matches := make([]bool, len(r1))
	s2Matches := make([]bool, len(r2))
	matches := 0
	transpositions := 0
	for i := 0; i < len(r1); i++ {
		start := i - matchDistance
		if start < 0 {
			start = 0
		}
		end := i + matchDistance + 1
		if end > len(r2) {
			end = len(r2)
		}
		for j := start; j < end; j++ {
			if s2Matches[j] || r1[i] != r2[j] {
				continue
			}
			s1Matches[i] = true
			s2Matches[j] = true
			matches++
			break
		}
	}
	if matches == 0 {
		return 0.0
	}
	k := 0
	for i := 0; i < len(r1); i++ {
		if !s1Matches[i] {
			continue
		}
		for !s2Matches[k] {
			k++
		}
		if r1[i] != r2[k] {
			transpositions++
		}
		k++
	}
	return (float64(matches)/float64(len(r1)) +
		float64(matches)/float64(len(r2)) +
		(float64(matches)-float64(transpositions)/2)/float64(matches)) / 3.0
}

func jaroWinklerSimilarity(s1, s2 string) float64 {
	jaro := jaroSimilarity(s1, s2)
	if jaro < 0.7 {
		return jaro
	}
	r1 := []rune(s1)
	r2 := []rune(s2)
	prefixLength := 0
	maxPrefix := min(4, min(len(r1), len(r2)))
	for i := 0; i < maxPrefix; i++ {
		if r1[i] == r2[i] {
			prefixLength++
		} else {
			break
		}
	}
	return jaro + float64(prefixLength)*0.1*(1-jaro)
}

// -----------------------------------------------------------------------------
// LSP 管理器最小接口（core/lsp 尚未落盘；由调用方通过 lspManagerHook 注入）
// -----------------------------------------------------------------------------

type lspPosition struct {
	Line      int
	Character int
}

type lspRange struct {
	Start *lspPosition
}

type lspLocation struct {
	URI   string
	Range *lspRange
}

type lspCallSite struct {
	Name      string
	URI       string
	Line      *int
	Character *int
}

type lspCallHierarchy struct {
	Symbol    string
	Direction string
	Sites     []lspCallSite
}

type lspCompletionItem struct {
	Label  string
	Kind   *int
	Detail string
}

type lspManagerPort interface {
	EnsureStarted(root, file string) (int, error)
	DefinitionAt(file string, line, character int, kind string) ([]lspLocation, error)
	CallHierarchyAt(file string, line, character int, direction string) (*lspCallHierarchy, error)
	CompletionAt(file string, line, character int) ([]lspCompletionItem, error)
}

var lspManagerHook func() lspManagerPort

func getLspManager() lspManagerPort {
	if lspManagerHook != nil {
		return lspManagerHook()
	}
	return nil
}

// -----------------------------------------------------------------------------
// 参数解析辅助
// -----------------------------------------------------------------------------

func asInt(value any) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || math.Trunc(v) != v {
			return 0, false
		}
		return int(v), true
	case jsonNumber:
		parsed, err := strconv.ParseInt(string(v), 10, 64)
		if err != nil {
			f, ferr := strconv.ParseFloat(string(v), 64)
			if ferr != nil || math.Trunc(f) != f {
				return 0, false
			}
			return int(f), true
		}
		return int(parsed), true
	}
	return 0, false
}

type jsonNumber string

// -----------------------------------------------------------------------------
// Definition 工具
// -----------------------------------------------------------------------------

// DefinitionTool 是 Definition 工具定义。
var DefinitionTool = &Tool{
	Name:        "Definition",
	DisplayName: "Definition",
	Description: `Ask the project's language servers where the symbol at a position is defined, or which implementations exist.
Use it after reading a call site when FindSymbol's name search is too broad. Positions are counted from 1, as they appear in an editor.
Returns nothing when the project has no language server configured.`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"file_path", "line", "character", "kind"},
		Properties: map[string]ParameterSchema{
			"file_path": {
				Type:        "string",
				Description: "Path to the file, absolute or relative to the project",
			},
			"line":      {Type: "number", Description: "Line number, counting from 1"},
			"character": {Type: "number", Description: "Column number, counting from 1"},
			"kind": {
				Type:        "string",
				Enum:        []string{"definition", "implementation"},
				Description: `"definition" for the declaration, "implementation" for implementations`,
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		kind, _ := args["kind"].(string)
		if kind != "definition" && kind != "implementation" {
			return formatToolError(
				`Definition kind must be "definition" or "implementation".`,
				"kind selects the declaration site or the implementations",
				`pass kind as "definition" or "implementation"`,
			), nil
		}
		filePath, _ := args["file_path"].(string)
		if strings.TrimSpace(filePath) == "" {
			return formatToolError(
				"Definition needs a file_path argument.",
				"the symbol is looked up from one file and position",
				"pass file_path as a string relative to the workspace root",
			), nil
		}
		line, lineOK := asInt(args["line"])
		character, characterOK := asInt(args["character"])
		if !lineOK || !characterOK || line < 1 || character < 1 {
			return formatToolError(
				"Definition needs a line and a character, both counting from 1.",
				"the symbol is looked up at one position",
				"pass line and character as whole numbers starting at 1",
			), nil
		}
		root := workspaceRoot()
		absolute := filepath.Join(root, filePath)
		if filepath.IsAbs(filePath) {
			absolute = filePath
		}
		if _, err := os.Stat(absolute); err != nil {
			return formatToolError(
				"No such file: "+filePath,
				"there is no file at that path to look up a definition",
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
		locations, err := manager.DefinitionAt(absolute, line, character, kind)
		if err != nil {
			return formatToolError(
				"The language server did not answer the request.",
				err.Error(),
				"retry once, or use FindSymbol instead",
			), nil
		}
		if len(locations) == 0 {
			return fmt.Sprintf("No %s found at %s:%d:%d. The language server may not index this project yet.", kind, filePath, line, character), nil
		}
		shown := locations
		if len(shown) > maxDefinitionLocations {
			shown = shown[:maxDefinitionLocations]
		}
		lines := make([]string, 0, len(shown))
		for _, location := range shown {
			if location.Range == nil || location.Range.Start == nil {
				lines = append(lines, describeLspURI(location.URI))
				continue
			}
			start := location.Range.Start
			lines = append(lines, fmt.Sprintf("%s:%d:%d", describeLspURI(location.URI), start.Line+1, start.Character+1))
		}
		cut := ""
		if len(locations) > len(shown) {
			cut = fmt.Sprintf("\n[showing %d of %d]", len(shown), len(locations))
		}
		return fmt.Sprintf("%d %s(s) for %s:%d:%d:\n%s%s", len(locations), kind, filePath, line, character, strings.Join(lines, "\n"), cut), nil
	},
}
