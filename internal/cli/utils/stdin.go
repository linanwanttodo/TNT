// 从 stdin 同步读取管道输入；交互终端、测试环境或无 TTY 宿主一律视为没有输入。
//
// 来源：extensions/cli/src/utils/stdin.ts
package utils

import (
	"io"
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// 测试可替换的 IO 钩子：判断 stdin 是否为交互终端、读取 stdin 全文。
var (
	stdinIsTTY = func() bool {
		fi, err := os.Stdin.Stat()
		return err == nil && fi.Mode()&os.ModeCharDevice != 0
	}
	readStdinAll = func() (string, error) {
		b, err := io.ReadAll(os.Stdin)
		return string(b), err
	}
)

// ReadStdinSync 读取管道输入并去掉首尾空白；ok=false 表示没有可用输入（TS 的 null）。
func ReadStdinSync() (string, bool) {
	// 测试环境不尝试读 stdin，避免挂住
	if os.Getenv("NODE_ENV") == "test" || os.Getenv("VITEST") == "true" || os.Getenv("TNT_TEST") == "true" {
		return "", false
	}
	if _, ok := os.LookupEnv("JEST_WORKER_ID"); ok {
		return "", false
	}

	// 无头模式已带 prompt 时不再等 stdin，防止 VSCode/IntelliJ 这类无 TTY 宿主阻塞
	if utils.IsHeadlessMode() && utils.HasSuppliedPrompt() {
		return "", false
	}

	if os.Getenv("FORCE_NO_TTY") == "true" {
		return "", false
	}

	// 交互终端不读；TS 里 CI+TTY 的单独分支和这里结果相同，合并处理。
	if stdinIsTTY() {
		return "", false
	}

	data, err := readStdinAll()
	if err != nil {
		// 读失败（EAGAIN/EBADF 等）当作没有管道输入
		return "", false
	}
	return strings.TrimSpace(data), true
}
