// rtk 二进制定位与命令压缩改写。
//
// 来源：core/utils/rtk.ts
package utils

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

func rtkDisabled(env map[string]string) bool {
	return env["TNT_DISABLE_RTK"] == "1"
}

func processEnvMap() map[string]string {
	out := make(map[string]string, len(os.Environ()))
	for _, entry := range os.Environ() {
		if idx := strings.IndexByte(entry, '='); idx >= 0 {
			out[entry[:idx]] = entry[idx+1:]
		}
	}
	return out
}

// FindRtkBinary 不经过 shell 定位 rtk：先 PATH，再已知安装位置。
// rtk 缺失或被显式禁用时返回 nil。env 为 nil 时读取进程环境。
func FindRtkBinary(home string, env map[string]string) *string {
	if env == nil {
		env = processEnvMap()
	}
	if rtkDisabled(env) {
		return nil
	}
	if home == "" {
		if resolved, err := os.UserHomeDir(); err == nil {
			home = resolved
		}
	}
	name := "rtk"
	if runtime.GOOS == "windows" {
		name = "rtk.exe"
	}
	dirs := make([]string, 0)
	for _, dir := range strings.Split(env["PATH"], string(os.PathListSeparator)) {
		if dir != "" {
			dirs = append(dirs, dir)
		}
	}
	dirs = append(dirs,
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, ".cargo", "bin"),
	)
	for _, dir := range dirs {
		candidate := filepath.Join(dir, name)
		info, err := os.Stat(candidate)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
			continue
		}
		return &candidate
	}
	return nil
}

// RTKGuidance 是 rtk 已安装但没有规则文件提到它时注入的简短使用指引。
const RTKGuidance = "RTK is installed on this machine. It filters and compresses shell command output before it reaches the context window.\n" +
	"Terminal commands are rewritten through it automatically when it knows a compact equivalent.\n" +
	"For output-heavy shell work it does not rewrite, prefer `rtk <command>` (for example `rtk git status`, `rtk grep <pattern>`, `rtk read <file>`) over the raw command.\n" +
	"When you need the unfiltered output, run the raw command and say why."

var (
	rtkCacheMu       sync.Mutex
	rtkCacheResolved bool
	rtkCachedBinary  string
)

// RewriteCommandWithRtk 在 rtk 知道更紧凑的等价命令时改写 command。
// rtk 缺失、禁用、失败或没有改写时返回 ("", false)，调用方原样执行。
func RewriteCommandWithRtk(ctx context.Context, command string) (string, bool) {
	if os.Getenv("TNT_DISABLE_RTK") == "1" {
		return "", false
	}
	trimmed := strings.TrimLeft(command, " \t\r\n")
	if strings.HasPrefix(trimmed, "rtk ") || trimmed == "rtk" {
		return "", false
	}

	rtkCacheMu.Lock()
	if !rtkCacheResolved {
		rtkCacheResolved = true
		if bin := FindRtkBinary("", nil); bin != nil {
			rtkCachedBinary = *bin
		}
	}
	binary := rtkCachedBinary
	rtkCacheMu.Unlock()
	if binary == "" {
		return "", false
	}

	runCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, binary, "rewrite", command)
	var stdout strings.Builder
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 3 {
			// exit 3：rtk 打印了仍需宿主正常审批的改写，stdout 必须保留。
			return acceptRtkRewrite(stdout.String(), command)
		}
		// exit 2（拒绝规则）或其它失败：不改写。
		return "", false
	}
	return acceptRtkRewrite(stdout.String(), command)
}

func acceptRtkRewrite(stdout, command string) (string, bool) {
	rewritten := strings.TrimSpace(stdout)
	if rewritten == "" || rewritten == command {
		return "", false
	}
	return rewritten, true
}

// ResetRtkBinaryCacheForTests 忘掉缓存的二进制查找结果。
func ResetRtkBinaryCacheForTests() {
	rtkCacheMu.Lock()
	defer rtkCacheMu.Unlock()
	rtkCacheResolved = false
	rtkCachedBinary = ""
}
