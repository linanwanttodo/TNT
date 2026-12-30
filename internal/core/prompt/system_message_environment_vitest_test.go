// 环境段渲染单测：基础事实、可选行是否出现、以及本机信息只出现在 <env> 块里。
//
// 来源：core/prompt/systemMessage.environment.vitest.ts
package prompt_test

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/prompt"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

var environmentBaseInput = prompt.EnvironmentInput{
	Cwd:       "/repo",
	IsGitRepo: true,
	GitStatus: "Working tree clean",
	Platform:  "linux",
	Date:      "2026-12-24",
}

func environmentBlock(t *testing.T, text string) string {
	t.Helper()
	start := strings.Index(text, "<env>")
	end := strings.Index(text, "</env>")
	if start < 0 || end < 0 || end < start {
		t.Fatalf("environment block markers missing in %q", text)
	}
	return text[start:end]
}

func requireContains(t *testing.T, text, want string) {
	t.Helper()
	if !strings.Contains(text, want) {
		t.Fatalf("text missing %q:\n%s", want, text)
	}
}

func requireNotContains(t *testing.T, text, unwanted string) {
	t.Helper()
	if strings.Contains(text, unwanted) {
		t.Fatalf("text must not contain %q:\n%s", unwanted, text)
	}
}

func TestEnvironmentSectionRendersBaseFactsWithNoOptionalLinesInvented(t *testing.T) {
	text := prompt.BuildEnvironmentSection(environmentBaseInput)
	for _, want := range []string{
		"Working directory: /repo",
		"Is directory a git repo: true",
		"Platform: linux",
		"Today's date: 2026-12-24",
		"Platform: linux\nToday's date: 2026-12-24\n</env>",
	} {
		requireContains(t, text, want)
	}
	for _, unwanted := range []string{"OS:", "Hostname:", "Model:", "Local time:", "Battery:"} {
		requireNotContains(t, text, unwanted)
	}
}

func TestEnvironmentSectionRendersModelHostClockAndBatteryWhenKnown(t *testing.T) {
	input := environmentBaseInput
	input.OS = "Linux 6.8.0"
	input.Hostname = "workstation"
	input.Model = "deepseek-chat"
	input.Provider = "openai"
	input.LocalTime = "17:40 (UTC+08:00)"
	input.Battery = &util.BatteryStatus{Percent: 82, State: util.BatteryDischarging}
	text := prompt.BuildEnvironmentSection(input)
	block := environmentBlock(t, text)
	for _, want := range []string{
		"OS: Linux 6.8.0",
		"Hostname: workstation",
		"Model: deepseek-chat (provider: openai)",
		"Local time: 17:40 (UTC+08:00)",
		"Battery: 82% (discharging)",
	} {
		requireContains(t, block, want)
	}
	if strings.Index(block, "Platform: linux") >= strings.Index(block, "Today's date:") {
		t.Fatalf("platform line must come before today's date:\n%s", block)
	}
}

func TestEnvironmentSectionOmitsProviderNoteWhenOnlyModelIsNamed(t *testing.T) {
	input := environmentBaseInput
	input.Model = "deepseek-chat"
	text := prompt.BuildEnvironmentSection(input)
	requireContains(t, text, "Model: deepseek-chat\n")
	requireNotContains(t, text, "provider:")
}

func TestEnvironmentSectionOmitsBatteryLineOnMachineWithoutOne(t *testing.T) {
	text := prompt.DefaultEnvironmentSection("/repo", prompt.EnvironmentSectionOptions{
		ModelIdentity: prompt.ModelIdentity{Model: "deepseek-chat", Provider: "openai"},
		Machine:       &prompt.MachineInfo{Hostname: "desktop", OS: "Linux 6.8.0"},
	})
	requireContains(t, text, "Hostname: desktop")
	requireContains(t, text, "OS: Linux 6.8.0")
	requireContains(t, text, "Model: deepseek-chat (provider: openai)")
	requireNotContains(t, text, "Battery:")
}

func TestEnvironmentSectionNeverLeaksMachineFactsOutsideEnvironmentBlock(t *testing.T) {
	text := prompt.DefaultEnvironmentSection("/repo", prompt.EnvironmentSectionOptions{
		ModelIdentity: prompt.ModelIdentity{Model: "deepseek-chat", Provider: "openai"},
		Machine: &prompt.MachineInfo{
			Hostname: "desktop",
			OS:       "Linux 6.8.0",
			Battery:  &util.BatteryStatus{Percent: 50, State: util.BatteryCharging},
		},
	})
	block := environmentBlock(t, text)
	requireContains(t, block, "Battery: 50% (charging)")
	if count := strings.Count(text, "Hostname: desktop"); count != 1 {
		t.Fatalf("Hostname line appeared %d times, want 1", count)
	}
}
