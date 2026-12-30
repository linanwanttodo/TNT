// user brief 的会话内开关与持久化设置（/brief 命令读写）。
//
// 来源：core/agent/userBriefSettings.ts
package agent

import "github.com/linanwanttodo/TNT/internal/core/settings"

const userBriefSettingsKey = "userBrief"

// sessionOverride 是当前进程的会话选择：/brief 设置后，在进程余下时间里
// 优先于设置文件；nil 表示读取持久化设置。
var sessionOverride *bool

// GetUserBriefEnabled 默认开启，除非设置文件明确关闭。
func GetUserBriefEnabled() bool {
	if sessionOverride != nil {
		return *sessionOverride
	}
	if value, ok := settings.ReadSettingsBoolean(userBriefSettingsKey, "", ""); ok {
		return value
	}
	return true
}

// SetUserBriefEnabled 设置会话内选择。
func SetUserBriefEnabled(enabled bool) {
	value := enabled
	sessionOverride = &value
}

// SaveUserBriefEnabled 持久化选择以便重启后仍生效；文件不可写时返回错误。
func SaveUserBriefEnabled(enabled bool) error {
	value := enabled
	sessionOverride = &value
	return settings.WriteSettingsValue(settings.GetUserSettingsPath(""), userBriefSettingsKey, enabled)
}

// ResetUserBriefOverride 丢弃进程内选择；测试用它隔离状态。
func ResetUserBriefOverride() {
	sessionOverride = nil
}
