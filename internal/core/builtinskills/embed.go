// 内置技能：随二进制分发，首次运行时写入 TNT 主目录的 skills/ 下，让每个工作区都能用。
package builtinskills

import (
	"embed"
	"os"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

//go:embed use-tnt/SKILL.md
var files embed.FS

const builtinMarker = "<!-- builtin:use-tnt"

// EnsureInstalled 把内置技能写到 <TNT_HOME>/skills/<name>/SKILL.md。
// 缺失时创建；已有副本带内置标记且内容过期时更新；用户自行改写（无标记）的文件不覆盖。
func EnsureInstalled() {
	for _, name := range []string{"use-tnt"} {
		data, err := files.ReadFile(name + "/SKILL.md")
		if err != nil {
			continue
		}
		dir := filepath.Join(util.GlobalDir(""), "skills", name)
		path := filepath.Join(dir, "SKILL.md")
		if existing, err := os.ReadFile(path); err == nil {
			if !strings.Contains(string(existing), builtinMarker) || string(existing) == string(data) {
				continue
			}
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			continue
		}
		_ = os.WriteFile(path, data, 0o644)
	}
}
