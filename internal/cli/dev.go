// Package cli 的 dev 入口：直接运行 CLI 而不需要先打包。
// 来源：extensions/cli/src/dev.ts
package cli

import "os"

// Dev 是 `npm run dev` 的等价入口：用当前进程参数跑一遍 CLI。
func Dev() error {
	return RunCli(os.Args[1:])
}
