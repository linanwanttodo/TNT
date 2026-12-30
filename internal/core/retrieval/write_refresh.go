// 写文件的工具用它安排单文件重索引：工作区已经有索引时才刷新那一个文件，
// 让下一次检索能看到这次编辑。刷新失败只记日志、绝不抛出——索引是编辑的副作用，
// 不能反过来打扰编辑。
//
// 来源：core/retrieval/writeRefresh.ts
package retrieval

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ScheduleFileRefresh 在后台刷新单个文件的索引；工作区没有索引时什么也不做。
func ScheduleFileRefresh(ctx context.Context, filePath string) {
	go func() {
		service := GetRetrievalService(ctx, "")
		if !service.HasIndex(ctx) {
			return
		}
		if err := service.RefreshFile(ctx, filePath); err != nil {
			util.SessionLog.Debug("Failed to refresh the codebase index for a file", map[string]any{"error": err.Error()})
		}
	}()
}
