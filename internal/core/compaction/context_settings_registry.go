// 压缩调参注册表：config/settings 加载时注册覆盖项。
// 用注册表而不是直接 import settings，避免把权限加载器拖进 token 计数热路径。
//
// 来源：core/compaction/contextSettingsRegistry.ts
package compaction

import "sync"

// CompactionSettingsOverrides 是设置层注册的压缩调参。
type CompactionSettingsOverrides struct {
	ReserveTokens    *int
	KeepRecentTokens *int
	CompactCeiling   *int
	RetainCeiling    *int
	// CompactRatio / RetainRatio 是显式比例，替换钳制后的十分之一窗口规则。
	CompactRatio *float64
	RetainRatio  *float64
	// PrepareRatio 是后台摘要准备开始的触发点比例（默认 0.7；0 关闭）。
	PrepareRatio *float64
	// PrepareTimeoutMs 是后台摘要超时毫秒数。
	PrepareTimeoutMs *int
}

var (
	compactionSettingsMu          sync.Mutex
	registeredCompactionOverrides CompactionSettingsOverrides
)

// SetCompactionSettingsOverrides 保存一份覆盖项副本。
func SetCompactionSettingsOverrides(overrides CompactionSettingsOverrides) {
	compactionSettingsMu.Lock()
	defer compactionSettingsMu.Unlock()
	registeredCompactionOverrides = overrides
}

// GetCompactionSettingsOverrides 返回当前注册的覆盖项。
func GetCompactionSettingsOverrides() CompactionSettingsOverrides {
	compactionSettingsMu.Lock()
	defer compactionSettingsMu.Unlock()
	return registeredCompactionOverrides
}
