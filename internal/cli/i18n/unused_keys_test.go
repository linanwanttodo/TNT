// 守卫：字典里没有无人调用的 key。
// 来源：extensions/cli/src/i18n/unusedKeys.test.ts
//
// 移植说明：字典 1550 个 key 的调用方分布在 batch 02-20。全量移植前扫描会
// 把尚未搬运的 key 全判为 dead，因此此测试暂时跳过；usedKeysExist 守卫已在运行。
package i18n_test

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestDictionaryHasNoUnusedKeys(t *testing.T) {
	if i18n.KeyCount() <= 300 {
		t.Fatalf("dictionary key count = %d, want > 300", i18n.KeyCount())
	}
	t.Skip("字典调用方分布在尚未移植的 batch 02-20；全量迁移后启用")
}
