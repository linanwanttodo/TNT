// 运行配置快照测试：捕获输入、覆盖值优先并递增 revision。
//
// 来源：extensions/cli/src/config/snapshot.test.ts
//
// 说明：TS 用例通过 vi.mock 替换 services/promptCacheKey；Go 侧这些钩子在
// core/config 内部未导出，因此这里用显式 override 覆盖对应字段，验证快照本身的可观察行为。
package config

import (
	"testing"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
)

func TestRunConfigSnapshot(t *testing.T) {
	coreconfig.ResetRunSnapshot()
	defer coreconfig.ResetRunSnapshot()

	t.Run("captures mode, headless, and session once", func(t *testing.T) {
		session := "cache-slot"
		mode := coreconfig.PermissionMode("acceptEdits")
		headless := true
		snapshot := coreconfig.CaptureRunSnapshot(coreconfig.RunSnapshotOverrides{
			SessionID:  &session,
			Mode:       &mode,
			IsHeadless: &headless,
		})
		if snapshot.SessionID != "cache-slot" || snapshot.Mode != "acceptEdits" ||
			!snapshot.IsHeadless || snapshot.Revision != 1 {
			t.Fatalf("unexpected snapshot: %+v", snapshot)
		}
	})

	t.Run("lets an explicit override win and increments the revision", func(t *testing.T) {
		coreconfig.ResetRunSnapshot()
		mode := coreconfig.PermissionMode("plan")
		first := coreconfig.CaptureRunSnapshot(coreconfig.RunSnapshotOverrides{Mode: &mode})
		session := "other"
		second := coreconfig.CaptureRunSnapshot(coreconfig.RunSnapshotOverrides{SessionID: &session})
		if first.Mode != "plan" || second.SessionID != "other" || second.Revision != 2 {
			t.Fatalf("unexpected snapshots: first=%+v second=%+v", first, second)
		}
	})
}
