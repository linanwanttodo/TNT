// 文件用途：core/ssh/master.ts 的单元测试：目标校验、socket 选址、私有目录、
// ssh 参数、失败分类与 master 生命周期。
// 来源：core/ssh/master.vitest.ts
package ssh

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func doesMatch(value, pattern string) bool {
	matched, err := regexp.MatchString(pattern, value)
	return err == nil && matched
}

func containsField(line, field string) bool {
	for _, part := range strings.Split(line, " ") {
		if part == field {
			return true
		}
	}
	return false
}

// fakeSshRuntime/installFakeSsh 是 test-utils/fakeSsh.ts 的 Go 版本。
// Go 的 _test.go 文件不能被其它包导入，所以 ssh 包测试与 test_utils 包各自持有
// 一份同样的替身实现。
type fakeSshRuntime struct {
	Dir        string
	Bin        string
	State      string
	Log        string
	ChannelLog string
	Env        map[string]string
	previous   map[string]*string
}

func installFakeSsh(t *testing.T) *fakeSshRuntime {
	t.Helper()
	dir, err := os.MkdirTemp("", "tnt-fake-ssh-")
	if err != nil {
		t.Fatalf("mkdtemp: %v", err)
	}
	bin := filepath.Join(dir, "ssh")
	if err := os.WriteFile(bin, []byte(fakeSshScriptForTests), 0o755); err != nil {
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
	return &fakeSshRuntime{
		Dir:        dir,
		Bin:        bin,
		State:      state,
		Log:        logPath,
		ChannelLog: channelLog,
		Env:        env,
		previous:   previous,
	}
}

func (f *fakeSshRuntime) ReadLog() string        { return readFileOrEmpty(f.Log) }
func (f *fakeSshRuntime) ReadChannelLog() string { return readFileOrEmpty(f.ChannelLog) }

func (f *fakeSshRuntime) Cleanup() {
	for key, prev := range f.previous {
		if prev == nil {
			_ = os.Unsetenv(key)
		} else {
			_ = os.Setenv(key, *prev)
		}
	}
	_ = os.RemoveAll(f.Dir)
}

func readFileOrEmpty(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(data)
}

const fakeSshScriptForTests = `#!/bin/sh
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

func newTestMaster(t *testing.T, fake **fakeSshRuntime, options SshMasterOptions) *SshMaster {
	t.Helper()
	runtime := *fake
	if runtime == nil {
		runtime = installFakeSsh(t)
		*fake = runtime
	}
	if options.Destination == "" {
		options.Destination = "devbox"
	}
	if options.SSHBinary == "" {
		options.SSHBinary = runtime.Bin
	}
	m, err := NewSshMaster(options)
	if err != nil {
		t.Fatalf("NewSshMaster: %v", err)
	}
	return m
}

func TestValidateDestination(t *testing.T) {
	got, err := ValidateDestination("dev@example.com")
	if err != nil || got != "dev@example.com" {
		t.Fatalf("accept user@host: %q, %v", got, err)
	}
	for _, bad := range []string{"-oProxyCommand=sh", "dev box", "dev\nbox", ""} {
		if _, err := ValidateDestination(bad); err == nil {
			t.Errorf("expected SshDestinationError for %q", bad)
		} else {
			var destErr *SshDestinationError
			if !errors.As(err, &destErr) {
				t.Errorf("expected SshDestinationError for %q, got %T", bad, err)
			}
		}
	}
}

func TestChooseSocketLocation(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("socket path selection skipped on win32")
	}
	t.Run("keeps within the sun_path budget and falls back to shorter directories", func(t *testing.T) {
		longDir := "/tmp/" + strings.Repeat("a", 80)
		shortHome := "/tmp/tnt-home"
		uid := 1000
		location, err := ChooseSocketLocation(ChooseSocketOptions{
			Destination: "user@very-long-hostname.example.com",
			UID:         &uid,
			Env:         map[string]string{"XDG_RUNTIME_DIR": longDir, "TNT_HOME": shortHome, "HOME": "/home/u"},
		})
		if err != nil {
			t.Fatalf("choose: %v", err)
		}
		if location.Dir != filepath.Join(shortHome, "run", "ssh") {
			t.Fatalf("unexpected dir %s", location.Dir)
		}
		if len(location.SocketPath)+1+16 >= 102 {
			t.Fatalf("socket path too long: %d", len(location.SocketPath))
		}
	})

	t.Run("falls back to per-user tmp when both private homes are too long", func(t *testing.T) {
		long := "/tmp/" + strings.Repeat("b", 90)
		t.Setenv("TMPDIR", long)
		uid := 4242
		location, err := ChooseSocketLocation(ChooseSocketOptions{
			Destination: "devbox",
			UID:         &uid,
			Env:         map[string]string{"XDG_RUNTIME_DIR": long, "TNT_HOME": long, "HOME": long},
		})
		if err != nil {
			t.Fatalf("choose: %v", err)
		}
		if !strings.Contains(location.Dir, "tnt-ssh-4242") || !strings.HasPrefix(location.Dir, "/tmp") {
			t.Fatalf("unexpected dir %s", location.Dir)
		}
	})

	t.Run("is deterministic per user and destination", func(t *testing.T) {
		env := map[string]string{"XDG_RUNTIME_DIR": "/tmp/runtime"}
		uid := 7
		first, err := ChooseSocketLocation(ChooseSocketOptions{Destination: "devbox", UID: &uid, Env: env})
		if err != nil {
			t.Fatalf("choose: %v", err)
		}
		second, err := ChooseSocketLocation(ChooseSocketOptions{Destination: "devbox", UID: &uid, Env: env})
		if err != nil {
			t.Fatalf("choose: %v", err)
		}
		other, err := ChooseSocketLocation(ChooseSocketOptions{Destination: "other", UID: &uid, Env: env})
		if err != nil {
			t.Fatalf("choose: %v", err)
		}
		if first.SocketPath != second.SocketPath || first.SocketPath == other.SocketPath {
			t.Fatalf("not deterministic: %s %s %s", first.SocketPath, second.SocketPath, other.SocketPath)
		}
		base := filepath.Base(first.SocketPath)
		if !doesMatch(base, `^devbox-[0-9a-f]{12}\.sock$`) {
			t.Fatalf("unexpected socket name %s", base)
		}
	})
}

func TestPreparePrivateDir(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("private socket directory test skipped on win32")
	}
	fake := installFakeSsh(t)
	defer fake.Cleanup()
	dir := filepath.Join(fake.Dir, "private")
	if err := PreparePrivateDir(dir); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("unexpected mode %o", info.Mode().Perm())
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	if err := PreparePrivateDir(dir); err == nil {
		t.Fatal("expected SshMasterError for group/world accessible dir")
	} else {
		var masterErr *SshMasterError
		if !errors.As(err, &masterErr) {
			t.Fatalf("expected SshMasterError, got %T", err)
		}
	}
}

func TestChannelArgsForReusedConnection(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ssh arguments test skipped on win32")
	}
	var fake *fakeSshRuntime
	defer func() { fake.Cleanup() }()
	m := newTestMaster(t, &fake, SshMasterOptions{LocalForwards: []string{"5432:127.0.0.1:5432"}})
	args := m.ChannelArgs("echo hi")
	joined := strings.Join(args, " ")
	if args[0] != "-T" {
		t.Fatalf("args[0] = %s", args[0])
	}
	for _, want := range []string{
		"ControlMaster=auto",
		"ControlPath=" + m.SocketPath,
		"ControlPersist=600",
		"BatchMode=yes",
		"ConnectTimeout=10",
		"ServerAliveInterval=30",
		"ServerAliveCountMax=3",
		"StrictHostKeyChecking=accept-new",
		"LogLevel=ERROR",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("args missing %q: %s", want, joined)
		}
	}
	for _, arg := range args {
		if arg == "-L" || strings.HasPrefix(arg, "-L") {
			t.Fatalf("channel args must not carry -L: %s", joined)
		}
	}
	if args[len(args)-1] != "echo hi" || args[len(args)-2] != "devbox" {
		t.Fatalf("unexpected tail: %v", args)
	}
}

func TestPortForwardsOnlyOnMaster(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ssh arguments test skipped on win32")
	}
	fake := installFakeSsh(t)
	defer fake.Cleanup()
	m, err := NewSshMaster(SshMasterOptions{
		Destination:    "devbox",
		SSHBinary:      fake.Bin,
		LocalForwards:  []string{"5432:127.0.0.1:5432"},
		RemoteForwards: []string{"9000:127.0.0.1:9000"},
	})
	if err != nil {
		t.Fatalf("NewSshMaster: %v", err)
	}
	if err := m.Ensure(); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	var masterLine string
	for _, line := range strings.Split(fake.ReadLog(), "\n") {
		if containsField(line, "-fN") {
			masterLine = line
			break
		}
	}
	if !strings.Contains(masterLine, "-L 127.0.0.1:5432:127.0.0.1:5432") {
		t.Errorf("master missing -L: %s", masterLine)
	}
	if !strings.Contains(masterLine, "-R 127.0.0.1:9000:127.0.0.1:9000") {
		t.Errorf("master missing -R: %s", masterLine)
	}
	if strings.Contains(strings.Join(m.ChannelArgs("echo hi"), " "), "-L") {
		t.Error("channel args must not carry forwards")
	}
	_ = m.Exit()
}

func TestStandaloneConnectionKeepsForwards(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ssh arguments test skipped on win32")
	}
	var fake *fakeSshRuntime
	defer func() { fake.Cleanup() }()
	m := newTestMaster(t, &fake, SshMasterOptions{Platform: "win32", LocalForwards: []string{"5432:127.0.0.1:5432"}})
	if !strings.Contains(strings.Join(m.ChannelArgs("echo hi"), " "), "-L 127.0.0.1:5432:127.0.0.1:5432") {
		t.Fatal("standalone connection must carry -L")
	}
}

func TestDegradesOnWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("ssh arguments test skipped on win32")
	}
	var fake *fakeSshRuntime
	defer func() { fake.Cleanup() }()
	m := newTestMaster(t, &fake, SshMasterOptions{Platform: "win32"})
	if m.ControlMaster {
		t.Fatal("win32 must not support ControlMaster")
	}
	if m.SocketPath != "" {
		t.Fatalf("win32 socketPath = %s", m.SocketPath)
	}
	joined := strings.Join(m.ChannelArgs("echo hi"), " ")
	for _, forbidden := range []string{"ControlMaster", "ControlPath", "ControlPersist"} {
		if strings.Contains(joined, forbidden) {
			t.Errorf("win32 args must not contain %s: %s", forbidden, joined)
		}
	}
}

func TestNormalizeForwardSpec(t *testing.T) {
	got, err := NormalizeForwardSpec("5432:db:5432")
	if err != nil || got != "127.0.0.1:5432:db:5432" {
		t.Fatalf("got %q %v", got, err)
	}
	got, err = NormalizeForwardSpec("0.0.0.0:8080:db:80")
	if err != nil || got != "0.0.0.0:8080:db:80" {
		t.Fatalf("got %q %v", got, err)
	}
	if _, err := NormalizeForwardSpec("bad spec"); err == nil {
		t.Fatal("expected error for spec with space")
	} else {
		var destErr *SshDestinationError
		if !errors.As(err, &destErr) {
			t.Fatalf("expected SshDestinationError, got %T", err)
		}
	}
}

func TestQuotePosix(t *testing.T) {
	got, err := QuotePosix("/srv/it's")
	if err != nil || got != `'/srv/it'\''s'` {
		t.Fatalf("got %q %v", got, err)
	}
	if _, err := QuotePosix("/srv/a\nb"); err == nil {
		t.Fatal("expected error for control character")
	}
}

func TestClassifySshFailure(t *testing.T) {
	failure := ClassifySshFailure("user@devbox's password: \nPermission denied (publickey).", "devbox")
	if failure.Category != SshErrorAuth {
		t.Errorf("category = %s", failure.Category)
	}
	if strings.Contains(failure.Detail, "password") {
		t.Errorf("detail leaked password line: %s", failure.Detail)
	}
	if !strings.Contains(failure.Message, "ssh devbox") {
		t.Errorf("message should tell user how to fix: %s", failure.Message)
	}

	hostKey := ClassifySshFailure("REMOTE HOST IDENTIFICATION HAS CHANGED!", "devbox")
	if hostKey.Category != SshErrorHostKey {
		t.Errorf("category = %s", hostKey.Category)
	}
	if !strings.Contains(hostKey.Message, "host key verification failed") {
		t.Errorf("message = %s", hostKey.Message)
	}

	if got := ClassifySshFailure("ssh: Could not resolve hostname devbox", "devbox").Category; got != SshErrorNetwork {
		t.Errorf("network category = %s", got)
	}
	if got := ClassifySshFailure("ControlSocket /tmp/x already exists, disabling multiplexing", "devbox").Category; got != SshErrorAlreadyExists {
		t.Errorf("exists category = %s", got)
	}
}

func TestSanitizeSshOutput(t *testing.T) {
	filtered := SanitizeSshOutput("Passphrase needed\nerror one\ntoken=abc")
	if filtered != "error one" {
		t.Fatalf("filtered = %q", filtered)
	}
	if got := utf16Len(SanitizeSshOutput(strings.Repeat("x", 800))); got != 500 {
		t.Fatalf("truncated length = %d", got)
	}
}

func TestMasterLifecycleStartsReusesAndExits(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("master lifecycle test skipped on win32")
	}
	fake := installFakeSsh(t)
	defer fake.Cleanup()
	m, err := NewSshMaster(SshMasterOptions{Destination: "devbox", SSHBinary: fake.Bin})
	if err != nil {
		t.Fatalf("NewSshMaster: %v", err)
	}
	if m.Check() {
		t.Fatal("check should be false before ensure")
	}
	if err := m.Ensure(); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if !m.Check() {
		t.Fatal("check should be true after ensure")
	}
	if err := m.Ensure(); err != nil {
		t.Fatalf("second ensure: %v", err)
	}
	log := fake.ReadLog()
	fCount := 0
	for _, line := range strings.Split(log, "\n") {
		if containsField(line, "-fN") {
			fCount++
		}
	}
	if fCount != 1 {
		t.Fatalf("expected one master spawn, got %d: %s", fCount, log)
	}
	if !strings.Contains(log, "ControlMaster=yes") || !strings.Contains(log, "ExitOnForwardFailure=yes") {
		t.Fatalf("master args incomplete: %s", log)
	}
	socketDir := filepath.Dir(m.SocketPath)
	info, err := os.Stat(socketDir)
	if err != nil {
		t.Fatalf("stat socket dir: %v", err)
	}
	if info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("socket dir mode %o", info.Mode().Perm())
	}
	_ = m.Exit()
	if m.Check() {
		t.Fatal("check should be false after exit")
	}
	if !strings.Contains(fake.ReadLog(), "-O exit") {
		t.Fatal("log should record -O exit")
	}
}

func TestMasterRemovesStaleSocket(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("master lifecycle test skipped on win32")
	}
	fake := installFakeSsh(t)
	defer fake.Cleanup()
	m, err := NewSshMaster(SshMasterOptions{Destination: "devbox", SSHBinary: fake.Bin})
	if err != nil {
		t.Fatalf("NewSshMaster: %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(m.SocketPath), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	listener, err := net.Listen("unix", m.SocketPath)
	if err != nil {
		t.Fatalf("listen unix: %v", err)
	}
	defer listener.Close()
	info, err := os.Lstat(m.SocketPath)
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		t.Fatalf("expected unix socket at %s", m.SocketPath)
	}
	if err := m.Ensure(); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if _, err := os.Stat(m.SocketPath); !os.IsNotExist(err) {
		t.Fatalf("stale socket should be removed, stat err=%v", err)
	}
	if !m.Check() {
		t.Fatal("check should be true after reconnect")
	}
	_ = m.Exit()
}

func TestMasterReportsAuthErrorAndRetries(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("master lifecycle test skipped on win32")
	}
	fake := installFakeSsh(t)
	defer fake.Cleanup()
	m, err := NewSshMaster(SshMasterOptions{Destination: "devbox", SSHBinary: fake.Bin})
	if err != nil {
		t.Fatalf("NewSshMaster: %v", err)
	}
	_ = os.Setenv("FAKE_SSH_ENSURE_FAIL", "Permission denied (publickey).")
	err = m.Ensure()
	var masterErr *SshMasterError
	if !errors.As(err, &masterErr) || masterErr.Category != SshErrorAuth {
		t.Fatalf("expected auth error, got %v", err)
	}
	_ = os.Unsetenv("FAKE_SSH_ENSURE_FAIL")
	if err := m.Ensure(); err != nil {
		t.Fatalf("retry ensure: %v", err)
	}
	if !m.Check() {
		t.Fatal("check should be true after retry")
	}
	_ = m.Exit()
}

func TestMasterTreatsExistingSocketAsAlive(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("master lifecycle test skipped on win32")
	}
	fake := installFakeSsh(t)
	defer fake.Cleanup()
	m, err := NewSshMaster(SshMasterOptions{Destination: "devbox", SSHBinary: fake.Bin})
	if err != nil {
		t.Fatalf("NewSshMaster: %v", err)
	}
	if err := m.Ensure(); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if err := m.Ensure(); err != nil {
		t.Fatalf("second ensure: %v", err)
	}
	fCount := 0
	for _, line := range strings.Split(fake.ReadLog(), "\n") {
		if containsField(line, "-fN") {
			fCount++
		}
	}
	if fCount != 1 {
		t.Fatalf("expected one master spawn, got %d", fCount)
	}
	_ = m.Exit()
}

func TestChannelTruncatesUTF8AtByteLimit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("master lifecycle test skipped on win32")
	}
	fake := installFakeSsh(t)
	defer fake.Cleanup()
	m, err := NewSshMaster(SshMasterOptions{Destination: "devbox", SSHBinary: fake.Bin})
	if err != nil {
		t.Fatalf("NewSshMaster: %v", err)
	}
	command := `i=0; while [ $i -lt 100 ]; do printf 'é'; i=$((i+1)); done`
	result := m.Channel(command, SshChannelOptions{MaxBytes: 10})
	if result.Stdout != "ééééé" {
		t.Fatalf("stdout = %q", result.Stdout)
	}
	if !result.StdoutTruncated {
		t.Fatal("stdout should be marked truncated")
	}
	if strings.Contains(result.Stdout, "\uFFFD") {
		t.Fatal("stdout must not contain replacement characters")
	}
}

func TestMasterStartupSerializedAcrossInstances(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("master lifecycle test skipped on win32")
	}
	fake := installFakeSsh(t)
	defer fake.Cleanup()
	first, err := NewSshMaster(SshMasterOptions{Destination: "devbox", SSHBinary: fake.Bin})
	if err != nil {
		t.Fatalf("NewSshMaster: %v", err)
	}
	second, err := NewSshMaster(SshMasterOptions{Destination: "devbox", SSHBinary: fake.Bin})
	if err != nil {
		t.Fatalf("NewSshMaster: %v", err)
	}
	errCh := make(chan error, 2)
	go func() { errCh <- first.Ensure() }()
	go func() { errCh <- second.Ensure() }()
	for i := 0; i < 2; i++ {
		if err := <-errCh; err != nil {
			t.Fatalf("ensure: %v", err)
		}
	}
	masters := 0
	for _, line := range strings.Split(fake.ReadLog(), "\n") {
		if containsField(line, "-fN") {
			masters++
		}
	}
	if masters != 1 {
		t.Fatalf("expected one master spawn, got %d", masters)
	}
	_ = first.Exit()
}

func TestWindowsSpawnsNothing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("master lifecycle test skipped on win32")
	}
	fake := installFakeSsh(t)
	defer fake.Cleanup()
	m, err := NewSshMaster(SshMasterOptions{Destination: "devbox", SSHBinary: fake.Bin, Platform: "win32"})
	if err != nil {
		t.Fatalf("NewSshMaster: %v", err)
	}
	if err := m.Ensure(); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	if m.Check() {
		t.Fatal("check should be false on win32")
	}
	_ = m.Exit()
	if fake.ReadLog() != "" {
		t.Fatalf("win32 must not spawn ssh: %s", fake.ReadLog())
	}
}
