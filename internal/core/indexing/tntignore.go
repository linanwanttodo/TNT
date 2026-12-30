// 全局与工作区 .tntignore 规则读取。
// 来源：core/indexing/tntignore.ts
package indexing

import (
	"context"
	"os"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// GetGlobalTntIgArray 读取全局 .tntignore 文件并返回规则数组。
func GetGlobalTntIgArray() []string {
	contents, err := os.ReadFile(util.GetGlobalTntIgnorePath())
	if err != nil {
		util.Logger.Error(err)
		return []string{}
	}
	return GitIgArrayFromFile(string(contents))
}

// GetWorkspaceTntIgArray 读取每个工作区目录下的 .tntignore 并合并规则。
func GetWorkspaceTntIgArray(ctx context.Context, ide core.IDE) ([]string, error) {
	dirs, err := ide.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, err
	}
	acc := []string{}
	for _, dir := range dirs {
		contents, readErr := ide.ReadFile(ctx, dir+"/.tntignore")
		if readErr != nil {
			util.Logger.Error(readErr)
			continue
		}
		acc = append(acc, GitIgArrayFromFile(contents)...)
	}
	return acc, nil
}
