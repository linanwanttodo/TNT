// 定位 @tnt/cli 包的根目录，并把包根告知版本读取逻辑。
//
// 来源：extensions/cli/src/startup/packageRoot.ts
package startup

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"

	corestartup "github.com/linanwanttodo/TNT/internal/core/startup"
)

// findCliPackageRoot 从 startDir 向上查找 name 为 @tnt/cli 的 package.json 所在目录。
func findCliPackageRoot(startDir string) string {
	dir := startDir
	for {
		candidate := filepath.Join(dir, "package.json")
		if raw, err := os.ReadFile(candidate); err == nil {
			var pkg struct {
				Name string `json:"name"`
			}
			// 损坏的 package.json 忽略，继续向上走。
			if json.Unmarshal(raw, &pkg) == nil && pkg.Name == "@tnt/cli" {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func init() {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		return
	}
	corestartup.SetVersionPackageRoot(findCliPackageRoot(filepath.Dir(file)))
}
