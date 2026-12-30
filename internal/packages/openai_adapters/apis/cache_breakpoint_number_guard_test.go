// 本文件：守卫测试——两个断点数字必须分开声明且各自只有一个来源
// （原 cacheBreakpointNumberGuard.test.ts 1:1 移植为 Go 源文件扫描）。
package apis

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func readAPISSources(t *testing.T) map[string]string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	bodies := map[string]string{}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(".", name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		bodies[name] = string(raw)
	}
	return bodies
}

func TestBreakpointNumbersAreDifferent(t *testing.T) {
	bodies := readAPISSources(t)
	// 先保证扫描不是空的，避免守卫静默失效。
	if len(bodies) <= 15 {
		t.Fatalf("expected more than 15 source files, got %d", len(bodies))
	}

	ceiling := regexp.MustCompile(`AnthropicMaxCacheBreakpoints\s*=\s*(\d+)`)
	kept := regexp.MustCompile(`AnthropicBreakpointsKept\s*=\s*(\d+)`)

	var ceilingFiles, keptFiles []string
	ceilingValue := ""
	for name, text := range bodies {
		for _, match := range ceiling.FindAllStringSubmatch(text, -1) {
			if len(match) > 1 {
				ceilingFiles = append(ceilingFiles, name)
				ceilingValue = match[1]
			}
		}
		for _, match := range kept.FindAllStringSubmatch(text, -1) {
			if len(match) > 1 {
				keptFiles = append(keptFiles, name)
			}
		}
	}
	if len(ceilingFiles) != 1 || ceilingFiles[0] != "anthropic_utils.go" || ceilingValue != "4" {
		t.Errorf("provider ceiling declared in %v with value %q", ceilingFiles, ceilingValue)
	}
	if len(keptFiles) != 1 || keptFiles[0] != "cache_control.go" {
		t.Errorf("send policy declared in %v", keptFiles)
	}

	// capBreakpointsForAnthropic 只能用发送策略（2），不能用 provider 上限（4）。
	offender := regexp.MustCompile(`CapBreakpointsForAnthropic\([^)]*\bAnthropicMaxCacheBreakpoints\b`)
	for name, text := range bodies {
		if offender.MatchString(text) {
			t.Errorf("%s narrows the body with the provider ceiling", name)
		}
	}
}
