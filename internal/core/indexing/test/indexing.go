// 索引测试夹具：模拟文件、标签与 ChunkCodebaseIndex 的 insert/update 驱动。
// 来源：core/indexing/test/indexing.ts
package test

import (
	"context"
	"errors"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/indexing"
	"github.com/linanwanttodo/TNT/internal/core/indexing/chunk"
	coretest "github.com/linanwanttodo/TNT/internal/core/test"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// MockFilename / MockFileContents 是模拟测试文件。
const (
	MockFilename     = "test.py"
	MockFileContents = "def main():\n  print(\"Hello, world!\")\n\nclass Foo:\n  def __init__(self, bar: str):\n      self.bar = bar\n"
)

// MockTag 是模拟索引标签。
var MockTag = core.IndexTag{
	BranchAndDir: core.BranchAndDir{Branch: "main", Directory: "/"},
	ArtifactID:   "artifactId",
}

// MockTagString 是 MockTag 的字符串表示。
var MockTagString = indexing.TagToString(MockTag)

// MockPathAndCacheKey 是模拟文件条目。
var MockPathAndCacheKey = indexing.PathAndCacheKey{
	Path:     coretest.TestDirPath + "/" + MockFilename,
	CacheKey: "abc123",
}

func mockResults() indexing.RefreshIndexResults {
	return indexing.RefreshIndexResults{
		Compute:   []indexing.PathAndCacheKey{},
		AddTag:    []indexing.PathAndCacheKey{},
		RemoveTag: []indexing.PathAndCacheKey{},
		Del:       []indexing.PathAndCacheKey{},
	}
}

// MockMarkComplete 返回空实现的完成回调。
func MockMarkComplete() indexing.MarkCompleteCallback {
	return func(context.Context, []indexing.PathAndCacheKey, indexing.IndexResultType) error { return nil }
}

func mockIDE() *util.FileSystemIde {
	return util.NewFileSystemIde(coretest.TestDirPath, "vscode")
}

// InsertMockChunks 写入模拟文件并把分块索引与标签写入 sqlite。
func InsertMockChunks(ctx context.Context) error {
	ide := mockIDE()
	index := chunk.NewChunkCodebaseIndex(func(path string) (string, error) {
		return ide.ReadFile(ctx, path)
	}, 1000)

	if err := coretest.AddToTestDir(coretest.FileEntry(MockFilename, MockFileContents)); err != nil {
		return err
	}
	if err := UpdateIndexAndAwaitGenerator(ctx, index, "compute", MockMarkComplete(), MockTag); err != nil {
		return err
	}
	return UpdateIndexAndAwaitGenerator(ctx, index, "addTag", MockMarkComplete(), MockTag)
}

// UpdateIndexAndAwaitGenerator 执行一次索引器更新直到完成。
func UpdateIndexAndAwaitGenerator(
	ctx context.Context,
	index indexing.CodebaseIndex,
	resultType string,
	markComplete indexing.MarkCompleteCallback,
	tag core.IndexTag,
) error {
	results := mockResults()
	item := []indexing.PathAndCacheKey{MockPathAndCacheKey}
	switch resultType {
	case "compute":
		results.Compute = item
	case "addTag":
		results.AddTag = item
	case "removeTag":
		results.RemoveTag = item
	case "del":
		results.Del = item
	default:
		return errors.New("unexpected result type: " + resultType)
	}
	repoName := "test-repo"
	for update := range index.Update(ctx, tag, results, markComplete, &repoName) {
		if update.Status == "error" {
			return errors.New(update.Desc)
		}
	}
	return nil
}
