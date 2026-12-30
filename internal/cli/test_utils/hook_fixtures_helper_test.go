// Hook 夹具：命令脚本用哪个解释器都跑得起，不依赖 POSIX shell。
//
// Hook fixtures that run on every supported operating system.
//
// `hookRunner` picks `cmd.exe` on Windows and `/bin/sh` elsewhere, so a test
// whose command string is `printf '...'`, `sh -c '...'` or `$((n+1))` does not
// test the hook engine there - it tests whether cmd.exe understands POSIX, and
// every case reports a plain `false`/`0` instead of an assertion about hooks.
// Twelve cases failed that way on the first `windows-latest` run.
//
// Node is the one interpreter both shells can be relied on to launch, and the
// CLI already ships it, so each behavior is a script and the command is two
// double-quoted words - the one quoting style `cmd.exe` and `/bin/sh` agree on.
//
// 来源：extensions/cli/test-utils/hookFixtures.ts
package test_utils

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// HookFixtures 生成并引用各个 hook 命令脚本。
type HookFixtures struct {
	counter     int
	root        string
	printScript string
	nodePath    string
}

// NewHookFixtures 在 dir 下创建 hook-fixtures 目录并写入脚本。
func NewHookFixtures(dir string) (*HookFixtures, error) {
	// macOS 的临时目录有 /var 与 /private/var 两种拼法，Windows 有 8.3 短名；
	// 先规范化再校验，避免把同一目录当成不同根。
	tmp := util.CanonicalPath(os.TempDir())
	target := util.CanonicalPath(dir)
	if _, err := utils.ResolveWithin(tmp, target); err != nil {
		return nil, err
	}
	nodePath, err := exec.LookPath("node")
	if err != nil {
		nodePath = "node"
	}
	root := filepath.Join(dir, "hook-fixtures")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	fixtures := &HookFixtures{root: root, nodePath: nodePath}
	printScript, err := fixtures.write("print.mjs", `import fs from "node:fs";
const [payloadFile, token] = process.argv.slice(2);
let text = fs.readFileSync(payloadFile, "utf8");
if (token) {
  // The value is spliced into a JSON string the case then parses, so it has to
  // be escaped: a Windows directory is full of backslashes.
  const dir = process.env.CLAUDE_PROJECT_DIR ?? "";
  text = text.split(token).join(JSON.stringify(dir).slice(1, -1));
}
process.stdout.write(text);
`)
	if err != nil {
		return nil, err
	}
	fixtures.printScript = printScript
	if _, err := fixtures.write("bump.mjs", `import fs from "node:fs";
const file = process.argv[2];
const next = (fs.existsSync(file) ? Number(fs.readFileSync(file, "utf8")) || 0 : 0) + 1;
fs.writeFileSync(file, String(next));
`); err != nil {
		return nil, err
	}
	if _, err := fixtures.write("fail.mjs", `process.stderr.write(process.argv[2] ?? "");
process.exit(Number(process.argv[3] ?? 1));
`); err != nil {
		return nil, err
	}
	if _, err := fixtures.write("spawnTree.mjs", `import fs from "node:fs";
import { spawn } from "node:child_process";
const child = spawn(process.execPath, ["-e", "setInterval(() => {}, 1000)"], {
  stdio: "ignore",
});
fs.writeFileSync(process.argv[2], String(child.pid));
// The hook must stay running until the engine kills the tree, the way
// sh -c 'sleep 30 & ...; wait' did.
setTimeout(() => {}, 60_000).unref?.();
setInterval(() => {}, 1000);
`); err != nil {
		return nil, err
	}
	return fixtures, nil
}

func (f *HookFixtures) write(name string, contents string) (string, error) {
	file, err := utils.ResolveWithin(f.root, name)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(file, []byte(contents), 0o644); err != nil {
		return "", err
	}
	return file, nil
}

func (f *HookFixtures) payload(text string) (string, error) {
	name := fmt.Sprintf("payload-%d.txt", f.counter)
	f.counter++
	return f.write(name, text)
}

// Echo 返回在 stdout 上原样打印 text 的命令。
func (f *HookFixtures) Echo(text string) (string, error) {
	payload, err := f.payload(text)
	if err != nil {
		return "", err
	}
	return quoted(f.nodePath, f.printScript, payload), nil
}

// EchoWithProjectDir 返回把每个 {{projectDir}} 换成 CLAUDE_PROJECT_DIR 后打印 text 的命令。
func (f *HookFixtures) EchoWithProjectDir(text string) (string, error) {
	payload, err := f.payload(text)
	if err != nil {
		return "", err
	}
	return quoted(f.nodePath, f.printScript, payload, "{{projectDir}}"), nil
}

// Bump 返回往 file 里写 1、2……的命令（once 用的计数器）。
func (f *HookFixtures) Bump(file string) string {
	return quoted(f.nodePath, filepath.Join(f.root, "bump.mjs"), file)
}

// Fail 返回把 text 写到 stderr 并以 code 退出的命令。
func (f *HookFixtures) Fail(text string, code int) string {
	return quoted(f.nodePath, filepath.Join(f.root, "fail.mjs"), text, fmt.Sprint(code))
}

// SpawnTree 返回长时间运行的命令，它把孙进程 pid 写进 pidFile，
// 这样只杀 hook 本身时孙进程还活着，测试能分辨。
func (f *HookFixtures) SpawnTree(pidFile string) string {
	return quoted(f.nodePath, filepath.Join(f.root, "spawnTree.mjs"), pidFile)
}

func quoted(parts ...string) string {
	out := ""
	for i, part := range parts {
		if i > 0 {
			out += " "
		}
		out += `"` + part + `"`
	}
	return out
}
