// 源文件时间戳比较：core 的源文件直接位于包根，其余包在 src/ 下；dist 等生成目录不得计入。
//
// 来源：extensions/cli/scripts/ensure-fresh-deps.test.ts（被测函数来自同名 .mjs 脚本，该脚本
// 是 TS 仓库构建工具而非 TS 源码，未列入搬运清单；这里按同样语义给出 Go 版实现与用例）。
package scripts

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// dependencyTarget 对应 ensure-fresh-deps.mjs 的 TARGETS 条目（只用到与时间戳有关的字段）。
type dependencyTarget struct {
	Name               string
	Dir                string
	PackageRootSources bool
}

var generatedDirs = map[string]struct{}{
	"node_modules": {},
	"dist":         {},
	"coverage":     {},
}

// newestMtime 返回 dir 下（递归，跳过 node_modules）文件的最新修改时间（毫秒），没有时返回 0。
func newestMtime(dir string, skipNodeModules bool) int64 {
	var newest int64
	var walk func(current string)
	walk = func(current string) {
		entries, err := os.ReadDir(current)
		if err != nil {
			return
		}
		for _, entry := range entries {
			full := filepath.Join(current, entry.Name())
			if entry.IsDir() {
				if skipNodeModules && entry.Name() == "node_modules" {
					continue
				}
				walk(full)
				continue
			}
			if info, err := entry.Info(); err == nil {
				if ms := info.ModTime().UnixMilli(); ms > newest {
					newest = ms
				}
			}
		}
	}
	if _, err := os.Stat(dir); err != nil {
		return newest
	}
	walk(dir)
	return newest
}

// newestTsMtime 返回 dir 下（递归，跳过生成目录）*.ts 文件的最新修改时间（毫秒）。
func newestTsMtime(dir string) int64 {
	var newest int64
	var walk func(current string)
	walk = func(current string) {
		entries, err := os.ReadDir(current)
		if err != nil {
			return
		}
		for _, entry := range entries {
			full := filepath.Join(current, entry.Name())
			if entry.IsDir() {
				if _, generated := generatedDirs[entry.Name()]; generated {
					continue
				}
				walk(full)
				continue
			}
			if filepath.Ext(entry.Name()) != ".ts" {
				continue
			}
			if info, err := entry.Info(); err == nil {
				if ms := info.ModTime().UnixMilli(); ms > newest {
					newest = ms
				}
			}
		}
	}
	if _, err := os.Stat(dir); err != nil {
		return newest
	}
	walk(dir)
	return newest
}

// newestSourceMtime 返回一个目标包的最新源文件修改时间。
func newestSourceMtime(pkgDir string, target dependencyTarget) int64 {
	if target.PackageRootSources {
		return newestTsMtime(pkgDir)
	}
	return newestMtime(filepath.Join(pkgDir, "src"), true)
}

func TestEnsureFreshDepsSourceTimestamp(t *testing.T) {
	root := t.TempDir()
	write := func(relative string, mtimeMs int64) {
		t.Helper()
		full := filepath.Join(root, filepath.FromSlash(relative))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		at := time.UnixMilli(mtimeMs)
		if err := os.Chtimes(full, at, at); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("measures core sources directly under the package root", func(t *testing.T) {
		write("core/core.ts", 200000)
		write("core/config/index.ts", 150000)
		// dist 里的文件既不能掩盖源改动，也不能算作源文件。
		write("core/dist/index.js", 900000)

		got := newestSourceMtime(filepath.Join(root, "core"), dependencyTarget{
			Name: "core", Dir: "core", PackageRootSources: true,
		})
		if got != 200000 {
			t.Errorf("newestSourceMtime = %d, want 200000", got)
		}
	})

	t.Run("keeps measuring src/ for other packages", func(t *testing.T) {
		write("packages/fetch/src/index.ts", 200000)
		write("packages/fetch/index.ts", 900000)

		got := newestSourceMtime(filepath.Join(root, "packages/fetch"), dependencyTarget{
			Name: "fetch", Dir: "packages/fetch",
		})
		if got != 200000 {
			t.Errorf("newestSourceMtime = %d, want 200000", got)
		}
	})
}
