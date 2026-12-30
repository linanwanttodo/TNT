// 更新策略测试：是否检查更新、是否自动替换自身、安装器输出与命令构造。
//
// 来源：extensions/cli/src/services/updatePolicy.test.ts
package services

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/startup"
)

func TestWhetherTheCLIAsksGitHubForUpdates(t *testing.T) {
	t.Run("never asks from a dev build", func(t *testing.T) {
		if coreservices.ShouldCheckForUpdates("0.0.0-dev") {
			t.Fatalf("ShouldCheckForUpdates(0.0.0-dev) = true, want false")
		}
		if coreservices.ShouldCheckForUpdates("0.1.0-dev") {
			t.Fatalf("ShouldCheckForUpdates(0.1.0-dev) = true, want false")
		}
	})

	t.Run("asks from a released version, and from an unresolvable one", func(t *testing.T) {
		if !coreservices.ShouldCheckForUpdates("0.1.0") {
			t.Fatalf("ShouldCheckForUpdates(0.1.0) = false, want true")
		}
		// `unknown` 无法比较，compareVersions 返回 "same"；询问无害并保持既有行为。
		if !coreservices.ShouldCheckForUpdates("unknown") {
			t.Fatalf("ShouldCheckForUpdates(unknown) = false, want true")
		}
	})

	t.Run("offers no update when the installed version is higher than the release", func(t *testing.T) {
		// 本地构建领先于最新发布版时不能提示它。
		isUpdateAvailable := startup.CompareVersions("0.0.7", "0.0.6") == "older"
		if isUpdateAvailable {
			t.Fatalf("isUpdateAvailable = true, want false")
		}
		if coreservices.ShouldAutoUpdate(coreservices.AutoUpdateDecision{
			AutoUpdate:         true,
			IsUpdateAvailable:  isUpdateAvailable,
			Status:             "idle",
			AlreadyAutoUpdated: false,
		}) {
			t.Fatalf("ShouldAutoUpdate = true, want false")
		}
	})
}

func TestWhetherTheCLIReplacesItself(t *testing.T) {
	base := coreservices.AutoUpdateDecision{
		AutoUpdate:         true,
		IsUpdateAvailable:  true,
		Status:             "idle",
		AlreadyAutoUpdated: false,
	}

	t.Run("only when every gate allows it", func(t *testing.T) {
		if !coreservices.ShouldAutoUpdate(base) {
			t.Fatalf("ShouldAutoUpdate = false, want true")
		}
	})

	t.Run("not when the user turned auto-update off", func(t *testing.T) {
		decision := base
		decision.AutoUpdate = false
		if coreservices.ShouldAutoUpdate(decision) {
			t.Fatalf("ShouldAutoUpdate = true, want false")
		}
	})

	t.Run("not when there is nothing to install, or an update is already running", func(t *testing.T) {
		decision := base
		decision.IsUpdateAvailable = false
		if coreservices.ShouldAutoUpdate(decision) {
			t.Fatalf("ShouldAutoUpdate(no update) = true, want false")
		}
		decision = base
		decision.Status = "updating"
		if coreservices.ShouldAutoUpdate(decision) {
			t.Fatalf("ShouldAutoUpdate(updating) = true, want false")
		}
	})

	t.Run("not a second time in the same process", func(t *testing.T) {
		decision := base
		decision.AlreadyAutoUpdated = true
		if coreservices.ShouldAutoUpdate(decision) {
			t.Fatalf("ShouldAutoUpdate = true, want false")
		}
	})
}

func TestWhichInstallerOutputMeansFailure(t *testing.T) {
	t.Run("ignores warnings, debugger banners and blank lines", func(t *testing.T) {
		stderr := strings.Join([]string{
			"",
			"Debugger attached.",
			"npm warn deprecated left-pad@1.0.0",
			"   ",
		}, "\n")
		if got := coreservices.FirstFatalStderrLine(stderr); got != nil {
			t.Fatalf("FirstFatalStderrLine = %q, want nil", *got)
		}
	})

	t.Run("returns the first line that is a real failure", func(t *testing.T) {
		stderr := strings.Join([]string{"npm warn deprecated x", "npm error code EACCES"}, "\n")
		got := coreservices.FirstFatalStderrLine(stderr)
		if got == nil || *got != "npm error code EACCES" {
			t.Fatalf("FirstFatalStderrLine = %v, want npm error code EACCES", got)
		}
	})
}

func TestWhichInstallerReplacesTheRunningCopy(t *testing.T) {
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(i18n.LocaleEn) })

	t.Run("runs the PowerShell installer from the release tag on Windows", func(t *testing.T) {
		command, err := coreservices.InstallerCommand("1.2.3", "win32")
		if err != nil {
			t.Fatalf("InstallerCommand: %v", err)
		}
		if !strings.Contains(command, "powershell.exe") {
			t.Fatalf("command = %q, want powershell.exe", command)
		}
		wantURL := "https://github.com/linanwanttodo/TNT/releases/download/v1.2.3/install.ps1"
		if !strings.Contains(command, wantURL) {
			t.Fatalf("command = %q, want %s", command, wantURL)
		}
		if !strings.Contains(command, "$ErrorActionPreference='Stop'") {
			t.Fatalf("command = %q, want ErrorActionPreference", command)
		}
		if strings.Contains(command, "install.sh") {
			t.Fatalf("command = %q, should not contain install.sh", command)
		}
		if strings.Contains(command, "raw.githubusercontent.com") {
			t.Fatalf("command = %q, should not contain raw.githubusercontent.com", command)
		}
	})

	t.Run("runs the shell installer from the release tag on Unix", func(t *testing.T) {
		for _, platform := range []string{"linux", "darwin"} {
			command, err := coreservices.InstallerCommand("1.2.3", platform)
			if err != nil {
				t.Fatalf("InstallerCommand(%s): %v", platform, err)
			}
			if !strings.Contains(command, "bash -o pipefail -c") {
				t.Fatalf("command = %q, want bash -o pipefail -c", command)
			}
			wantURL := "https://github.com/linanwanttodo/TNT/releases/download/v1.2.3/install.sh"
			if !strings.Contains(command, wantURL) {
				t.Fatalf("command = %q, want %s", command, wantURL)
			}
			if !strings.Contains(command, "curl -fsSL --retry 3 --connect-timeout 20") {
				t.Fatalf("command = %q, want curl flags", command)
			}
			if strings.Contains(command, "raw.githubusercontent.com") {
				t.Fatalf("command = %q, should not contain raw.githubusercontent.com", command)
			}
		}
	})

	t.Run("refuses a version that could escape the URL or the shell", func(t *testing.T) {
		invalid := []string{
			"",
			"../main",
			"1.2/3",
			"1.2 3",
			"1.2'3",
			`1.2"3`,
			"$(touch /tmp/x)",
			"1.2`id`",
			"-1.2.3",
			"1.2;id",
		}
		for _, version := range invalid {
			if _, err := coreservices.InstallerCommand(version, "linux"); err == nil {
				t.Fatalf("InstallerCommand(%q) succeeded, want error", version)
			} else if err.Error() != "Invalid release version for the installer: "+version {
				t.Fatalf("InstallerCommand(%q) error = %q", version, err.Error())
			}
		}
	})

	t.Run("pins the installer to the version the update check compared", func(t *testing.T) {
		linux, err := coreservices.InstallerCommand("1.2.3", "linux")
		if err != nil {
			t.Fatalf("InstallerCommand: %v", err)
		}
		if !strings.Contains(linux, "TNT_VERSION='1.2.3' bash") {
			t.Fatalf("command = %q, want pinned TNT_VERSION", linux)
		}
		windows, err := coreservices.InstallerCommand("1.2.3", "win32")
		if err != nil {
			t.Fatalf("InstallerCommand: %v", err)
		}
		if !strings.Contains(windows, "$env:TNT_VERSION='1.2.3'") {
			t.Fatalf("command = %q, want $env:TNT_VERSION", windows)
		}
	})

	t.Run("strips a tag's leading v so the URL never doubles it", func(t *testing.T) {
		command, err := coreservices.InstallerCommand("v1.2.3", "linux")
		if err != nil {
			t.Fatalf("InstallerCommand: %v", err)
		}
		wantURL := "https://github.com/linanwanttodo/TNT/releases/download/v1.2.3/install.sh"
		if !strings.Contains(command, wantURL) {
			t.Fatalf("command = %q, want %s", command, wantURL)
		}
	})
}
