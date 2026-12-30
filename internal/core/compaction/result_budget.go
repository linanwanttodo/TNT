// 单个工具结果可占用上下文窗口的预算：按结果类别（读/命令/搜索/图像/其它）分配比例，
// 可用 RESULT_BUDGET_<CLASS> 环境变量覆盖（钳制在 0.01-0.5）。
//
// 来源：core/compaction/resultBudget.ts
package compaction

import (
	"math"
	"os"
	"strconv"
	"strings"
	"sync"

	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// ResultClass 是工具结果的类别。
type ResultClass string

const (
	ResultClassRead    ResultClass = "read"
	ResultClassCommand ResultClass = "command"
	ResultClassSearch  ResultClass = "search"
	ResultClassImage   ResultClass = "image"
	ResultClassOther   ResultClass = "other"
)

var defaultResultRatios = map[ResultClass]float64{
	ResultClassRead:    0.2,
	ResultClassCommand: 0.12,
	ResultClassSearch:  0.1,
	ResultClassImage:   0.05,
	ResultClassOther:   0.08,
}

const (
	minResultRatio = 0.01
	maxResultRatio = 0.5
)

// ClassifyResult 按工具名把结果归类。
func ClassifyResult(toolName string) ResultClass {
	switch toolName {
	case "Read", "NotebookEdit":
		return ResultClassRead
	case "Bash", "CheckBackgroundJob":
		return ResultClassCommand
	case "Search", "CodebaseSearch", "Glob", "List", "AstSearch", "ToolSearch":
		return ResultClassSearch
	case "Browser", "Computer", "ViewDiff":
		return ResultClassImage
	}
	return ResultClassOther
}

var (
	warnedLegacyMu  sync.Mutex
	warnedLegacyEnv = map[string]bool{}
)

func envLookup(env map[string]string, key string) (string, bool) {
	if env != nil {
		value, ok := env[key]
		return value, ok
	}
	return os.LookupEnv(key)
}

func ratioFromEnv(resultClass ResultClass, env map[string]string) float64 {
	key := "RESULT_BUDGET_" + strings.ToUpper(string(resultClass))
	legacyKey := "TNT_" + key
	raw, hasRaw := envLookup(env, key)
	if !hasRaw || strings.TrimSpace(raw) == "" {
		if legacy, hasLegacy := envLookup(env, legacyKey); hasLegacy {
			raw = legacy
			hasRaw = true
			warnedLegacyMu.Lock()
			if !warnedLegacyEnv[legacyKey] {
				warnedLegacyEnv[legacyKey] = true
				coreutil.SessionLog.Warn(legacyKey + " is deprecated; rename it to " + key + " (still honoured for now)")
			}
			warnedLegacyMu.Unlock()
		}
	}
	if !hasRaw || strings.TrimSpace(raw) == "" {
		return defaultResultRatios[resultClass]
	}
	parsed, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return defaultResultRatios[resultClass]
	}
	return math.Min(maxResultRatio, math.Max(minResultRatio, parsed))
}

// ResultBudgetRatio 返回某结果类别的窗口占比。
func ResultBudgetRatio(resultClass ResultClass, env map[string]string) float64 {
	return ratioFromEnv(resultClass, env)
}

// ResultBudget 返回该类结果在给定窗口中可占用的 token 数。
func ResultBudget(resultClass ResultClass, contextWindow float64, env map[string]string) int {
	if math.IsNaN(contextWindow) || math.IsInf(contextWindow, 0) || contextWindow <= 0 {
		return 0
	}
	return max(1, int(math.Floor(contextWindow*ratioFromEnv(resultClass, env))))
}

// ResultBudgetForTool 按工具名返回结果预算。
func ResultBudgetForTool(toolName string, contextWindow float64, env map[string]string) int {
	return ResultBudget(ClassifyResult(toolName), contextWindow, env)
}
