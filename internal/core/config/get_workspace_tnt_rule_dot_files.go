// 读取工作区根目录下的 .tntrules 系统提示词点文件。
// 来源：core/config/getWorkspaceTntRuleDotFiles.ts
package config

import (
	"context"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
)

// SystemPromptDotFile 是工作区根目录的系统提示词点文件名。
const SystemPromptDotFile = ".tntrules"

// GetWorkspaceTntRuleDotFiles 读取每个工作区里的 .tntrules 并转成规则。
// 单个工作区失败不中断其它工作区，只记录一条非致命错误。
func GetWorkspaceTntRuleDotFiles(ctx context.Context, ide core.IDE) ([]core.RuleWithSource, []ConfigValidationError) {
	dirs, err := ide.GetWorkspaceDirs(ctx)
	if err != nil {
		return []core.RuleWithSource{}, []ConfigValidationError{{
			Fatal:   false,
			Message: fmt.Sprintf("Failed to load system prompt dot file from workspace %s: %v", "", err),
		}}
	}
	errors := []ConfigValidationError{}
	rules := []core.RuleWithSource{}
	for _, dir := range dirs {
		dotFile := joinPathsToUri(dir, SystemPromptDotFile)
		exists, err := ide.FileExists(ctx, dotFile)
		if err == nil && exists {
			content, readErr := ide.ReadFile(ctx, dotFile)
			if readErr == nil {
				rules = append(rules, core.RuleWithSource{
					Rule: content,
					RuleMetadata: core.RuleMetadata{
						SourceFile: dotFile,
						Source:     ".tntrules",
					},
				})
				continue
			}
			err = readErr
		}
		if err != nil {
			errors = append(errors, ConfigValidationError{
				Fatal:   false,
				Message: fmt.Sprintf("Failed to load system prompt dot file from workspace %s: %v", dir, err),
			})
		}
	}
	return rules, errors
}
