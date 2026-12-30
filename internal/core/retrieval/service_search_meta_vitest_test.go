// 测试：向量检索不可用时 SearchWithMeta 标注降级为纯全文检索。
package retrieval_test

import (
	"context"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/retrieval"
)

func TestSearchWithMetaReportsFTSOnlyWhenVectorUnavailable(t *testing.T) {
	service := retrieval.NewRetrievalService(context.Background(), t.TempDir())
	result := service.SearchWithMeta(context.Background(), "anything", 5)
	if !result.FTSOnly {
		t.Fatal("expected FTS-only degradation when no embeddings model is available")
	}
	if result.DegradedReason == "" {
		t.Fatal("expected degradation reason")
	}
}
