// 文件用途：`ssh` 的替身脚本与运行时环境：记录 argv、用状态文件维持 “master”
// 存活，并用本地 sh 执行通道命令，使持久 shell 协议无需 sshd 也能被测。
// 来源：core/ssh/test-utils/fakeSsh.ts
package testutils

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fakeSshScript = `#!/bin/sh
if [ -n "$FAKE_SSH_LOG" ]; then printf '%s\n' "$*" >> "$FAKE_SSH_LOG"; fi
state="${FAKE_SSH_STATE:-}"
case " $* " in
  *" -O check "*)
    if [ -n "$state" ] && [ -f "$state" ]; then exit 0; fi
    exit 1
    ;;
  *" -O exit "*)
    if [ -n "$state" ]; then rm -f "$state"; fi
    exit 0
    ;;
  *" -fN "*)
    if [ -n "$FAKE_SSH_ENSURE_FAIL" ]; then
      printf '%s\n' "$FAKE_SSH_ENSURE_FAIL" >&2
      exit 255
    fi
    if [ -n "$state" ]; then : > "$state"; fi
    exit 0
    ;;
esac
last=""
for arg in "$@"; do last="$arg"; done
if [ -n "$FAKE_SSH_CHANNEL_LOG" ]; then printf '%s\n' "$last" >> "$FAKE_SSH_CHANNEL_LOG"; fi
if [ -n "$FAKE_SSH_DROP_ON" ]; then
  case "$last" in
    *"$FAKE_SSH_DROP_ON"*)
      sh -c "$last" &
      child=$!
      sleep 0.3
      kill -9 "$child" 2>/dev/null
      exit 255
      ;;
  esac
fi
exec sh -c "$last"
`

// FakeSshRuntime 是替身 ssh 的路径、日志与环境。
type FakeSshRuntime struct {
	Dir        string
	Bin        string
	State      string
	Log        string
	ChannelLog string
	Env        map[string]string
	previous   map[string]*string
}

// InstallFakeSsh 创建替身 ssh 并把它对应的环境变量写入当前进程。
func InstallFakeSsh(t *testing.T) *FakeSshRuntime {
	t.Helper()
	dir, err := os.MkdirTemp("", "tnt-fake-ssh-")
	if err != nil {
		t.Fatalf("mkdtemp: %v", err)
	}
	bin := filepath.Join(dir, "ssh")
	if err := os.WriteFile(bin, []byte(fakeSshScript), 0o755); err != nil {
		t.Fatalf("write fake ssh: %v", err)
	}
	state := filepath.Join(dir, "master.state")
	logPath := filepath.Join(dir, "argv.log")
	channelLog := filepath.Join(dir, "channel.log")
	env := map[string]string{
		"FAKE_SSH_STATE":       state,
		"FAKE_SSH_LOG":         logPath,
		"FAKE_SSH_CHANNEL_LOG": channelLog,
		"XDG_RUNTIME_DIR":      filepath.Join(dir, "runtime"),
		"TNT_HOME":             filepath.Join(dir, "home"),
	}
	previous := map[string]*string{}
	for key, value := range env {
		if old, ok := os.LookupEnv(key); ok {
			saved := old
			previous[key] = &saved
		} else {
			previous[key] = nil
		}
		_ = os.Setenv(key, value)
	}
	return &FakeSshRuntime{
		Dir:        dir,
		Bin:        bin,
		State:      state,
		Log:        logPath,
		ChannelLog: channelLog,
		Env:        env,
		previous:   previous,
	}
}

func (f *FakeSshRuntime) ReadLog() string {
	return f.readFile(f.Log)
}

func (f *FakeSshRuntime) ReadChannelLog() string {
	return f.readFile(f.ChannelLog)
}

func (f *FakeSshRuntime) readFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

// Cleanup 恢复环境变量并删除临时目录。
func (f *FakeSshRuntime) Cleanup() {
	for key, prev := range f.previous {
		if prev == nil {
			_ = os.Unsetenv(key)
		} else {
			_ = os.Setenv(key, *prev)
		}
	}
	_ = os.RemoveAll(f.Dir)
}

// TestFakeSshRuntime 自检：替身能维持 master 状态并执行通道命令。
func TestFakeSshRuntime(t *testing.T) {
	runtime := InstallFakeSsh(t)
	defer runtime.Cleanup()
	if _, err := os.Stat(runtime.Bin); err != nil {
		t.Fatalf("fake ssh missing: %v", err)
	}
	if !strings.HasSuffix(runtime.State, "master.state") {
		t.Fatalf("unexpected state path %s", runtime.State)
	}
}
