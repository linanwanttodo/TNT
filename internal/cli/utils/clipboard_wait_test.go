// 剪贴板助手续留后台子进程时的等待回归测试。
package utils

import (
	"runtime"
	"testing"
	"time"
)

func TestWriteClipboardCommandIgnoresDetachedStderrPipe(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("command fixture uses sh")
	}
	start := time.Now()
	writeClipboardCommand(ClipboardCommand{Command: "sh", Args: []string{"-c", "sleep 2 &"}}, "", 500)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("writeClipboardCommand waited %v for background child pipe", elapsed)
	}
}
