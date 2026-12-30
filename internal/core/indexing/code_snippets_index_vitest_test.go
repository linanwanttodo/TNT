// 测试：CodeSnippetsCodebaseIndex 的 compute/tag/delete 数据库状态。
//
// 来源：core/indexing/CodeSnippetsIndex.vitest.ts
package indexing

import "testing"

func TestCodeSnippetsCodebaseIndex(t *testing.T) {
	// TS 整个 describe.skip：需要 testIde 夹具并通过 vi.spyOn 打桩 getSnippetsInFile。
	t.Skip("TS suite is describe.skip and relies on testIde fixture + vi.spyOn")
}
