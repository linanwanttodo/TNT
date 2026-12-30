// 工作区目录解析逻辑测试：与该 vitest 一样在测试内复刻解析函数，
// 验证各种 workspace URI 格式（WSL 远程、本地 file://、回退 HOME）。
// 来源：core/tools/implementations/resolveWorkingDirectory.vitest.ts
package implementations

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// testResolveWorkingDirectory 复刻 TS 测试里的解析逻辑（WSL 远程优先）。
func testResolveWorkingDirectory(workspaceDirs []string) string {
	for _, dir := range workspaceDirs {
		if strings.HasPrefix(dir, "vscode-remote://wsl") {
			if parsed, err := url.Parse(dir); err == nil {
				return parsed.Path
			}
			break
		}
	}
	for _, dir := range workspaceDirs {
		if strings.HasPrefix(dir, "file:/") {
			if resolved, err := fileURLToPath(dir); err == nil {
				return resolved
			}
			break
		}
	}
	if home := os.Getenv("HOME"); home != "" {
		return home
	}
	if profile := os.Getenv("USERPROFILE"); profile != "" {
		return profile
	}
	if cwd, err := os.Getwd(); err == nil {
		return cwd
	}
	return "/tmp"
}

func TestResolveWorkingDirectoryWSLRemoteURIs(t *testing.T) {
	cases := []struct {
		name  string
		dirs  []string
		exact string
	}{
		{"basic WSL URI", []string{"vscode-remote://wsl+Ubuntu/home/user/project"}, "/home/user/project"},
		{"decodes encoded spaces", []string{"vscode-remote://wsl+Ubuntu/home/user/my%20project"}, "/home/user/my project"},
		{"decodes encoded hashes", []string{"vscode-remote://wsl+Ubuntu/home/user/path%23with%23hashes"}, "/home/user/path#with#hashes"},
		{"decodes encoded unicode", []string{"vscode-remote://wsl+Ubuntu/home/user/%E4%B8%AD%E6%96%87%E8%B7%AF%E5%BE%84"}, "/home/user/中文路径"},
		{"different distro names", []string{"vscode-remote://wsl+Ubuntu-22.04/home/user/project"}, "/home/user/project"},
		{"debian distro", []string{"vscode-remote://wsl+Debian/home/user/project"}, "/home/user/project"},
		{"root path", []string{"vscode-remote://wsl+Ubuntu/"}, "/"},
		{
			"prefers WSL over file URIs",
			[]string{"file:///c:/Users/user/project", "vscode-remote://wsl+Ubuntu/home/user/project"},
			"/home/user/project",
		},
		{"plus signs stay plus", []string{"vscode-remote://wsl+Ubuntu/home/user/c%2B%2B-project"}, "/home/user/c++-project"},
		{"percent sign itself", []string{"vscode-remote://wsl+Ubuntu/home/user/100%25-complete"}, "/home/user/100%-complete"},
		{"mixed encoded and raw", []string{"vscode-remote://wsl+Ubuntu/home/user/normal-path/with%20space/more"}, "/home/user/normal-path/with space/more"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := testResolveWorkingDirectory(tc.dirs); got != tc.exact {
				t.Errorf("resolveWorkingDirectory(%v) = %q, want %q", tc.dirs, got, tc.exact)
			}
		})
	}
}

func TestResolveWorkingDirectoryFileURIs(t *testing.T) {
	if got := testResolveWorkingDirectory([]string{"file:///home/user/project"}); got != "/home/user/project" {
		t.Errorf("basic file URI = %q", got)
	}
	if got := testResolveWorkingDirectory([]string{"file:///home/user/my%20project"}); got != "/home/user/my project" {
		t.Errorf("decoded spaces = %q", got)
	}
	windowsLike := testResolveWorkingDirectory([]string{"file:///C:/Users/user/project"})
	if !regexp.MustCompile(`project$`).MatchString(windowsLike) {
		t.Errorf("windows file URI = %q, want suffix project", windowsLike)
	}
}

func TestResolveWorkingDirectoryFallbackBehavior(t *testing.T) {
	originalHome := os.Getenv("HOME")
	originalProfile := os.Getenv("USERPROFILE")
	t.Cleanup(func() {
		_ = os.Setenv("HOME", originalHome)
		if originalProfile == "" {
			_ = os.Unsetenv("USERPROFILE")
		} else {
			_ = os.Setenv("USERPROFILE", originalProfile)
		}
	})

	// 回退到 HOME。
	if originalHome != "" {
		_ = os.Setenv("HOME", "/test/home")
		if got := testResolveWorkingDirectory(nil); got != "/test/home" {
			t.Errorf("fallback HOME = %q, want /test/home", got)
		}
		_ = os.Setenv("HOME", originalHome)
	}

	// 空数组返回非空字符串。
	if got := testResolveWorkingDirectory(nil); got == "" {
		t.Error("empty workspace dirs returned empty string")
	}

	// 非法 URI 回退。
	if got := testResolveWorkingDirectory([]string{"not-a-valid-uri", "also://not/handled"}); got == "" {
		t.Error("invalid URIs returned empty string")
	}

	// 残缺的 vscode-remote URI（缺路径）不报错，返回字符串即可（与 TS 的 typeof 断言等价）。
	_ = testResolveWorkingDirectory([]string{"vscode-remote://wsl+Ubuntu"})
}

func TestResolveWorkingDirectoryMatchesFileURLToPath(t *testing.T) {
	fileResult, err := fileURLToPath("file:///home/user/my%20project")
	if err != nil {
		t.Fatalf("fileURLToPath error: %v", err)
	}
	wslResult := testResolveWorkingDirectory([]string{"vscode-remote://wsl+Ubuntu/home/user/my%20project"})
	if fileResult != "/home/user/my project" {
		t.Errorf("fileURLToPath = %q", fileResult)
	}
	if wslResult != "/home/user/my project" {
		t.Errorf("wsl path = %q", wslResult)
	}
	// 非 file URI 必须报错，这正是需要单独处理远程 URI 的原因。
	if _, err := fileURLToPath("vscode-vfs://github/user/repo"); err == nil {
		t.Error("fileURLToPath on non-file URI should error")
	}
	_ = filepath.Separator
}
