// rtk（命令压缩工具）集成：定位二进制、读取节省统计、安装/升级与命令改写。
//
// 来源：core/util/rtk.ts
package util

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RtkGainDay 是 rtk gain 的单日统计。
type RtkGainDay struct {
	Date     string  `json:"date"`
	Commands int     `json:"commands"`
	Input    int64   `json:"input"`
	Saved    int64   `json:"saved"`
	Pct      float64 `json:"pct"`
}

// RtkGainSummary 是 rtk gain 的总计。
type RtkGainSummary struct {
	Commands int     `json:"commands"`
	Input    int64   `json:"input"`
	Saved    int64   `json:"saved"`
	Pct      float64 `json:"pct"`
}

// RtkGainView 是给 UI 的 rtk 状态视图。
type RtkGainView struct {
	Installed      bool            `json:"installed"`
	Version        string          `json:"version,omitempty"`
	Latest         string          `json:"latest,omitempty"`
	Summary        *RtkGainSummary `json:"summary,omitempty"`
	Days           []RtkGainDay    `json:"days,omitempty"`
	InstallCommand string          `json:"installCommand,omitempty"`
	UpgradeCommand string          `json:"upgradeCommand,omitempty"`
	UpgradeNote    string          `json:"upgradeNote,omitempty"`
	Error          string          `json:"error,omitempty"`
}

const (
	rtkInstallScript    = "https://raw.githubusercontent.com/rtk-ai/rtk/refs/heads/master/install.sh"
	rtkReleasesAPI      = "https://api.github.com/repos/rtk-ai/rtk/releases/latest"
	rtkInstallTimeout   = 5 * time.Minute
	rtkUpgradeTimeout   = 10 * time.Minute
	rtkReleasesCacheTTL = 6 * 3600_000
	rtkReleasesFailTTL  = 15 * 60_000
)

type rtkCommandResult struct {
	stdout   string
	stderr   string
	exitCode int
	err      error
}

// rtkExec 可被测试替换的命令执行入口。
var rtkExec = defaultRtkExec

func defaultRtkExec(name string, args []string, timeout time.Duration) rtkCommandResult {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
		}
		if ctx.Err() == context.DeadlineExceeded {
			err = errors.New("command timed out")
		}
	}
	return rtkCommandResult{stdout: stdout.String(), stderr: stderr.String(), exitCode: exitCode, err: err}
}

var (
	rtkNow        = func() int64 { return time.Now().UnixMilli() }
	rtkHTTPGet    = defaultRtkHTTPGet
	rtkCacheMu    sync.Mutex
	cachedPath    string
	cachedPathSet bool
)

func defaultRtkHTTPGet(url string, timeout time.Duration) (int, []byte, error) {
	client := &http.Client{Timeout: timeout}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("User-Agent", "continue-ide-extension")
	res, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return res.StatusCode, nil, err
	}
	return res.StatusCode, body, nil
}

func candidateDirs() []string {
	home, _ := os.UserHomeDir()
	dirs := []string{
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, ".cargo", "bin"),
	}
	if runtime.GOOS == "windows" {
		if localAppData := os.Getenv("LOCALAPPDATA"); localAppData != "" {
			dirs = append([]string{filepath.Join(localAppData, "Microsoft", "WinGet", "Links")}, dirs...)
		}
	}
	return dirs
}

// ResolveRtkPath 定位 rtk 二进制：先 PATH（which/where），再已知安装目录。
func ResolveRtkPath() (string, bool) {
	rtkCacheMu.Lock()
	if cachedPathSet {
		path := cachedPath
		rtkCacheMu.Unlock()
		return path, path != ""
	}
	rtkCacheMu.Unlock()

	name := "rtk"
	if runtime.GOOS == "windows" {
		name = "rtk.exe"
	}
	res := rtkExec("which", []string{name}, 30*time.Second)
	if res.err != nil {
		res = rtkExec("where", []string{name}, 30*time.Second)
		if res.err != nil {
			res.stdout = ""
		}
	}
	lines := strings.Split(res.stdout, "\n")
	found := strings.TrimSpace(strings.TrimSpace(lines[0]))
	if found != "" {
		rtkCacheMu.Lock()
		cachedPath = found
		cachedPathSet = true
		rtkCacheMu.Unlock()
		return found, true
	}
	for _, dir := range candidateDirs() {
		candidate := filepath.Join(dir, name)
		check := rtkExec(candidate, []string{"--version"}, 5*time.Second)
		if check.err == nil {
			rtkCacheMu.Lock()
			cachedPath = candidate
			cachedPathSet = true
			rtkCacheMu.Unlock()
			return candidate, true
		}
	}
	rtkCacheMu.Lock()
	cachedPath = ""
	cachedPathSet = true
	rtkCacheMu.Unlock()
	return "", false
}

func invalidatePathCache() {
	rtkCacheMu.Lock()
	cachedPath = ""
	cachedPathSet = false
	rtkCacheMu.Unlock()
}

func runRtk(bin string, args []string, timeout time.Duration) (string, error) {
	res := rtkExec(bin, args, timeout)
	if res.err != nil {
		return "", res.err
	}
	return res.stdout, nil
}

// RtkInstallerCommand 返回本机偏好的 rtk 安装命令；没有可用方式时返回 false。
func RtkInstallerCommand() (string, bool) {
	if runtime.GOOS == "windows" {
		return "winget install --id rtk-ai.rtk --exact --silent --accept-package-agreements --accept-source-agreements --disable-interactivity", true
	}
	if res := rtkExec("brew", []string{"--version"}, 5*time.Second); res.err == nil {
		return "brew install rtk", true
	}
	if res := rtkExec("curl", []string{"--version"}, 5*time.Second); res.err == nil {
		return "curl -fsSL " + rtkInstallScript + " | sh", true
	}
	return "", false
}

// RtkUpgraderCommand 按 rtk 的安装来源返回对应的升级命令。
func RtkUpgraderCommand(bin string) (string, bool) {
	if runtime.GOOS == "windows" {
		return "winget upgrade --id rtk-ai.rtk --exact --silent --accept-package-agreements --accept-source-agreements --disable-interactivity", true
	}
	home, _ := os.UserHomeDir()
	brewPrefixes := []string{"/opt/homebrew", "/usr/local", filepath.Join(home, ".linuxbrew")}
	for _, prefix := range brewPrefixes {
		if strings.HasPrefix(bin, prefix) {
			if res := rtkExec("brew", []string{"--version"}, 5*time.Second); res.err == nil {
				return "brew upgrade rtk", true
			}
			break
		}
	}
	if strings.HasPrefix(bin, filepath.Join(home, ".cargo")) {
		return "cargo install --git https://github.com/rtk-ai/rtk --force", true
	}
	if strings.HasPrefix(bin, filepath.Join(home, ".local", "bin")) {
		return "curl -fsSL " + rtkInstallScript + " | sh", true
	}
	return RtkInstallerCommand()
}

// runInstallerCommand 执行安装/升级命令；管道命令经 shell，其余按 argv 直接启动。
func runInstallerCommand(command string, timeout time.Duration) error {
	useShell := strings.Contains(command, "|")
	var cmd *exec.Cmd
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if useShell {
		if runtime.GOOS == "windows" {
			cmd = exec.CommandContext(ctx, "cmd", "/c", command)
		} else {
			cmd = exec.CommandContext(ctx, "sh", "-c", command)
		}
	} else {
		fields := strings.Fields(command)
		if len(fields) == 0 {
			return errors.New("installer exited with code 1")
		}
		cmd = exec.CommandContext(ctx, fields[0], fields[1:]...)
	}
	cmd.Env = append(os.Environ(), "NONINTERACTIVE=1", "HOMEBREW_NO_AUTO_UPDATE=1")
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	cmd.Stdin = nil
	err := cmd.Run()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return errors.New("installer timed out")
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return fmt.Errorf("installer exited with code %d", exitErr.ExitCode())
		}
		return err
	}
	return nil
}

type latestVersionCache struct {
	version string
	readAt  int64
}

var (
	rtkLatestCache    *latestVersionCache
	rtkLatestFailedAt int64
)

func rtkLatestVersion() string {
	now := rtkNow()
	rtkCacheMu.Lock()
	if rtkLatestCache != nil && now-rtkLatestCache.readAt < rtkReleasesCacheTTL {
		version := rtkLatestCache.version
		rtkCacheMu.Unlock()
		return version
	}
	if rtkLatestFailedAt != 0 && now-rtkLatestFailedAt < rtkReleasesFailTTL {
		rtkCacheMu.Unlock()
		return ""
	}
	rtkCacheMu.Unlock()

	status, body, err := rtkHTTPGet(rtkReleasesAPI, 10*time.Second)
	if err != nil || status < 200 || status >= 300 {
		rtkCacheMu.Lock()
		rtkLatestFailedAt = now
		rtkCacheMu.Unlock()
		return ""
	}
	var payload struct {
		TagName string `json:"tag_name"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		rtkCacheMu.Lock()
		rtkLatestFailedAt = now
		rtkCacheMu.Unlock()
		return ""
	}
	version := strings.TrimPrefix(payload.TagName, "v")
	if version == "" {
		return ""
	}
	rtkCacheMu.Lock()
	rtkLatestCache = &latestVersionCache{version: version, readAt: now}
	rtkCacheMu.Unlock()
	return version
}

func isNewerVersion(a, b string) bool {
	parse := func(value string) []int {
		parts := strings.Split(value, ".")
		out := make([]int, len(parts))
		for i, part := range parts {
			n, _ := strconv.Atoi(part)
			out[i] = n
		}
		return out
	}
	pa, pb := parse(a), parse(b)
	length := max(len(pa), len(pb))
	for i := 0; i < length; i++ {
		av, bv := 0, 0
		if i < len(pa) {
			av = pa[i]
		}
		if i < len(pb) {
			bv = pb[i]
		}
		if av != bv {
			return av > bv
		}
	}
	return false
}

var rtkVersionPrefixRe = regexp.MustCompile(`(?i)^rtk\s*`)

func buildRtkView(bin string) RtkGainView {
	view := RtkGainView{Installed: true}
	if out, err := runRtk(bin, []string{"--version"}, 5*time.Second); err == nil {
		version := rtkVersionPrefixRe.ReplaceAllString(strings.TrimSpace(out), "")
		view.Version = version
	}

	var (
		latest    string
		installer string
		upgrader  string
		wg        sync.WaitGroup
	)
	wg.Add(3)
	go func() { defer wg.Done(); latest = rtkLatestVersion() }()
	go func() { defer wg.Done(); installer, _ = RtkInstallerCommand() }()
	go func() { defer wg.Done(); upgrader, _ = RtkUpgraderCommand(bin) }()
	wg.Wait()

	view.Latest = latest
	if latest != "" && view.Version != "" && isNewerVersion(latest, view.Version) {
		if upgrader != "" {
			view.UpgradeCommand = upgrader
		} else {
			view.UpgradeCommand = installer
		}
	}
	return view
}

type rtkGainJSON struct {
	Summary *struct {
		TotalCommands *int     `json:"total_commands"`
		TotalInput    *int64   `json:"total_input"`
		TotalSaved    *int64   `json:"total_saved"`
		AvgSavingsPct *float64 `json:"avg_savings_pct"`
	} `json:"summary"`
	Daily []struct {
		Date        string   `json:"date"`
		Commands    *int     `json:"commands"`
		InputTokens *int64   `json:"input_tokens"`
		SavedTokens *int64   `json:"saved_tokens"`
		SavingsPct  *float64 `json:"savings_pct"`
	} `json:"daily"`
}

func withRtkGain(view RtkGainView, bin string) RtkGainView {
	gainOut, err := runRtk(bin, []string{"gain", "--daily", "--format", "json"}, 15*time.Second)
	if err != nil {
		view.Error = err.Error()
		return view
	}
	start := strings.Index(gainOut, "{")
	end := strings.LastIndex(gainOut, "}")
	if start >= 0 && end > start {
		var parsed rtkGainJSON
		if parseErr := json.Unmarshal([]byte(gainOut[start:end+1]), &parsed); parseErr != nil {
			view.Error = parseErr.Error()
			return view
		}
		if parsed.Summary != nil {
			summary := &RtkGainSummary{}
			if parsed.Summary.TotalCommands != nil {
				summary.Commands = *parsed.Summary.TotalCommands
			}
			if parsed.Summary.TotalInput != nil {
				summary.Input = *parsed.Summary.TotalInput
			}
			if parsed.Summary.TotalSaved != nil {
				summary.Saved = *parsed.Summary.TotalSaved
			}
			if parsed.Summary.AvgSavingsPct != nil {
				summary.Pct = *parsed.Summary.AvgSavingsPct
			}
			view.Summary = summary
		}
		if len(parsed.Daily) > 0 {
			days := make([]RtkGainDay, len(parsed.Daily))
			for i, day := range parsed.Daily {
				entry := RtkGainDay{Date: day.Date}
				if day.Commands != nil {
					entry.Commands = *day.Commands
				}
				if day.InputTokens != nil {
					entry.Input = *day.InputTokens
				}
				if day.SavedTokens != nil {
					entry.Saved = *day.SavedTokens
				}
				if day.SavingsPct != nil {
					entry.Pct = *day.SavingsPct
				}
				days[i] = entry
			}
			view.Days = days
		}
	}
	return view
}

// ReadRtkGain 返回 rtk 是否安装、节省统计与安装/升级命令。
func ReadRtkGain() RtkGainView {
	bin, ok := ResolveRtkPath()
	if !ok {
		installCommand, _ := RtkInstallerCommand()
		return RtkGainView{Installed: false, InstallCommand: installCommand}
	}
	view := buildRtkView(bin)
	return withRtkGain(view, bin)
}

// InstallRtk 安装 rtk；已存在时直接返回当前状态。
func InstallRtk() RtkGainView {
	if _, exists := ResolveRtkPath(); exists {
		return ReadRtkGain()
	}
	command, ok := RtkInstallerCommand()
	if !ok {
		return RtkGainView{Installed: false, Error: "no supported installer on this machine"}
	}
	if err := runInstallerCommand(command, rtkInstallTimeout); err != nil {
		invalidatePathCache()
		return RtkGainView{Installed: false, InstallCommand: command, Error: err.Error()}
	}
	invalidatePathCache()
	return ReadRtkGain()
}

// UpgradeRtk 通过安装来源对应的通道升级 rtk。
func UpgradeRtk() RtkGainView {
	bin, ok := ResolveRtkPath()
	if !ok {
		return RtkGainView{Installed: false, Error: "rtk is not installed"}
	}
	command, ok := RtkUpgraderCommand(bin)
	if !ok {
		return RtkGainView{Installed: true, Error: "cannot tell how rtk was installed; update it the way you installed it"}
	}
	before := ReadRtkGain()
	if err := runInstallerCommand(command, rtkUpgradeTimeout); err != nil {
		before.Error = err.Error()
		return before
	}
	invalidatePathCache()
	after := ReadRtkGain()
	if after.Version != "" && before.Version != "" && after.Version == before.Version &&
		before.Latest != "" && isNewerVersion(before.Latest, after.Version) {
		after.UpgradeNote = "the package manager does not carry the newest rtk release yet"
	}
	return after
}

// RewriteCommandWithRtk 通过 rtk 把命令改写为更紧凑的等价形式；
// rtk 缺失、失败或没有改写时返回 false，调用方原样执行命令。
func RewriteCommandWithRtk(command string) (string, bool) {
	bin, ok := ResolveRtkPath()
	if !ok {
		return "", false
	}
	res := rtkExec(bin, []string{"rewrite", command}, 5*time.Second)
	if res.err == nil {
		rewritten := strings.TrimSpace(res.stdout)
		if rewritten != "" {
			return rewritten, true
		}
		return "", false
	}
	// rtk rewrite 在需要宿主正常审批时以退出码 3 结束并打印改写结果；
	// 退出码 2 是拒绝，绝不能当作改写结果。
	if res.exitCode == 3 {
		rewritten := strings.TrimSpace(res.stdout)
		if rewritten != "" {
			return rewritten, true
		}
	}
	return "", false
}
