// 安装器输出到进度百分比的映射测试。
//
// 来源：extensions/cli/src/services/updateProgress.test.ts
package services

import (
	"testing"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func TestProgressFromInstallerOutput(t *testing.T) {
	t.Run("maps the installer's own step lines to progress", func(t *testing.T) {
		cases := []struct {
			line string
			want int
		}{
			{"==> Detected platform: linux-x64", 8},
			{"==> Using shell profile: /home/me/.zshrc", 12},
			{"==> Latest release: v1.2.16", 50},
			{"==> Installing TNT CLI v1.2.16 from GitHub Releases...", 62},
			{"==> TNT CLI v1.2.16 installed to /home/me/.tnt/cli", 85},
			{"Ready! Run: tnt --help", 100},
		}
		for _, tc := range cases {
			got := coreservices.ProgressFromInstallerOutput(tc.line)
			if got == nil || *got != tc.want {
				t.Fatalf("ProgressFromInstallerOutput(%q) = %v, want %d", tc.line, got, tc.want)
			}
		}
	})

	t.Run("only moves forward across the whole script", func(t *testing.T) {
		lines := []string{
			"==> Detected platform: darwin-arm64",
			"==> Using shell profile: /Users/me/.zshrc",
			"==> Installing fnm (Fast Node Manager)...",
			"==> Node.js v24.0.0 installed",
			"==> Latest release: v1.2.16",
			"==> Installing TNT CLI v1.2.16 from GitHub Releases...",
			"==> TNT CLI v1.2.16 installed to /Users/me/.tnt/cli",
			"==> TNT CLI installation complete!",
			"Ready! Run: tnt --help",
		}
		percents := []int{}
		for _, line := range lines {
			if percent := coreservices.ProgressFromInstallerOutput(line); percent != nil {
				percents = append(percents, *percent)
			}
		}
		if len(percents) != len(lines) {
			t.Fatalf("percents = %v, want %d entries", percents, len(lines))
		}
		for index := 1; index < len(percents); index++ {
			if percents[index] < percents[index-1] {
				t.Fatalf("progress moved backward: %v", percents)
			}
		}
		if percents[len(percents)-1] != 100 {
			t.Fatalf("last percent = %d, want 100", percents[len(percents)-1])
		}
	})

	t.Run("treats unrelated output as noise", func(t *testing.T) {
		if got := coreservices.ProgressFromInstallerOutput("npm warn deprecated foo@1.0.0"); got != nil {
			t.Fatalf("noise progress = %d, want nil", *got)
		}
		if got := coreservices.ProgressFromInstallerOutput(""); got != nil {
			t.Fatalf("empty progress = %d, want nil", *got)
		}
	})
}
