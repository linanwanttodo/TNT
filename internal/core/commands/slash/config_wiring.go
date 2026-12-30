// 把 prompt 文件转斜杠命令接入 config 包的传统 JSON 配置加载路径。
package slash

import (
	"github.com/linanwanttodo/TNT/internal/core/config"
)

func init() {
	config.SetSlashCommandFromPromptFileHook(SlashCommandFromPromptFile)
}
