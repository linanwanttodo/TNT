// 查找替换文件路径校验：确认 filepath 是字符串且在工作区内存在。
//
// 来源：core/edit/searchAndReplace/validateArgs.ts
package searchandreplace

import (
	"context"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ValidateSearchAndReplaceFilepath 校验并解析相对文件路径。
func ValidateSearchAndReplaceFilepath(ctx context.Context, filepath any, ide core.IDE) (string, error) {
	s, ok := filepath.(string)
	if !ok || s == "" {
		return "", util.NewTntError(util.TntErrorReasonFindAndReplaceMissingFilepath, "filepath (string) is required")
	}
	resolved, err := util.ResolveRelativePathInDir(ctx, s, ide)
	if err != nil {
		return "", err
	}
	if resolved == "" {
		return "", util.NewTntError(util.TntErrorReasonFileNotFound, fmt.Sprintf("File %s does not exist", s))
	}
	return resolved, nil
}
