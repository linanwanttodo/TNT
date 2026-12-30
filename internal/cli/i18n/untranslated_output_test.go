// 守卫：CLI 生产源码里不新增裸英文输出。
// 来源：extensions/cli/src/i18n/untranslatedOutput.test.ts
//
// 移植说明：TS 守卫按行扫描 console.log/error/warn 与 throw new Error 的字面量，
// 冻结清单以此为基线。Go 代码使用 i18n.T 与 fmt.Fprint 写入 io.Writer，扫描器
// 需要等 batch 02-20 的 CLI 源树落盘后按 Go 的写法重新实现；这里先保留平台
// 无关的辅助函数与其单测。
package i18n_test

import (
	"path/filepath"
	"testing"
)

// normalizeSeparators 把 Windows 分隔符折叠为 "/"，保证 site key 跨平台一致。
func normalizeSeparators(key string) string {
	out := []rune{}
	for _, r := range key {
		if r == '\\' {
			r = '/'
		}
		out = append(out, r)
	}
	return string(out)
}

func TestNormalizeSeparators(t *testing.T) {
	cases := map[string]string{
		`acp\worker.ts`:                "acp/worker.ts",
		`commands\chat.ts`:             "commands/chat.ts",
		filepath.Join("tools", "x.go"): "tools/x.go",
	}
	for input, want := range cases {
		if got := normalizeSeparators(input); got != want {
			t.Errorf("normalizeSeparators(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestUntranslatedOutputGuardPendingFullPort(t *testing.T) {
	t.Skip("Go 源树尚未覆盖 batch 02-20；该守卫在 CLI 全量移植后启用")
}
