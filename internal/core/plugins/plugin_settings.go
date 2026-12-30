// 插件设置层：把已加载插件声明的 settings 合并为设置级联的最低层，
// 只允许白名单 key，让插件提供默认值而不可覆盖用户设置。
//
// 来源：core/plugins/pluginSettings.ts
package plugins

import (
	"sort"

	"github.com/linanwanttodo/TNT/internal/core/settings"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// PluginSettingsKeys 是插件 manifest 允许贡献的设置 key 白名单。
// 故意保持极小：只有 CLI 真正读取的 key 才能进来。
var PluginSettingsKeys = map[string]struct{}{
	"outputStyle": {},
}

// SettingsContributor 是参与设置合并的插件最小视图。
type SettingsContributor struct {
	Name     string
	Manifest map[string]any
}

var pluginSettingsBase map[string]any

// init 把缓存的最低层接到 settings 包的读取钩子上。
func init() {
	settings.SetPluginSettingsBaseHook(GetPluginSettingsBase)
}

// MergePluginSettings 合并每个插件声明的设置（按名称排序，后者覆盖前者），
// 结果只保留白名单 key；没有声明时返回 nil。
func MergePluginSettings(plugins []SettingsContributor) map[string]any {
	ordered := make([]SettingsContributor, len(plugins))
	copy(ordered, plugins)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Name < ordered[j].Name })

	var merged map[string]any
	for _, plugin := range ordered {
		declared, ok := plugin.Manifest["settings"].(map[string]any)
		if !ok || declared == nil {
			continue
		}
		for key, value := range declared {
			if _, allowed := PluginSettingsKeys[key]; !allowed {
				continue
			}
			if merged == nil {
				merged = map[string]any{}
			}
			if _, exists := merged[key]; exists {
				util.GetLogger().Debug(
					"Plugin \"" + plugin.Name + "\" overrides the \"" + key + "\" setting another plugin declared",
				)
			}
			merged[key] = value
		}
	}
	return merged
}

// SetPluginSettingsBase 由插件加载器在已安装插件确定后调用。
func SetPluginSettingsBase(settings map[string]any) {
	pluginSettingsBase = settings
}

// GetPluginSettingsBase 返回缓存的最低设置层，供同步设置读者使用。
func GetPluginSettingsBase() map[string]any {
	return pluginSettingsBase
}
