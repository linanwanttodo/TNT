// 更新服务：检查 GitHub Releases 新版本，按开关自动运行安装脚本并重启；
// 重启参数只从捕获的解析结果白名单重建，避免参数注入。
//
// 来源：core/services/UpdateService.ts
package services

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/startup"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

var devVersionPattern = regexp.MustCompile(`-dev\b`)

// ShouldCheckForUpdates 判断是否应检查更新（dev 构建不检查）。
func ShouldCheckForUpdates(currentVersion string) bool {
	return !devVersionPattern.MatchString(currentVersion)
}

// AutoUpdateDecision 是自动更新决策输入。
type AutoUpdateDecision struct {
	Status             string
	AutoUpdate         bool
	IsUpdateAvailable  bool
	AlreadyAutoUpdated bool
}

// FirstFatalStderrLine 返回 npm 输出中第一条失败行。
func FirstFatalStderrLine(stderr string) *string {
	for _, line := range strings.Split(stderr, "\n") {
		lower := strings.ToLower(strings.TrimSpace(line))
		if lower == "" || strings.Contains(lower, "debugger") || strings.Contains(lower, "npm warn") {
			continue
		}
		value := line
		return &value
	}
	return nil
}

// ShouldAutoUpdate 汇总所有自动更新门禁。
func ShouldAutoUpdate(decision AutoUpdateDecision) bool {
	return decision.AutoUpdate && decision.IsUpdateAvailable && decision.Status != "updating" && !decision.AlreadyAutoUpdated
}

// CliLaunchSpec 是重启时要复现的解析结果。
type CliLaunchSpec struct {
	Command         *string
	Options         map[string]any
	DeclaredOptions []string
	Operands        []string
}

var (
	capturedLaunchSpecMu sync.Mutex
	capturedLaunchSpec   *CliLaunchSpec
)

// CaptureCliLaunchSpec 记录本次 CLI 解析结果。
func CaptureCliLaunchSpec(spec CliLaunchSpec) {
	capturedLaunchSpecMu.Lock()
	defer capturedLaunchSpecMu.Unlock()
	copied := spec
	capturedLaunchSpec = &copied
}

// GetCapturedCliLaunchSpec 返回已捕获的解析结果。
func GetCapturedCliLaunchSpec() *CliLaunchSpec {
	capturedLaunchSpecMu.Lock()
	defer capturedLaunchSpecMu.Unlock()
	return capturedLaunchSpec
}

type restartFlagSpec struct {
	attribute     string
	spelling      string
	kind          string
	emitWhenFalse bool
}

var restartFlags = []restartFlagSpec{
	{"config", "--config", "value", false},
	{"org", "--org", "value", false},
	{"readonly", "--readonly", "flag", false},
	{"auto", "--auto", "flag", false},
	{"permissionMode", "--permission-mode", "value", false},
	{"dangerouslySkipPermissions", "--dangerously-skip-permissions", "flag", false},
	{"mode", "--mode", "value", false},
	{"trustProject", "--trust-project", "flag", false},
	{"verbose", "--verbose", "flag", false},
	{"betaStatusTool", "--beta-status-tool", "flag", false},
	{"rule", "--rule", "list", false},
	{"mcp", "--mcp", "list", false},
	{"model", "--model", "list", false},
	{"prompt", "--prompt", "list", false},
	{"allow", "--allow", "list", false},
	{"ask", "--ask", "list", false},
	{"exclude", "--exclude", "list", false},
	{"agent", "--agent", "value", false},
	{"print", "--print", "flag", false},
	{"format", "--format", "value", false},
	{"silent", "--silent", "flag", false},
	{"outputSchema", "--output-schema", "value", false},
	{"requestTimeout", "--request-timeout", "value", false},
	{"resume", "--resume", "flag", false},
	{"fork", "--fork", "value", false},
	{"maxSteps", "--max-steps", "value", false},
	{"acp", "--acp", "flag", false},
	{"acpWorker", "--acp-worker", "flag", false},
	{"sessionId", "--session-id", "value", false},
	{"sessionCwd", "--session-cwd", "value", false},
	{"json", "--json", "flag", false},
	{"timeout", "--timeout", "value", false},
	{"port", "--port", "value", false},
	{"host", "--host", "value", false},
	{"id", "--id", "value", false},
	{"betaUploadArtifactTool", "--beta-upload-artifact-tool", "flag", false},
	{"resumeSession", "--resume-session", "flag", false},
	{"base", "--base", "value", false},
	{"uncommitted", "--uncommitted", "flag", false},
	{"commit", "--commit", "value", false},
	{"range", "--range", "value", false},
	{"fix", "--fix", "flag", false},
	{"patch", "--patch", "flag", false},
	{"failFast", "--fail-fast", "flag", false},
	{"reviewAgents", "--review-agents", "list", false},
	{"reviewModel", "--review-model", "value", false},
}

func isSafeFlagValue(value string) bool {
	return value != "" && !strings.HasPrefix(value, "-")
}

func safeScalar(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		if isSafeFlagValue(typed) {
			return typed, true
		}
	case int:
		text := fmt.Sprint(typed)
		return text, isSafeFlagValue(text)
	case int64:
		text := fmt.Sprint(typed)
		return text, isSafeFlagValue(text)
	case float64:
		text := fmt.Sprint(typed)
		return text, isSafeFlagValue(text)
	}
	return "", false
}

// BuildRestartArgs 重建重启 argv：入口、可选子命令、白名单 flag/value、`--` 后的操作数。
func BuildRestartArgs(entryPoint *string, spec *CliLaunchSpec) []string {
	if entryPoint == nil || !isSafeFlagValue(*entryPoint) {
		util.GetLogger().Debug("Skipping CLI restart: no script entry point in argv")
		return nil
	}
	args := []string{*entryPoint}
	if spec == nil {
		return args
	}
	if spec.Command != nil {
		if isSafeFlagValue(*spec.Command) {
			args = append(args, *spec.Command)
		} else {
			util.GetLogger().Debug("Dropping restart subcommand: " + *spec.Command)
		}
	}
	declared := map[string]struct{}{}
	for _, name := range spec.DeclaredOptions {
		declared[name] = struct{}{}
	}
	for _, flagSpec := range restartFlags {
		if _, ok := declared[flagSpec.attribute]; !ok {
			continue
		}
		value, ok := spec.Options[flagSpec.attribute]
		if !ok || value == nil {
			continue
		}
		if flagSpec.kind == "flag" {
			boolValue, _ := value.(bool)
			emit := boolValue
			if flagSpec.emitWhenFalse {
				emit = !boolValue
			}
			if emit {
				args = append(args, flagSpec.spelling)
			}
			continue
		}
		var candidates []any
		if flagSpec.kind == "list" {
			switch typed := value.(type) {
			case []any:
				candidates = typed
			case []string:
				for _, item := range typed {
					candidates = append(candidates, item)
				}
			default:
				util.GetLogger().Debug("Dropping flag " + flagSpec.spelling + ": unexpected shape")
				continue
			}
		} else {
			candidates = []any{value}
		}
		for _, candidate := range candidates {
			safe, ok := safeScalar(candidate)
			if !ok {
				util.GetLogger().Debug("Dropping flag " + flagSpec.spelling + " value")
				continue
			}
			args = append(args, flagSpec.spelling, safe)
		}
	}
	operands := []string{}
	for _, operand := range spec.Operands {
		if operand != "" {
			operands = append(operands, operand)
		}
	}
	if len(operands) > 0 {
		args = append(args, "--")
		args = append(args, operands...)
	}
	return args
}

const releaseBase = "https://github.com/linanwanttodo/TNT/releases/download"

var safeVersionPattern = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+-]*$`)

// InstallerCommand 构建平台对应的安装命令（版本号被校验后才拼入）。
func InstallerCommand(version string, platform string) (string, error) {
	if platform == "" {
		if runtime.GOOS == "windows" {
			platform = "win32"
		} else {
			platform = runtime.GOOS
		}
	}
	normalized := strings.TrimPrefix(version, "v")
	if !safeVersionPattern.MatchString(normalized) {
		return "", errors.New(i18n.T("services.updateVersionInvalid", map[string]any{"version": version}))
	}
	release := releaseBase + "/v" + normalized
	if platform == "win32" {
		return fmt.Sprintf(`powershell.exe -NoProfile -ExecutionPolicy Bypass -Command "$env:TNT_VERSION='%s'; $ErrorActionPreference='Stop'; irm '%s/install.ps1' | iex"`, normalized, release), nil
	}
	return fmt.Sprintf(`TNT_VERSION='%s' bash -o pipefail -c "curl -fsSL --retry 3 --connect-timeout 20 '%s/install.sh' | bash"`, normalized, release), nil
}

type installerStep struct {
	pattern *regexp.Regexp
	percent int
}

var installerSteps = []installerStep{
	{regexp.MustCompile(`(?i)Detected platform`), 8},
	{regexp.MustCompile(`(?i)Using shell profile`), 12},
	{regexp.MustCompile(`(?i)Node\.js meets requirements|Found Node\.js`), 20},
	{regexp.MustCompile(`(?i)Installing fnm|Installing Node\.js`), 30},
	{regexp.MustCompile(`(?i)Node\.js v\S+ installed`), 40},
	{regexp.MustCompile(`(?i)Latest release|Installing TNT CLI v\S+ \(requested\)`), 50},
	{regexp.MustCompile(`(?i)Installing TNT CLI .* from GitHub Releases`), 62},
	{regexp.MustCompile(`(?i)TNT CLI v\S+ installed to`), 85},
	{regexp.MustCompile(`(?i)Removed the previous install`), 90},
	{regexp.MustCompile(`(?i)installation complete`), 96},
	{regexp.MustCompile(`(?i)Ready! Run`), 100},
}

// ProgressFromInstallerOutput 返回安装器输出行对应的进度百分比。
func ProgressFromInstallerOutput(line string) *int {
	for _, step := range installerSteps {
		if step.pattern.MatchString(line) {
			value := step.percent
			return &value
		}
	}
	return nil
}

type installerRun struct {
	Stdout string
	Stderr string
	Code   int
}

func runInstaller(command string, onProgress func(int), timeoutMs int) (installerRun, error) {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd", "/C", command)
	} else {
		cmd = exec.Command("sh", "-c", command)
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		return installerRun{}, err
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		return installerRun{}, err
	}
	if err := cmd.Start(); err != nil {
		return installerRun{}, err
	}
	var mu sync.Mutex
	var stdout, stderr strings.Builder
	var buffered string
	doneProgress := make(chan struct{})
	go func() {
		defer close(doneProgress)
		reader := bufio.NewReader(stdoutPipe)
		for {
			chunk, err := reader.ReadString('\n')
			if len(chunk) > 0 {
				mu.Lock()
				stdout.WriteString(chunk)
				buffered += chunk
				lines := strings.Split(buffered, "\n")
				buffered = lines[len(lines)-1]
				for _, line := range lines[:len(lines)-1] {
					if percent := ProgressFromInstallerOutput(strings.TrimSuffix(line, "\r")); percent != nil && onProgress != nil {
						onProgress(*percent)
					}
				}
				mu.Unlock()
			}
			if err != nil {
				break
			}
		}
	}()
	go func() {
		_, _ = io.Copy(&stringWriter{mu: &mu, builder: &stderr}, stderrPipe)
	}()
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	var waitErr error
	if timeoutMs > 0 {
		select {
		case waitErr = <-waitCh:
		case <-time.After(time.Duration(timeoutMs) * time.Millisecond):
			_ = cmd.Process.Kill()
			return installerRun{}, errors.New("installer timed out")
		}
	} else {
		waitErr = <-waitCh
	}
	<-doneProgress
	code := 0
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			return installerRun{}, waitErr
		}
	}
	mu.Lock()
	defer mu.Unlock()
	return installerRun{Stdout: stdout.String(), Stderr: stderr.String(), Code: code}, nil
}

type stringWriter struct {
	mu      *sync.Mutex
	builder *strings.Builder
}

func (w *stringWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.builder.Write(p)
	return len(p), nil
}

// UpdateService 检查并执行 CLI 更新。
type UpdateService struct {
	BaseService[UpdateServiceState]
}

// NewUpdateService 创建更新服务。
func NewUpdateService() *UpdateService {
	service := &UpdateService{}
	version := startup.GetVersion("")
	service.InitBase("update", UpdateServiceState{
		AutoUpdate:        false,
		IsAutoUpdate:      true,
		Status:            UpdateStatusIdle,
		Message:           "TNT v" + version,
		Error:             nil,
		Progress:          nil,
		IsUpdateAvailable: false,
		LatestVersion:     nil,
		CurrentVersion:    version,
	})
	return service
}

// DoInitialize 初始化；非 headless 且非 test 时异步检查更新。
func (s *UpdateService) DoInitialize(headless bool) UpdateServiceState {
	if !headless && os.Getenv("NODE_ENV") != "test" {
		go s.checkAndAutoUpdate()
	}
	return s.CurrentState()
}

// Initialize 包装初始化。
func (s *UpdateService) Initialize(headless bool) (UpdateServiceState, error) {
	return s.RunInitialize(func() (UpdateServiceState, error) {
		return s.DoInitialize(headless), nil
	})
}

func (s *UpdateService) checkAndAutoUpdate() {
	globalContext := &util.GlobalContext{}
	autoUpdate := false
	if value, ok := globalContext.Get("autoUpdateCli"); ok {
		if flag, ok := value.(bool); ok {
			autoUpdate = flag
		}
	}
	s.patchState(func(state *UpdateServiceState) { state.AutoUpdate = autoUpdate })
	state := s.CurrentState()
	if !ShouldCheckForUpdates(state.CurrentVersion) {
		s.patchState(func(st *UpdateServiceState) {
			st.Status = UpdateStatusIdle
			st.Message = "TNT"
		})
		return
	}
	s.patchState(func(st *UpdateServiceState) {
		st.Status = UpdateStatusChecking
		st.Message = "TNT v" + state.CurrentVersion
	})
	latestVersion := startup.GetLatestVersion()
	s.patchState(func(st *UpdateServiceState) {
		if latestVersion == "" {
			st.LatestVersion = nil
		} else {
			value := latestVersion
			st.LatestVersion = &value
		}
	})
	if latestVersion == "" {
		s.patchState(func(st *UpdateServiceState) {
			st.Status = UpdateStatusIdle
			st.Message = "TNT"
			st.IsUpdateAvailable = false
		})
		return
	}
	isUpdateAvailable := startup.CompareVersions(s.CurrentState().CurrentVersion, latestVersion) == "older"
	s.patchState(func(st *UpdateServiceState) { st.IsUpdateAvailable = isUpdateAvailable })
	if ShouldAutoUpdate(AutoUpdateDecision{
		AutoUpdate:         autoUpdate,
		IsUpdateAvailable:  isUpdateAvailable,
		Status:             string(s.CurrentState().Status),
		AlreadyAutoUpdated: os.Getenv("TNT_AUTO_UPDATED") != "",
	}) {
		s.PerformUpdate(true)
		return
	}
	s.patchState(func(st *UpdateServiceState) {
		st.Status = UpdateStatusIdle
		if isUpdateAvailable {
			st.Message = "Update available: v" + latestVersion
		} else {
			st.Message = "TNT v" + s.CurrentState().CurrentVersion
		}
		st.IsUpdateAvailable = isUpdateAvailable
		value := latestVersion
		st.LatestVersion = &value
	})
}

// SetAutoUpdate 写入自动更新开关。
func (s *UpdateService) SetAutoUpdate(value bool) {
	globalContext := &util.GlobalContext{}
	_ = globalContext.Update("autoUpdateCli", value)
	s.patchState(func(state *UpdateServiceState) { state.AutoUpdate = value })
}

func (s *UpdateService) patchState(mutate func(*UpdateServiceState)) {
	state := s.CurrentState()
	mutate(&state)
	s.SetState(state)
}

// SetState 写入状态并写入服务容器。
func (s *UpdateService) SetState(state UpdateServiceState) {
	s.SetCurrentState(state)
	ServiceContainerInstance.Set(ServiceNameUpdate, s.CurrentState())
}

// PerformUpdate 执行安装脚本；isAutoUpdate 控制文案。
func (s *UpdateService) PerformUpdate(isAutoUpdate bool) {
	if s.CurrentState().Status == UpdateStatusUpdating {
		return
	}
	s.patchState(func(state *UpdateServiceState) {
		state.IsAutoUpdate = isAutoUpdate
		state.Status = UpdateStatusUpdating
		prefix := "Updating"
		if isAutoUpdate {
			prefix = "Auto-updating"
		}
		latest := ""
		if state.LatestVersion != nil {
			latest = *state.LatestVersion
		}
		state.Message = prefix + " to v" + latest
	})
	versionPtr := s.CurrentState().LatestVersion
	if versionPtr == nil || *versionPtr == "" {
		s.failUpdate(errors.New(i18n.T("services.updateVersionUnavailable", nil)))
		return
	}
	command, err := InstallerCommand(*versionPtr, "")
	if err != nil {
		s.failUpdate(err)
		return
	}
	onProgress := func(percent int) {
		current := 0
		if s.CurrentState().Progress != nil {
			current = *s.CurrentState().Progress
		}
		if percent > current {
			value := percent
			s.patchState(func(state *UpdateServiceState) { state.Progress = &value })
		}
	}
	run, err := runInstaller(command, onProgress, 300_000)
	if err != nil {
		s.failUpdate(err)
		return
	}
	util.GetLogger().Debug("Update output:", map[string]any{"stdout": run.Stdout, "stderr": run.Stderr})
	if run.Code != 0 {
		reason := ""
		if line := FirstFatalStderrLine(run.Stderr); line != nil {
			reason = *line
		}
		if reason == "" {
			reason = run.Stderr
		}
		if reason == "" {
			reason = fmt.Sprintf("installer exited %d", run.Code)
		}
		s.patchState(func(state *UpdateServiceState) {
			state.Status = UpdateStatusError
			latest := ""
			if state.LatestVersion != nil {
				latest = *state.LatestVersion
			}
			state.Message = "Error updating to v" + latest
			state.Error = errors.New(reason)
			state.Progress = nil
		})
		return
	}
	s.patchState(func(state *UpdateServiceState) {
		state.Status = UpdateStatusUpdated
		latest := ""
		if state.LatestVersion != nil {
			latest = *state.LatestVersion
		}
		state.Message = "Updated to v" + latest
		state.IsUpdateAvailable = false
		hundred := 100
		state.Progress = &hundred
	})
	s.restartCLI()
}

func (s *UpdateService) failUpdate(err error) {
	util.GetLogger().Error("Error updating CLI:", err)
	s.patchState(func(state *UpdateServiceState) {
		state.Status = UpdateStatusError
		state.Message = "Update failed"
		state.Error = err
		state.Progress = nil
	})
	s.patchState(func(state *UpdateServiceState) {
		state.Status = UpdateStatusIdle
		latest := ""
		if state.LatestVersion != nil {
			latest = *state.LatestVersion
		}
		state.Message = "/update to v" + latest
	})
}

func (s *UpdateService) restartCLI() {
	executable, err := os.Executable()
	if err != nil {
		util.GetLogger().Error("Failed to restart CLI:", err)
		return
	}
	entry := executable
	restartArgs := BuildRestartArgs(&entry, GetCapturedCliLaunchSpec())
	if restartArgs == nil {
		return
	}
	args := []string{}
	if len(restartArgs) > 1 {
		args = restartArgs[1:]
	}
	util.GetLogger().Debug("Preparing for CLI restart with: " + executable + " " + strings.Join(args, " "))
	cmd := exec.Command(executable, args...)
	cmd.Env = append(os.Environ(), "TNT_AUTO_UPDATED=true")
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		util.GetLogger().Error("Failed to restart CLI:", err)
		return
	}
	go func() {
		err := cmd.Wait()
		code := 0
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				code = exitErr.ExitCode()
			}
		}
		os.Exit(code)
	}()
}

// GetState 返回当前状态。
func (s *UpdateService) GetState() UpdateServiceState {
	return s.CurrentState()
}
