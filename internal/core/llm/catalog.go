// 本文件：模型目录刷新的调用入口。
// 用途：把目录刷新委托给 llm_info（TTL 缓存、失败降级都在那里处理）。
package llm

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/packages/llm_info"
)

// RefreshModelCatalog 刷新模型目录并返回本次结果来源。
func RefreshModelCatalog(ctx context.Context) llm_info.CatalogRefreshResult {
	result, _ := llm_info.RefreshCatalog(ctx, llm_info.CatalogRefreshOptions{})
	return result
}
