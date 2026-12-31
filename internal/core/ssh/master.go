// 文件用途：面向单个 SSH 目标的 ControlMaster 连接复用：目标校验、控制 socket
// 选址与私有目录、端口转发参数、失败分类、限字节输出与 master 生命周期。
// 控制 socket 本身相当于凭据，只放在当前用户私有（0700）目录里。
// 来源：core/ssh/master.ts
package ssh

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// DefaultControlPersistSeconds 是 master 空闲后保持连接的秒数。
const DefaultControlPersistSeconds = 600

// SocketPathBudget 是控制 socket 路径长度的上限（含临时后缀，按 macOS sun_path）。
const SocketPathBudget = 102

type SocketLocation struct {
	Dir        string
	SocketPath string
}

type ChooseSocketOptions struct {
	Destination string
	UID         *int
	Env         map[string]string
	Platform    string
}

var (
	// controlCharRe 匹配控制字符；quotePosix 与参数校验都拒绝它们。
	controlCharRe = regexp.MustCompile("[\x00-\x1f\x7f]")
	// whitespaceOrControlRe 对应 JS 的 /[\s\u0000-\u001f\u007f]/（含 Unicode 空白）。
	whitespaceOrControlRe = regexp.MustCompile(`[\s\x{0085}\x{00a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}\x00-\x1f\x7f]`)
	slugUnsafeRe          = regexp.MustCompile(`[^A-Za-z0-9._-]`)
	digitsRe              = regexp.MustCompile(`^\d+$`)
	newlineRe             = regexp.MustCompile(`\r?\n`)
	secretLineRe          = regexp.MustCompile(`(?i)password|passphrase|token`)
	authFailureRe         = regexp.MustCompile(`(?i)Permission denied|No more authentication methods`)
	hostKeyFailureRe      = regexp.MustCompile(`(?i)Host key verification failed|REMOTE HOST IDENTIFICATION HAS CHANGED`)
	socketExistsRe        = regexp.MustCompile(`ControlSocket .*already exists`)
	networkFailureRe      = regexp.MustCompile(`(?i)Connection timed out|Could not resolve hostname|Connection refused|No route to host|Network is unreachable|Operation timed out`)
)

// SupportsControlMaster 报告该平台能否复用 SSH 连接（Windows 不支持）。
func SupportsControlMaster(platform string) bool {
	return platform != "win32" && platform != "windows"
}

// ValidateDestination 校验 ssh 目标：任何看起来像选项或能夹带控制字符的值
// 直接拒绝，而不是转义。
func ValidateDestination(destination string) (string, error) {
	if len(destination) == 0 {
		return "", &SshDestinationError{Message: "SSH destination is empty."}
	}
	if strings.HasPrefix(destination, "-") {
		return "", &SshDestinationError{Message: fmt.Sprintf("Invalid SSH destination: %s (must not start with '-').", destination)}
	}
	if whitespaceOrControlRe.MatchString(destination) {
		return "", &SshDestinationError{Message: "Invalid SSH destination: whitespace and control characters are not allowed."}
	}
	return destination, nil
}

// DestinationSlug 把目标名转成可放入文件名的形式。
func DestinationSlug(destination string) string {
	return slugUnsafeRe.ReplaceAllString(destination, "_")
}

// DestinationHash 返回按用户与目标区分的 12 位 sha256 前缀。
func DestinationHash(destination string, uid int) string {
	sum := sha256.Sum256([]byte(strconv.Itoa(uid) + "\x00" + destination))
	return hex.EncodeToString(sum[:])[:12]
}

// SocketPathFits 报告 dir/fileName 加上 OpenSSH 绑定时追加的临时后缀是否仍
// 在 sun_path 预算内。
func SocketPathFits(dir, fileName string) bool {
	full := dir + "/" + fileName
	return len(full)+1+16 < SocketPathBudget
}

// SocketDirCandidates 按优先级给出控制 socket 目录候选。
func SocketDirCandidates(env map[string]string, uid int) []string {
	dirs := []string{}
	if runtimeDir := env["XDG_RUNTIME_DIR"]; runtimeDir != "" {
		dirs = append(dirs, filepath.Join(runtimeDir, "tnt", "ssh"))
	}
	home := env["HOME"]
	if home == "" {
		if h, err := os.UserHomeDir(); err == nil {
			home = h
		}
	}
	tntHome := env["TNT_HOME"]
	if tntHome == "" {
		tntHome = filepath.Join(home, ".tnt")
	}
	dirs = append(dirs, filepath.Join(tntHome, "run", "ssh"))
	dirs = append(dirs, filepath.Join(os.TempDir(), "tnt-ssh-"+strconv.Itoa(uid)))
	// macOS 的 TMPDIR 很长，常常超出 sun_path 预算；/tmp 是系统提供的短路径兜底。
	if runtime.GOOS != "windows" {
		dirs = append(dirs, filepath.Join("/tmp", "tnt-ssh-"+strconv.Itoa(uid)))
	}
	return dirs
}

// ChooseSocketLocation 选出第一个能容纳控制 socket 路径的目录。
func ChooseSocketLocation(options ChooseSocketOptions) (SocketLocation, error) {
	uid := currentUID()
	if options.UID != nil {
		uid = *options.UID
	}
	env := options.Env
	if env == nil {
		env = osEnvironMap()
	}
	fileName := DestinationSlug(options.Destination) + "-" + DestinationHash(options.Destination, uid) + ".sock"
	for _, dir := range SocketDirCandidates(env, uid) {
		if SocketPathFits(dir, fileName) {
			return SocketLocation{Dir: dir, SocketPath: filepath.Join(dir, fileName)}, nil
		}
	}
	return SocketLocation{}, &SshMasterError{
		Category: SshErrorUnknown,
		Message:  "No directory short enough for the SSH control socket; set XDG_RUNTIME_DIR or TNT_HOME to a shorter path.",
	}
}

// currentUID 返回进程 uid；没有 getuid 的平台（Windows）按 TS 回退为 0。
func currentUID() int {
	if uid := os.Getuid(); uid >= 0 {
		return uid
	}
	return 0
}

// fileUID 从 os.FileInfo 读取属主 uid。Go 的 Stat_t 在 Windows 上没有 Uid 字段，
// 这里用反射取值，取不到时报告 false（跳过属主检查）。
func fileUID(info os.FileInfo) (int, bool) {
	v := reflect.ValueOf(info.Sys())
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return 0, false
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return 0, false
	}
	field := v.FieldByName("Uid")
	if !field.IsValid() {
		return 0, false
	}
	switch field.Kind() {
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return int(field.Uint()), true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return int(field.Int()), true
	}
	return 0, false
}

// PreparePrivateDir 以 0700 创建 socket 目录，并拒绝符号链接、他人所有或
// 组/其他用户可访问的目录。
func PreparePrivateDir(dir string, uid ...int) error {
	expectedUID := currentUID()
	if len(uid) > 0 {
		expectedUID = uid[0]
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return &SshMasterError{
			Category: SshErrorUnknown,
			Message:  fmt.Sprintf("Could not create SSH socket directory %s: %s", dir, err.Error()),
		}
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return &SshMasterError{
			Category: SshErrorUnknown,
			Message:  fmt.Sprintf("Could not inspect SSH socket directory %s: %s", dir, err.Error()),
		}
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return &SshMasterError{
			Category: SshErrorUnknown,
			Message:  fmt.Sprintf("SSH socket directory %s is not a real directory.", dir),
		}
	}
	if actual, ok := fileUID(info); ok && actual != expectedUID {
		return &SshMasterError{
			Category: SshErrorUnknown,
			Message:  fmt.Sprintf("SSH socket directory %s is not owned by the current user.", dir),
		}
	}
	if info.Mode().Perm()&0o077 != 0 {
		return &SshMasterError{
			Category: SshErrorUnknown,
			Message:  fmt.Sprintf("SSH socket directory %s must be private (mode 0700).", dir),
		}
	}
	return nil
}

// NormalizeForwardSpec 校验端口转发规格；缺省绑定地址时补 127.0.0.1。
func NormalizeForwardSpec(spec string) (string, error) {
	if len(spec) == 0 || whitespaceOrControlRe.MatchString(spec) || strings.HasPrefix(spec, "-") {
		return "", &SshDestinationError{Message: "Invalid port forward: " + spec}
	}
	if strings.HasPrefix(spec, "[") {
		return spec, nil
	}
	parts := strings.Split(spec, ":")
	if len(parts) == 3 && digitsRe.MatchString(parts[0]) {
		return "127.0.0.1:" + spec, nil
	}
	return spec, nil
}

// QuotePosix 用单引号包住参数，内部单引号转成 '\”。
func QuotePosix(value string) (string, error) {
	if controlCharRe.MatchString(value) {
		return "", &SshDestinationError{Message: "Paths with control characters are not allowed."}
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'", nil
}

// SanitizeSshOutput 过滤含口令/token 的行，去首尾空白并截断到 maxChars。
func SanitizeSshOutput(text string, maxChars ...int) string {
	limit := 500
	if len(maxChars) > 0 {
		limit = maxChars[0]
	}
	lines := newlineRe.Split(text, -1)
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		if secretLineRe.MatchString(line) {
			continue
		}
		kept = append(kept, line)
	}
	trimmed := strings.TrimSpace(strings.Join(kept, "\n"))
	return truncateUTF16(trimmed, limit)
}

// truncateUTF16 按 JS 字符串长度（UTF-16 码元）截断。
func truncateUTF16(s string, limit int) string {
	if utf16Len(s) <= limit {
		return s
	}
	units := utf16.Encode([]rune(s))
	return string(utf16.Decode(units[:limit]))
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// ClassifiedSshFailure 是带分类的 SSH 失败说明。
type ClassifiedSshFailure struct {
	Category SshErrorCategory
	Message  string
	Detail   string
}

// ClassifySshFailure 把 ssh stderr 归类成可行动的提示。
func ClassifySshFailure(stderr, destination string) ClassifiedSshFailure {
	detail := SanitizeSshOutput(stderr)
	if authFailureRe.MatchString(detail) {
		return ClassifiedSshFailure{
			Category: SshErrorAuth,
			Detail:   detail,
			Message:  fmt.Sprintf("SSH authentication to %s failed. Run 'ssh %s' once in your terminal to log in, or add your key to ssh-agent.", destination, destination),
		}
	}
	if hostKeyFailureRe.MatchString(detail) {
		return ClassifiedSshFailure{
			Category: SshErrorHostKey,
			Detail:   detail,
			Message:  fmt.Sprintf("SSH host key verification failed for %s:\n%s", destination, detail),
		}
	}
	if socketExistsRe.MatchString(detail) {
		return ClassifiedSshFailure{
			Category: SshErrorAlreadyExists,
			Detail:   detail,
			Message:  fmt.Sprintf("SSH control socket for %s already exists.", destination),
		}
	}
	if networkFailureRe.MatchString(detail) {
		return ClassifiedSshFailure{
			Category: SshErrorNetwork,
			Detail:   detail,
			Message:  fmt.Sprintf("Could not connect to %s: %s", destination, detail),
		}
	}
	message := fmt.Sprintf("SSH connection to %s failed.", destination)
	if detail != "" {
		message = fmt.Sprintf("SSH connection to %s failed: %s", destination, detail)
	}
	return ClassifiedSshFailure{Category: SshErrorUnknown, Detail: detail, Message: message}
}

// SshMasterOptions 是 NewSshMaster 可选项；数值字段为 0 时取 TS 侧的默认值。
type SshMasterOptions struct {
	Destination           string
	Platform              string
	Env                   map[string]string
	UID                   *int
	SSHBinary             string
	LocalForwards         []string
	RemoteForwards        []string
	ControlPersistSeconds int
	ConnectTimeoutSeconds int
	EnsureTimeoutMs       int
	StrictHostKeyChecking string
}

// SshRunResult 是一次 ssh 调用的结果；Code 为 nil 表示进程被信号结束或未启动。
type SshRunResult struct {
	Code            *int
	Stdout          string
	Stderr          string
	TimedOut        bool
	StdoutTruncated bool
	StderrTruncated bool
}

// byteLimitedOutput 是带上限的输出缓冲；超过上限后只标记 truncated。
type byteLimitedOutput struct {
	buf       bytes.Buffer
	bytes     int
	maxBytes  int
	truncated bool
}

func newByteLimitedOutput(maxBytes int) *byteLimitedOutput {
	return &byteLimitedOutput{maxBytes: maxBytes}
}

func (b *byteLimitedOutput) push(chunk []byte) {
	if len(chunk) == 0 {
		return
	}
	if b.bytes >= b.maxBytes {
		b.truncated = true
		return
	}
	room := b.maxBytes - b.bytes
	if len(chunk) > room {
		b.buf.Write(chunk[:room])
		b.bytes += room
		b.truncated = true
		return
	}
	b.buf.Write(chunk)
	b.bytes += len(chunk)
}

// Write 让缓冲可以直接作为 exec.Cmd 的 Stdout/Stderr。
func (b *byteLimitedOutput) Write(p []byte) (int, error) {
	b.push(p)
	return len(p), nil
}

// Text 只解码完整的多字节序列，避免截断处的半个字符变成 U+FFFD。
func (b *byteLimitedOutput) Text() string {
	data := b.buf.Bytes()
	for i := 1; i <= 3 && i <= len(data); i++ {
		c := data[len(data)-i]
		if c < 0x80 {
			break
		}
		if utf8.RuneStart(c) {
			if !utf8.FullRune(data[len(data)-i:]) {
				data = data[:len(data)-i]
			}
			break
		}
	}
	return string(data)
}

// SshChannelOptions 是一次通道命令的参数。
type SshChannelOptions struct {
	TimeoutMs int
	Input     []byte
	MaxBytes  int
}

// SshMaster 管理一个目标的 ControlMaster 连接。
type SshMaster struct {
	env             map[string]string
	ensuring        *ensureCall
	Destination     string
	SocketPath      string
	SSHBinary       string
	socketDir       string
	platform        string
	strictHostKey   string
	localForwards   []string
	remoteForwards  []string
	uid             int
	controlPersist  int
	connectTimeout  int
	ensureTimeoutMs int
	ensureMu        sync.Mutex
	ControlMaster   bool
	inheritEnv      bool
}

// ensureCall 让并发 Ensure 共享同一次启动尝试与它的结果。
type ensureCall struct {
	done chan struct{}
	err  error
}

// NewSshMaster 校验目标与转发规格并准备 socket 路径。
func NewSshMaster(options SshMasterOptions) (*SshMaster, error) {
	destination, err := ValidateDestination(options.Destination)
	if err != nil {
		return nil, err
	}
	platform := options.Platform
	if platform == "" {
		platform = runtime.GOOS
	}
	env := options.Env
	inheritEnv := env == nil
	if env == nil {
		env = osEnvironMap()
	}
	uid := currentUID()
	if options.UID != nil {
		uid = *options.UID
	}
	sshBinary := options.SSHBinary
	if sshBinary == "" {
		sshBinary = "ssh"
	}
	m := &SshMaster{
		Destination:     destination,
		platform:        platform,
		env:             env,
		inheritEnv:      inheritEnv,
		uid:             uid,
		SSHBinary:       sshBinary,
		ControlMaster:   SupportsControlMaster(platform),
		controlPersist:  options.ControlPersistSeconds,
		connectTimeout:  options.ConnectTimeoutSeconds,
		ensureTimeoutMs: options.EnsureTimeoutMs,
		strictHostKey:   options.StrictHostKeyChecking,
	}
	if m.controlPersist == 0 {
		m.controlPersist = DefaultControlPersistSeconds
	}
	if m.connectTimeout == 0 {
		m.connectTimeout = 10
	}
	if m.ensureTimeoutMs == 0 {
		m.ensureTimeoutMs = 15000
	}
	if m.strictHostKey == "" {
		m.strictHostKey = "accept-new"
	}
	for _, spec := range options.LocalForwards {
		normalized, err := NormalizeForwardSpec(spec)
		if err != nil {
			return nil, err
		}
		m.localForwards = append(m.localForwards, normalized)
	}
	for _, spec := range options.RemoteForwards {
		normalized, err := NormalizeForwardSpec(spec)
		if err != nil {
			return nil, err
		}
		m.remoteForwards = append(m.remoteForwards, normalized)
	}
	if m.ControlMaster {
		location, err := ChooseSocketLocation(ChooseSocketOptions{
			Destination: m.Destination,
			UID:         &m.uid,
			Env:         m.env,
			Platform:    m.platform,
		})
		if err != nil {
			return nil, err
		}
		m.socketDir = location.Dir
		m.SocketPath = location.SocketPath
	}
	return m, nil
}

func (m *SshMaster) baseArgs(controlMasterMode string) []string {
	args := []string{}
	if m.ControlMaster && m.SocketPath != "" {
		args = append(args,
			"-o", "ControlMaster="+controlMasterMode,
			"-o", "ControlPath="+m.SocketPath,
			"-o", "ControlPersist="+strconv.Itoa(m.controlPersist),
		)
	}
	args = append(args,
		"-o", "BatchMode=yes",
		"-o", "ConnectTimeout="+strconv.Itoa(m.connectTimeout),
		"-o", "ServerAliveInterval=30",
		"-o", "ServerAliveCountMax=3",
		"-o", "StrictHostKeyChecking="+m.strictHostKey,
		"-o", "LogLevel=ERROR",
	)
	return args
}

func (m *SshMaster) addForwardArgs(args []string) []string {
	for _, forward := range m.localForwards {
		args = append(args, "-L", forward)
	}
	for _, forward := range m.remoteForwards {
		args = append(args, "-R", forward)
	}
	return args
}

// ChannelArgs 返回共享连接上一条通道的参数。
func (m *SshMaster) ChannelArgs(remoteCommand string) []string {
	args := append([]string{"-T"}, m.baseArgs("auto")...)
	// 复用的 master 已经持有转发；只有独立连接（没有 ControlMaster）才自己带。
	if !m.ControlMaster {
		args = m.addForwardArgs(args)
	}
	args = append(args, m.Destination, remoteCommand)
	return args
}

func (m *SshMaster) masterArgs() []string {
	args := append([]string{"-fN"}, m.baseArgs("yes")...)
	args = append(args, "-o", "ExitOnForwardFailure=yes")
	args = m.addForwardArgs(args)
	args = append(args, m.Destination)
	return args
}

// runCommand 启动 ssh 并等待其结束；超时会杀掉进程并置 TimedOut。
func (m *SshMaster) runCommand(args []string, timeoutMs int, stdout, stderr *byteLimitedOutput, stdin []byte, withStdin bool) (code *int, timedOut bool) {
	cmd := exec.Command(m.SSHBinary, args...)
	cmd.Env = m.execEnv()
	if stdout != nil {
		cmd.Stdout = stdout
	}
	if stderr != nil {
		cmd.Stderr = stderr
	}
	if withStdin {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	if err := cmd.Start(); err != nil {
		if stderr != nil {
			stderr.push([]byte(err.Error()))
		}
		return nil, false
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	var waitErr error
	if timeoutMs > 0 {
		timer := time.NewTimer(time.Duration(timeoutMs) * time.Millisecond)
		defer timer.Stop()
		select {
		case waitErr = <-waitCh:
		case <-timer.C:
			timedOut = true
			_ = cmd.Process.Kill()
			waitErr = <-waitCh
		}
	} else {
		waitErr = <-waitCh
	}
	if waitErr == nil {
		zero := 0
		return &zero, timedOut
	}
	var exitErr *exec.ExitError
	if errors.As(waitErr, &exitErr) {
		if exitCode := exitErr.ExitCode(); exitCode >= 0 {
			return &exitCode, timedOut
		}
	}
	return nil, timedOut
}

func (m *SshMaster) runSsh(args []string, timeoutMs int) SshRunResult {
	stdout := newByteLimitedOutput(64_000)
	stderr := newByteLimitedOutput(64_000)
	code, timedOut := m.runCommand(args, timeoutMs, stdout, stderr, nil, false)
	return SshRunResult{
		Code:            code,
		Stdout:          stdout.Text(),
		Stderr:          stderr.Text(),
		TimedOut:        timedOut,
		StdoutTruncated: stdout.truncated,
		StderrTruncated: stderr.truncated,
	}
}

// Channel 在共享连接上执行一条短命令并收集输出；远端命令作为单个参数传递，
// 调用方负责 POSIX 引用。
func (m *SshMaster) Channel(remoteCommand string, options SshChannelOptions) SshRunResult {
	maxBytes := options.MaxBytes
	if maxBytes == 0 {
		maxBytes = 4 * 1024 * 1024
	}
	timeoutMs := options.TimeoutMs
	if timeoutMs == 0 {
		timeoutMs = 30000
	}
	stdout := newByteLimitedOutput(maxBytes)
	stderr := newByteLimitedOutput(64_000)
	code, timedOut := m.runCommand(m.ChannelArgs(remoteCommand), timeoutMs, stdout, stderr, options.Input, true)
	return SshRunResult{
		Code:            code,
		Stdout:          stdout.Text(),
		Stderr:          stderr.Text(),
		TimedOut:        timedOut,
		StdoutTruncated: stdout.truncated,
		StderrTruncated: stderr.truncated,
	}
}

type sshProbeResult struct {
	alive    bool
	timedOut bool
}

func (m *SshMaster) probe() sshProbeResult {
	if !m.ControlMaster || m.SocketPath == "" {
		return sshProbeResult{}
	}
	result := m.runSsh([]string{
		"-O", "check",
		"-o", "ControlPath=" + m.SocketPath,
		"-o", "BatchMode=yes",
		"-o", "LogLevel=ERROR",
		m.Destination,
	}, 5000)
	alive := result.Code != nil && *result.Code == 0
	return sshProbeResult{alive: alive, timedOut: result.TimedOut && !alive}
}

// Check 是只读存活探测，绝不发起连接。
func (m *SshMaster) Check() bool {
	return m.probe().alive
}

// acquireSocketLock 用锁文件串行化同一 socket 上的 master 启动，避免两个 TNT
// 实例互相删掉对方刚建好的控制 socket。
func (m *SshMaster) acquireSocketLock() (func(), error) {
	if m.SocketPath == "" {
		return func() {}, nil
	}
	lockPath := m.SocketPath + ".lock"
	deadline := time.Now().Add(time.Duration(m.ensureTimeoutMs) * time.Millisecond)
	for {
		file, err := os.OpenFile(lockPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			_, _ = file.WriteString(strconv.Itoa(os.Getpid()))
			_ = file.Close()
			return func() { _ = os.Remove(lockPath) }, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, &SshMasterError{
				Category: SshErrorUnknown,
				Message:  fmt.Sprintf("Could not lock SSH control socket %s: %s", m.SocketPath, err.Error()),
			}
		}
		if info, statErr := os.Stat(lockPath); statErr == nil {
			if time.Since(info.ModTime()) > time.Duration(m.ensureTimeoutMs)*2*time.Millisecond {
				_ = os.Remove(lockPath)
				continue
			}
		} else {
			// 持锁方在 open 与 stat 之间已释放锁，重试。
			continue
		}
		if !time.Now().Before(deadline) {
			return nil, &SshMasterError{
				Category: SshErrorUnknown,
				Message:  fmt.Sprintf("Timed out waiting for another process to start the SSH connection to %s.", m.Destination),
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func (m *SshMaster) cleanupStaleSocket() error {
	if m.SocketPath == "" {
		return nil
	}
	info, err := os.Lstat(m.SocketPath)
	if err != nil {
		return nil
	}
	if info.Mode()&os.ModeSocket == 0 {
		return &SshMasterError{
			Category: SshErrorUnknown,
			Message:  fmt.Sprintf("Refusing to remove %s: it is not an SSH control socket.", m.SocketPath),
		}
	}
	if actual, ok := fileUID(info); ok && actual != m.uid {
		return &SshMasterError{
			Category: SshErrorUnknown,
			Message:  fmt.Sprintf("Refusing to remove %s: it is not owned by the current user.", m.SocketPath),
		}
	}
	if err := os.Remove(m.SocketPath); err != nil {
		return &SshMasterError{
			Category: SshErrorUnknown,
			Message:  fmt.Sprintf("Could not remove stale SSH control socket %s: %s", m.SocketPath, err.Error()),
		}
	}
	return nil
}

// Ensure 确保 master 可达；并发调用共享同一次尝试，失败的尝试不缓存。
func (m *SshMaster) Ensure() error {
	if !m.ControlMaster {
		return nil
	}
	m.ensureMu.Lock()
	if call := m.ensuring; call != nil {
		m.ensureMu.Unlock()
		<-call.done
		return call.err
	}
	call := &ensureCall{done: make(chan struct{})}
	m.ensuring = call
	m.ensureMu.Unlock()

	call.err = m.doEnsure()

	m.ensureMu.Lock()
	m.ensuring = nil
	m.ensureMu.Unlock()
	close(call.done)
	return call.err
}

func (m *SshMaster) doEnsure() error {
	if m.Check() {
		return nil
	}
	if m.socketDir != "" {
		if err := PreparePrivateDir(m.socketDir, m.uid); err != nil {
			return err
		}
	}
	release, err := m.acquireSocketLock()
	if err != nil {
		return err
	}
	defer release()

	probe := m.probe()
	if probe.alive {
		return nil
	}
	if probe.timedOut {
		return &SshMasterError{
			Category: SshErrorNetwork,
			Message:  fmt.Sprintf("Timed out checking the SSH control socket for %s.", m.Destination),
		}
	}
	if err := m.cleanupStaleSocket(); err != nil {
		return err
	}
	result := m.runSsh(m.masterArgs(), m.ensureTimeoutMs)
	if result.Code != nil && *result.Code == 0 {
		return nil
	}
	if socketExistsRe.MatchString(result.Stderr) && m.Check() {
		return nil
	}
	if result.TimedOut {
		return &SshMasterError{
			Category: SshErrorNetwork,
			Message:  fmt.Sprintf("Timed out starting the SSH connection to %s.", m.Destination),
		}
	}
	classified := ClassifySshFailure(result.Stderr, m.Destination)
	return &SshMasterError{Category: classified.Category, Message: classified.Message}
}

func (m *SshMaster) controlCommand(command string) []string {
	return []string{
		"-O", command,
		"-o", "ControlPath=" + m.SocketPath,
		"-o", "BatchMode=yes",
		"-o", "LogLevel=ERROR",
		m.Destination,
	}
}

// Exit 关闭 master；失败忽略，因为 socket 可能已经不在了。
func (m *SshMaster) Exit() error {
	if !m.ControlMaster || m.SocketPath == "" {
		return nil
	}
	m.runSsh(m.controlCommand("exit"), 5000)
	return nil
}

// ExitSync 是进程退出处理器可用的同步版本。
func (m *SshMaster) ExitSync() {
	if !m.ControlMaster || m.SocketPath == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, m.SSHBinary, m.controlCommand("exit")...)
	cmd.Env = m.execEnv()
	if err := cmd.Run(); err != nil {
		// master 已经不在，忽略。
		return
	}
}

// execEnv 在未显式传入 env 时沿用进程当前环境（对应 TS 的 process.env 活引用）。
func (m *SshMaster) execEnv() []string {
	if m.inheritEnv {
		return os.Environ()
	}
	return envList(m.env)
}

func osEnvironMap() map[string]string {
	env := map[string]string{}
	for _, entry := range os.Environ() {
		if key, value, ok := strings.Cut(entry, "="); ok {
			env[key] = value
		}
	}
	return env
}

func envList(env map[string]string) []string {
	list := make([]string, 0, len(env))
	for key, value := range env {
		list = append(list, key+"="+value)
	}
	return list
}
