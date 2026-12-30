// 工具层 fork 成本的可重复基线：`npx tsx scripts/bench-native-tools.ts [files=10000]` 的 Go 版。
//
// 先搭一棵一次性的树，然后分别计时进程内后端的 Search / Glob 与生成 ripgrep 的退化路径，再用
// 一次性 shell 与持久会话各跑 20 条短 Bash 命令。
//
// 来源：extensions/cli/scripts/bench-native-tools.ts
package scripts

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func benchBuiltInTool(name string) *tools.Tool {
	for _, tool := range tools.AllBuiltInTools() {
		if tool.Name == name {
			return tool
		}
	}
	return nil
}

func makeBenchFixture(root string, dirs, perDir int) error {
	if err := os.RemoveAll(root); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(root, ".gitignore"), []byte("node_modules/\ndist/\n"), 0o644); err != nil {
		return err
	}
	pkgDir := filepath.Join(root, "node_modules", "pkg")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		return err
	}
	for i := 0; i < 100; i++ {
		if err := os.WriteFile(filepath.Join(pkgDir, fmt.Sprintf("n%d.ts", i)), []byte("needle\n"), 0o644); err != nil {
			return err
		}
	}
	extensions := []string{"ts", "js", "md", "json"}
	for d := 0; d < dirs; d++ {
		sub := filepath.Join(root, "src", fmt.Sprintf("mod%03d", d))
		if err := os.MkdirAll(sub, 0o755); err != nil {
			return err
		}
		for i := 0; i < perDir; i++ {
			ext := extensions[i%4]
			body := fmt.Sprintf("export const value%d = %d;\n// filler line %d\n", i, i, i)
			if i == 42 {
				body += "const needle = 'target';\n"
			}
			name := fmt.Sprintf("file%03d.%s", i, ext)
			if err := os.WriteFile(filepath.Join(sub, name), []byte(body), 0o644); err != nil {
				return err
			}
		}
	}
	return nil
}

func measureBench(stdout io.Writer, label string, runs int, fn func() error) float64 {
	if err := fn(); err != nil {
		fmt.Fprintln(stdout, err)
	}
	samples := make([]float64, 0, runs)
	for i := 0; i < runs; i++ {
		started := time.Now()
		_ = fn()
		samples = append(samples, float64(time.Since(started).Microseconds())/1000)
	}
	sort.Float64s(samples)
	median := samples[len(samples)/2]
	pad := 38
	line := label
	if len(line) < pad {
		line += fmt.Sprintf("%*s", pad-len(line), "")
	}
	fmt.Fprintf(stdout, "%s median %.1f ms  (min %.1f)\n", line, median, samples[0])
	return median
}

// RunBenchNativeTools 是 bench-native-tools 的命令行入口，返回进程退出码。
func RunBenchNativeTools(args []string, stdout, stderr io.Writer) int {
	totalFiles := 10000
	if len(args) > 0 {
		if parsed, err := strconv.Atoi(args[0]); err == nil {
			totalFiles = parsed
		}
	}
	dirs := int(math.Max(1, math.Round(math.Sqrt(float64(totalFiles)/4))))
	perDir := int(math.Max(1, math.Ceil(float64(totalFiles)/float64(dirs))))

	root := filepath.Join(os.TempDir(), "tnt-bench-native-tools")
	if err := makeBenchFixture(root, dirs, perDir); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintf(stdout, "fixture: %s (%d generated files)\n", root, totalFiles)

	searchTool := benchBuiltInTool("Search")
	globTool := benchBuiltInTool("Glob")
	runCtx := &tools.ToolRunContext{Signal: context.Background()}
	runSearch := func() error {
		_, err := searchTool.Run(map[string]any{"pattern": "needle", "path": root}, runCtx)
		return err
	}
	runGlob := func() error {
		_, err := globTool.Run(map[string]any{"pattern": "**/*.ts", "path": root}, runCtx)
		return err
	}

	previous, hadPrevious := os.LookupEnv("TNT_SEARCH_BACKEND")
	_ = os.Unsetenv("TNT_SEARCH_BACKEND")
	measureBench(stdout, "Search in-process", 7, runSearch)
	measureBench(stdout, "Glob in-process", 7, runGlob)

	if _, err := exec.LookPath("rg"); err == nil {
		_ = os.Setenv("TNT_SEARCH_BACKEND", "rg")
		measureBench(stdout, "Search spawned rg fallback", 7, runSearch)
		measureBench(stdout, "Glob spawned rg fallback", 7, runGlob)
	} else {
		fmt.Fprintln(stdout, "ripgrep not installed; skipped the spawned backend comparison")
	}
	if hadPrevious {
		_ = os.Setenv("TNT_SEARCH_BACKEND", previous)
	} else {
		_ = os.Unsetenv("TNT_SEARCH_BACKEND")
	}

	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/bash"
	}
	oneShot := func() error {
		for i := 0; i < 20; i++ {
			cmd := exec.Command(shell, "-l", "-c", "true")
			cmd.Dir = root
			if err := cmd.Run(); err != nil {
				return err
			}
		}
		return nil
	}
	measureBench(stdout, "Bash 20 cmds, one-shot spawns", 3, oneShot)

	session := tools.NewShellSession(root)
	defer session.Dispose()
	_ = session.Run("true", tools.ShellRunOptions{TimeoutMs: 10000})
	measureBench(stdout, "Bash 20 cmds, persistent session", 3, func() error {
		for i := 0; i < 20; i++ {
			session.Run("true", tools.ShellRunOptions{TimeoutMs: 10000})
		}
		return nil
	})

	_ = os.RemoveAll(root)
	return 0
}
