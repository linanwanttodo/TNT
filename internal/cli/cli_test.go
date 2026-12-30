// CLI 入口测试。
// 来源：extensions/cli/src/index.test.ts（导出符号）与基线 CLI 冒烟测试。
package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/version"
)

func TestRun(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	t.Setenv("LANG", "en_US.UTF-8")
	t.Setenv("LC_ALL", "")
	t.Setenv("LC_MESSAGES", "")
	t.Setenv("LANGUAGE", "")
	i18n.SetLocale(i18n.LocaleEn)

	cases := []struct {
		name       string
		args       []string
		wantCode   int
		wantOut    string
		wantErr    string
		checkUsage bool
	}{
		{name: "no args prints help", args: nil, wantCode: 0, wantOut: "Usage:", checkUsage: true},
		{name: "--help", args: []string{"--help"}, wantCode: 0, wantOut: "Usage:"},
		{name: "-h", args: []string{"-h"}, wantCode: 0, wantOut: "Usage:"},
		{name: "help command", args: []string{"help"}, wantCode: 0, wantOut: "Usage:"},
		// TS 用 commander：program.version(getVersion(), "-v, --version", ...)（extensions/cli/src/index.ts:217），
		// 输出的是裸版本号而非 "tnt <version>"。
		{name: "--version", args: []string{"--version"}, wantCode: 0, wantOut: version.Version},
		{name: "-v", args: []string{"-v"}, wantCode: 0, wantOut: version.Version},
		{name: "version command", args: []string{"version"}, wantCode: 0, wantOut: version.Version},
		{name: "unknown command", args: []string{"bogus"}, wantCode: 1, wantErr: "Unknown command", checkUsage: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			code := Run(tc.args, &out, &errOut)
			if code != tc.wantCode {
				t.Fatalf("exit code = %d, want %d", code, tc.wantCode)
			}
			if !strings.Contains(out.String(), tc.wantOut) {
				t.Errorf("stdout = %q, want it to contain %q", out.String(), tc.wantOut)
			}
			if tc.wantErr != "" && !strings.Contains(errOut.String(), tc.wantErr) {
				t.Errorf("stderr = %q, want it to contain %q", errOut.String(), tc.wantErr)
			}
			if tc.checkUsage && !strings.Contains(errOut.String()+out.String(), "Usage:") {
				t.Errorf("usage missing from output: out=%q err=%q", out.String(), errOut.String())
			}
		})
	}
}

func TestVersionDefault(t *testing.T) {
	if version.Version == "" {
		t.Fatal("version.Version must not be empty")
	}
}

// 来源：extensions/cli/src/index.test.ts
func TestExportsExitMessageHelpers(t *testing.T) {
	// 验证入口导出的退出消息处理函数可调用。
	SetExitMessageCallback(func() {})
	SetTUIUnmount(func() {})
	if ShouldShowExitMessage() {
		t.Fatal("ShouldShowExitMessage() = true immediately after reset")
	}
	SetExitMessageCallback(nil)
	SetTUIUnmount(nil)
}
