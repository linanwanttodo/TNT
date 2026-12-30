// 工具输出预览：折叠/展开时的可见行、隐藏计数、已落盘输出路径与省略提示。
//
// 来源：extensions/cli/src/ui/components/toolOutputPreview.ts
package components

import (
	"os"
	"regexp"
	"strings"
	"unicode"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// DEFAULT_EXPANDED_OUTPUT_LINES 是展开输出默认最多显示的行数。
const DEFAULT_EXPANDED_OUTPUT_LINES = 30

// COLLAPSED_ERROR_TAIL_LINES 是折叠失败结果保留的尾部行数。
const COLLAPSED_ERROR_TAIL_LINES = 3

// ExpandedOutputLineLimit 读取 TNT_TOOL_OUTPUT_MAX_LINES，未设置时用默认上限。
func ExpandedOutputLineLimit() int {
	return coreutil.ParseEnvNumber(os.Getenv("TNT_TOOL_OUTPUT_MAX_LINES"), DEFAULT_EXPANDED_OUTPUT_LINES)
}

// OutputPreview 是工具结果的可见行与上下隐藏计数。
type OutputPreview struct {
	Lines       []string
	HiddenAbove int
	HiddenBelow int
}

// OutputPreviewOptions 是 PlanOutput 的选项。
type OutputPreviewOptions struct {
	Expanded bool
	KeepTail bool
	MaxLines *int
}

func countPreviewLines(text string) int {
	return strings.Count(text, "\n") + 1
}

// PlanOutput 计算工具结果在帧里贡献的行。
func PlanOutput(output string, options OutputPreviewOptions) OutputPreview {
	trimmed := strings.TrimRightFunc(output, unicode.IsSpace)
	if trimmed == "" {
		return OutputPreview{Lines: []string{}}
	}
	total := countPreviewLines(trimmed)
	split := strings.Split(trimmed, "\n")

	if options.Expanded {
		limit := ExpandedOutputLineLimit()
		if options.MaxLines != nil {
			limit = *options.MaxLines
		}
		if limit < 1 {
			limit = 1
		}
		if total <= limit {
			return OutputPreview{Lines: split}
		}
		return OutputPreview{
			Lines:       split[:limit],
			HiddenBelow: total - limit,
		}
	}

	if options.KeepTail {
		if total > COLLAPSED_ERROR_TAIL_LINES {
			return OutputPreview{
				Lines:       split[len(split)-COLLAPSED_ERROR_TAIL_LINES:],
				HiddenAbove: total - COLLAPSED_ERROR_TAIL_LINES,
			}
		}
		return OutputPreview{Lines: split}
	}

	return OutputPreview{Lines: []string{}, HiddenAbove: total}
}

var savedOutputMarkerRe = regexp.MustCompile(`\[Output truncated:[^\n]*? saved to (.+?) - Read or Search that file`)

// SavedToolOutputPath 从截断提示里读出已落盘文件路径；没有提示时 ok 为 false。
func SavedToolOutputPath(output string) (string, bool) {
	match := savedOutputMarkerRe.FindStringSubmatch(output)
	if len(match) < 2 {
		return "", false
	}
	path := strings.TrimSpace(match[1])
	if path == "" {
		return "", false
	}
	return path, true
}

// OmittedOutputHint 生成替代被隐藏行的提示行。
func OmittedOutputHint(hiddenBelow int, savedPath string, terminal bool) string {
	lineLabel := i18n.T("diff.lines", nil)
	if hiddenBelow == 1 {
		lineLabel = i18n.T("diff.line", nil)
	}
	omitted := i18n.T("diff.moreLinesOmitted", map[string]any{
		"count": hiddenBelow,
		"line":  lineLabel,
	})
	if savedPath != "" {
		return i18n.T("diff.moreLinesSaved", map[string]any{"omitted": omitted, "path": savedPath})
	}
	if !terminal {
		return i18n.T("diff.moreLinesRunning", map[string]any{"omitted": omitted})
	}
	return i18n.T("diff.moreLinesTerminal", map[string]any{"omitted": omitted})
}
