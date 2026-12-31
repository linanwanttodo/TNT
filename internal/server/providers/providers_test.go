// 文件说明：测试提供方注册表的完整性、PATH 可用性解析与命令行转义。
package providers

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// writeFakeBinary 在临时目录写入一个可执行的假二进制文件。
// 返回写入路径，供 PATH 解析与命令拼接测试使用。
func writeFakeBinary(t *testing.T, dir, name string) string {
	t.Helper()
	// 创建带执行权限的占位脚本；Windows 上可执行文件必须带 .exe 后缀才能被 LookPath 找到。
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake binary: %v", err)
	}
	return path
}

// TestListContainsAllProviders 校验注册表包含九个约定的提供方且模型非空。
func TestListContainsAllProviders(t *testing.T) {
	// 读取完整列表并按标识核对内置项。
	list := List()
	want := []string{"claude-code", "codex", "gemini", "junie", "copilot", "opencode", "pi", "antigravity", "devin"}
	if len(list) != len(want) {
		t.Fatalf("provider count = %d, want %d", len(list), len(want))
	}
	seen := map[string]bool{}
	for _, p := range list {
		seen[p.ID] = true
		if p.Binary == "" {
			t.Fatalf("provider %s has empty binary", p.ID)
		}
		if len(p.Models) == 0 {
			t.Fatalf("provider %s has no models", p.ID)
		}
	}
	for _, id := range want {
		if !seen[id] {
			t.Fatalf("missing provider %s", id)
		}
	}
}

// TestResolveChecksPath 验证 resolve 通过 PATH 报告可用性。
func TestResolveChecksPath(t *testing.T) {
	// 使用仅包含临时目录的 PATH，确保只有假二进制可见。
	dir := t.TempDir()
	wantPath := writeFakeBinary(t, dir, "codex-acp")
	t.Setenv("PATH", dir)

	// codex 对应的二进制存在，应报告可用并带上解析路径。
	codex, ok := Resolve("codex")
	if !ok {
		t.Fatal("codex provider not registered")
	}
	if !codex.Available || codex.Path == "" {
		t.Fatalf("codex should be available, got %+v", codex)
	}
	if codex.Path != wantPath {
		t.Fatalf("codex path = %q, want %q", codex.Path, wantPath)
	}

	// 未写入假二进制的提供方应报告不可用。
	gemini, ok := Resolve("gemini")
	if !ok {
		t.Fatal("gemini provider not registered")
	}
	if gemini.Available {
		t.Fatalf("gemini should be unavailable, got %+v", gemini)
	}

	// 未知标识应返回 false。
	if _, ok := Resolve("no-such-provider"); ok {
		t.Fatal("unknown provider should not resolve")
	}
}

// TestCommandLineQuotesPathAndArgs 验证命令行包含转义后的路径与默认参数。
func TestCommandLineQuotesPathAndArgs(t *testing.T) {
	// 临时目录名带空格，测试单引号转义逻辑。
	dir := filepath.Join(t.TempDir(), "bin dir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	geminiPath := writeFakeBinary(t, dir, "gemini")
	t.Setenv("PATH", dir)

	// gemini 默认参数为 --experimental-acp，命令应被完整转义。
	p, ok := Resolve("gemini")
	if !ok || !p.Available {
		t.Fatalf("gemini should be available: %+v ok=%v", p, ok)
	}
	cmd := p.CommandLine()
	if !strings.Contains(cmd, "'"+geminiPath+"'") {
		t.Fatalf("command lacks quoted binary path: %s", cmd)
	}
	if !strings.Contains(cmd, "'--experimental-acp'") {
		t.Fatalf("command lacks quoted default args: %s", cmd)
	}
}

// TestResolvePrefersCandidatePath 验证候选绝对路径优先于 PATH 中的同名二进制。
// 用于确认 devin 不会误选到桌面启动器。
func TestResolvePrefersCandidatePath(t *testing.T) {
	// PATH 中放置同名假二进制，候选路径放置另一个假二进制。
	dir := t.TempDir()
	pathDevin := writeFakeBinary(t, dir, "devin")
	candidateDir := filepath.Join(t.TempDir(), "bin")
	if err := os.MkdirAll(candidateDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	candidate := writeFakeBinary(t, candidateDir, "devin")
	t.Setenv("PATH", dir)

	// resolveOne 应直接返回候选绝对路径而非 PATH 中的结果。
	resolved := resolveOne(Provider{Binary: "devin", Candidates: []string{candidate}})
	if !resolved.Available || resolved.Path != candidate {
		t.Fatalf("candidate path not preferred: %+v", resolved)
	}

	// 候选路径不存在时回退到 PATH 解析结果。
	fallback := resolveOne(Provider{Binary: "devin", Candidates: []string{filepath.Join(candidateDir, "missing")}})
	if !fallback.Available || fallback.Path != pathDevin {
		t.Fatalf("fallback to PATH failed: %+v", fallback)
	}
}
