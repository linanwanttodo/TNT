// 自动补全预过滤：配置禁用、配置文件本身、disableInFiles/.tntignore 与未命名空文件不触发补全。
// 来源：core/autocomplete/prefiltering/index.ts
package prefiltering

import (
	"context"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/indexing"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

func isDisabledForFile(ctx context.Context, currentFilepath string, disableInFiles []string, ide core.IDE) (bool, error) {
	if disableInFiles != nil {
		// ignore 匹配需要相对路径
		workspaceDirs, err := ide.GetWorkspaceDirs(ctx)
		if err != nil {
			return false, err
		}
		result, err := coreutil.FindURIInDirs(currentFilepath, workspaceDirs)
		if err != nil {
			return false, err
		}
		pattern := indexing.NewIgnore(disableInFiles...)
		if pattern.Ignores(result.RelativePathOrBasename) {
			return true, nil
		}
	}
	return false, nil
}

func shouldLanguageSpecificPrefilter(helper *autocompleteutil.HelperVars) bool {
	line := ""
	if helper.Pos.Line >= 0 && helper.Pos.Line < len(helper.FileLines) {
		line = helper.FileLines[helper.Pos.Line]
	}
	for _, endOfLine := range helper.Lang.EndOfLine {
		if strings.HasSuffix(line, endOfLine) && helper.Pos.Character >= len(line) {
			return true
		}
	}
	return false
}

// ShouldPrefilter 返回是否应跳过本次自动补全。
func ShouldPrefilter(ctx context.Context, helper *autocompleteutil.HelperVars, ide core.IDE) (bool, error) {
	// 允许从 config.json 禁用自动补全
	if helper.Options.Disable {
		return true, nil
	}

	// 是否位于 tnt 的 config.json 中
	if helper.Filepath == coreutil.GetConfigJsonPath() {
		return true, nil
	}

	// 自动补全是否对该文件禁用
	disableInFiles := make([]string, 0, len(helper.Options.DisableInFiles)+2)
	disableInFiles = append(disableInFiles, helper.Options.DisableInFiles...)
	disableInFiles = append(disableInFiles, "*.prompt")
	disableInFiles = append(disableInFiles, indexing.GetGlobalTntIgArray()...)
	workspaceIgnores, err := indexing.GetWorkspaceTntIgArray(ctx, ide)
	if err != nil {
		return false, err
	}
	disableInFiles = append(disableInFiles, workspaceIgnores...)
	disabled, err := isDisabledForFile(ctx, helper.Filepath, disableInFiles, ide)
	if err != nil {
		return false, err
	}
	if disabled {
		return true, nil
	}

	// 未命名文件且无内容时没有可补全的信息
	if strings.Contains(helper.Filepath, "Untitled") && strings.TrimSpace(helper.FileContents) == "" {
		return true, nil
	}

	// if helper.Options.Transform != nil && *helper.Options.Transform && shouldLanguageSpecificPrefilter(helper) {
	// 	return true, nil
	// }

	return false, nil
}
