// 命令辅助：RangeInFileWithContents 与 ContextItemWithId 互转。
//
// 来源：core/commands/util.ts
package commands

import (
	"strconv"
	"strings"

	"github.com/google/uuid"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// workspacePaths 对应 TS 的 window.workspacePaths（未设置为空列表）。
// shortcut: 宿主工作区路径注册点尚未落盘，先由 SetWorkspacePaths 注入。
var workspacePaths []string

// SetWorkspacePaths 设置用于相对路径解析的工作区目录列表。
func SetWorkspacePaths(paths []string) {
	workspacePaths = paths
}

// RifWithContentsToContextItem 把带内容的代码范围转为上下文条目。
func RifWithContentsToContextItem(rif core.RangeInFileWithContents) core.ContextItemWithID {
	basename := util.GetURIPathBasename(rif.Filepath)
	found, err := util.FindURIInDirs(rif.Filepath, workspacePaths)
	relativePathOrBasename := basename
	if err == nil {
		relativePathOrBasename = found.RelativePathOrBasename
	}
	rangeStr := "(" + strconv.Itoa(rif.Range.Start.Line+1) + "-" + strconv.Itoa(rif.Range.End.Line+1) + ")"

	return core.ContextItemWithID{
		ContextItem: core.ContextItem{
			Content:     rif.Contents,
			Name:        basename + " " + rangeStr,
			Description: relativePathOrBasename + " " + rangeStr,
			URI: &core.ContextItemUri{
				Type:  "file",
				Value: rif.Filepath,
			},
		},
		ID: core.ContextItemID{
			ProviderTitle: "code",
			ItemID:        uuid.NewString(),
		},
	}
}

// CtxItemToRifWithContents 把上下文条目还原为带内容的代码范围。
// 名字里的 `(start-end)` 被解析成行号；解析失败时行号为 0（TS 的 parseInt
// 返回 NaN，Go 的 int 类型无法承载 NaN，按无效值 0 处理）。
func CtxItemToRifWithContents(item core.ContextItemWithID, linesOffByOne bool) core.RangeInFileWithContents {
	startLine := 0
	endLine := 0
	adjustLines := 0
	if linesOffByOne {
		adjustLines = 1
	}

	nameSplit := strings.Split(item.Name, "(")
	if len(nameSplit) > 1 {
		lineText := strings.Split(nameSplit[1], ")")[0]
		lines := strings.Split(lineText, "-")
		startLine = parseIntOrZero(lines[0])
		if startLine == 0 {
			adjustLines = 0 // 防止行号变负
		}
		startLine -= adjustLines
		endLine = parseIntOrZero(lines[1]) - adjustLines
	}

	filepath := ""
	if item.URI != nil {
		filepath = item.URI.Value
	}

	return core.RangeInFileWithContents{
		Filepath: filepath,
		Range: core.Range{
			Start: core.Position{Line: startLine, Character: 0},
			End:   core.Position{Line: endLine, Character: 0},
		},
		Contents: item.Content,
	}
}

func parseIntOrZero(value string) int {
	// JS Number.parseInt 读取开头的合法数字部分，忽略其后字符。
	trimmed := strings.TrimSpace(value)
	end := 0
	if end < len(trimmed) && (trimmed[end] == '-' || trimmed[end] == '+') {
		end++
	}
	for end < len(trimmed) && trimmed[end] >= '0' && trimmed[end] <= '9' {
		end++
	}
	if end == 0 || (end == 1 && (trimmed[0] == '-' || trimmed[0] == '+')) {
		return 0
	}
	parsed, err := strconv.Atoi(trimmed[:end])
	if err != nil {
		return 0
	}
	return parsed
}
