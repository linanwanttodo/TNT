// Ink 渲染挂载/卸载平衡守卫，对应 TS 的 renderBalance.test.ts。
//
// TS 版统计每个 Ink 测试文件里 render( 与 unmount() 的差额，防止未卸载的
// 订阅挂在单例 ServiceContainer 上。Go 的 TUI 用 Bubble Tea 的纯值模型，
// 没有 Ink 的挂载生命周期与全局订阅者，因此这里守卫等价的不变量：
// Go 源码不再引入 ink-testing-library 的挂载模式（防止机械搬运带回过时的守卫债务）。
//
// 来源：extensions/cli/src/ui/renderBalance.test.ts
package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// UnmountedRenderOffenders 扫描 Go TUI 源码里残留的 ink-testing-library 引用。
func UnmountedRenderOffenders(root string) []string {
	offenders := []string{}
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		if !strings.HasSuffix(entry.Name(), ".go") {
			return nil
		}
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil
		}
		for _, line := range strings.Split(string(content), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "//") {
				continue
			}
			if strings.Contains(line, "ink-"+"testing-library") {
				relative, relErr := filepath.Rel(root, path)
				if relErr == nil {
					offenders = append(offenders, filepath.ToSlash(relative))
				}
				break
			}
		}
		return nil
	})
	return offenders
}

func TestGoSuitesCarryNoInkMountDebt(t *testing.T) {
	root := filepath.Join(repoRoot(), "internal", "cli", "ui")
	if _, err := os.Stat(root); err != nil {
		t.Skip("internal/cli/ui directory not found")
	}
	if offenders := UnmountedRenderOffenders(root); len(offenders) != 0 {
		t.Fatalf("Go TUI sources must not reference the Ink test mount library: %v", offenders)
	}
}
