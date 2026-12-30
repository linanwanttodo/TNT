// 当前界面语言；Go 侧直接读 i18n 存储，订阅请用 i18n.SubscribeLocale（对应 useSyncExternalStore）。
//
// 来源：extensions/cli/src/ui/hooks/useLocale.ts
package hooks

import "github.com/linanwanttodo/TNT/internal/core/i18n"

// UseLocale 返回当前 locale。
func UseLocale() i18n.Locale {
	return i18n.GetLocale()
}
