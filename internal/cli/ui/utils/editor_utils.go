// 最小外部编辑器启动器：用 $VISUAL/$EDITOR（兜底 vi）打开文件，期间暂挂原始模式。
//
// 来源：extensions/cli/src/ui/utils/editorUtils.ts
package utils

import (
	"os"
	"os/exec"
	"runtime"
)

// OpenFileInEditor 阻塞等待编辑器退出。
// stdin/setRawMode 对应 TS 的原始模式暂挂（TS 仅在 stdin.isRaw 时切换）。
func OpenFileInEditor(filePath string, setRawMode func(bool)) error {
	editorCommand := os.Getenv("VISUAL")
	if editorCommand == "" {
		editorCommand = os.Getenv("EDITOR")
	}
	if editorCommand == "" {
		editorCommand = "vi"
	}

	if setRawMode != nil {
		setRawMode(false)
		defer setRawMode(true)
	}

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/c", editorCommand, filePath)
	} else {
		cmd = exec.Command(editorCommand, filePath)
	}
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
