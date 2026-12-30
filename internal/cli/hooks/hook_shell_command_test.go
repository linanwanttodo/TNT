// Hook 命令如何抵达 shell 的测试：cmd.exe 需要额外包一层引号且参数原样传递，POSIX 直接 -c。
//
// 来源：extensions/cli/src/hooks/hookShellCommand.test.ts
package hooks

import (
	"reflect"
	"testing"

	corehooks "github.com/linanwanttodo/TNT/internal/core/hooks"
)

// cmd.exe /s /c 会剥掉 /c 之后字符串的首尾引号。参数带引号的 hook（带空格的 Windows 路径会强制它）
// 如果不额外包一层，会丢掉自己的首尾引号，整条命令粘在一起。这些用例钉住两种命令都存活的形式。

func TestHookShellCommandWrapsOnceForCmdExe(t *testing.T) {
	shell, args, verbatim := corehooks.HookShellCommand("echo hi", "win32")
	if shell != "cmd.exe" {
		t.Errorf("shell = %q", shell)
	}
	want := []string{"/d", "/s", "/c", `"echo hi"`}
	if !reflect.DeepEqual(args, want) {
		t.Errorf("args = %#v, want %#v", args, want)
	}
	// Node 用反斜杠转义内嵌引号，cmd.exe 不把它当转义，所以参数向量必须原样到达进程。
	if !verbatim {
		t.Error("verbatim should be true on win32")
	}
}

func TestHookShellCommandLeavesCallerQuotingIntactOnWin32(t *testing.T) {
	command := `"C:\a b\node.exe" "script.mjs" "a b.txt"`
	_, args, _ := corehooks.HookShellCommand(command, "win32")
	flag := args[2]
	arg := args[3]
	if flag != "/c" {
		t.Errorf("flag = %q", flag)
	}
	// 只加一对引号，cmd.exe 剥掉后就是用户原文。
	if arg[1:len(arg)-1] != command {
		t.Errorf("stripped arg = %q, want %q", arg[1:len(arg)-1], command)
	}
}

func TestHookShellCommandPassesPosixCommandUnchanged(t *testing.T) {
	shell, args, verbatim := corehooks.HookShellCommand(`echo "hi" && true`, "linux")
	if shell != "/bin/sh" {
		t.Errorf("shell = %q", shell)
	}
	if !reflect.DeepEqual(args, []string{"-c", `echo "hi" && true`}) {
		t.Errorf("args = %#v", args)
	}
	if verbatim {
		t.Error("verbatim should be false on POSIX")
	}
}
