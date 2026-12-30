// uniqueId 自检：TNT_USER_ID 优先并缓存；未设置时回退本机 machine id。
// 来源：core/utils/uniqueId.ts
package utils

import "testing"

func TestGetUniqueIdUsesEnvOverride(t *testing.T) {
	uniqueIDMu.Lock()
	previous := uniqueID
	uniqueID = ""
	uniqueIDMu.Unlock()
	t.Cleanup(func() {
		uniqueIDMu.Lock()
		uniqueID = previous
		uniqueIDMu.Unlock()
	})

	t.Setenv("TNT_USER_ID", "test-user-id")
	if got := GetUniqueId(); got != "test-user-id" {
		t.Fatalf("GetUniqueId() = %q, want %q", got, "test-user-id")
	}

	// 已缓存：env 变化不影响后续返回值。
	t.Setenv("TNT_USER_ID", "other")
	if got := GetUniqueId(); got != "test-user-id" {
		t.Fatalf("GetUniqueId() 应返回缓存值，得到 %q", got)
	}
}

func TestGetUniqueIdFallsBackToMachineID(t *testing.T) {
	uniqueIDMu.Lock()
	previous := uniqueID
	uniqueID = ""
	uniqueIDMu.Unlock()
	t.Cleanup(func() {
		uniqueIDMu.Lock()
		uniqueID = previous
		uniqueIDMu.Unlock()
	})

	t.Setenv("TNT_USER_ID", "")
	if got := GetUniqueId(); got == "" {
		t.Fatalf("未设置 TNT_USER_ID 时应返回 machine id，得到空串")
	}
}
