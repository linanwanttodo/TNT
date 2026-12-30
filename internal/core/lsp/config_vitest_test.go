// 文件用途：core/lsp/config.ts 的单元测试：声明解析、根标记匹配（含一级 glob）、
// 项目本地 bin 与 PATH 的命令解析。
// 来源：core/lsp/config.vitest.ts
package lsp

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestParseLspServerDeclaration(t *testing.T) {
	parsed := ParseLspServerDeclaration(map[string]any{
		"command":             "pyright-langserver",
		"args":                []any{"--stdio"},
		"extensionToLanguage": map[string]any{".py": "python"},
		"rootMarkers":         []any{"pyproject.toml"},
		"installHint":         "npm install -g pyright",
	})
	if parsed == nil {
		t.Fatal("expected declaration to parse")
	}
	if parsed.Command != "pyright-langserver" {
		t.Errorf("command = %s", parsed.Command)
	}
	if len(parsed.Args) != 1 || parsed.Args[0] != "--stdio" {
		t.Errorf("args = %v", parsed.Args)
	}
	if parsed.ExtensionToLanguage[".py"] != "python" {
		t.Errorf("extensionToLanguage = %v", parsed.ExtensionToLanguage)
	}
	if len(parsed.RootMarkers) != 1 || parsed.RootMarkers[0] != "pyproject.toml" {
		t.Errorf("rootMarkers = %v", parsed.RootMarkers)
	}
	if parsed.InstallHint != "npm install -g pyright" {
		t.Errorf("installHint = %s", parsed.InstallHint)
	}
	if rejected := ParseLspServerDeclaration(map[string]any{"args": []any{"--stdio"}}); rejected != nil {
		t.Errorf("expected nil for missing command, got %+v", rejected)
	}
}

func TestHasRootMarkers(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"Cargo.toml", "project.cabal"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	if !HasRootMarkers(dir, []string{"Cargo.toml"}) {
		t.Error("Cargo.toml should match")
	}
	if !HasRootMarkers(dir, []string{"*.cabal"}) {
		t.Error("*.cabal glob should match")
	}
	if HasRootMarkers(dir, []string{"go.mod"}) {
		t.Error("go.mod should not match")
	}
	if HasRootMarkers(dir, []string{}) {
		t.Error("empty marker list should not match")
	}
}

func TestResolveLspCommand(t *testing.T) {
	dir := t.TempDir()
	binDir := filepath.Join(dir, "node_modules", ".bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte("{}"), 0o644); err != nil {
		t.Fatalf("write package.json: %v", err)
	}
	local := filepath.Join(binDir, "typescript-language-server")
	if err := os.WriteFile(local, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write local server: %v", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(local, 0o755); err != nil {
			t.Fatalf("chmod: %v", err)
		}
	}

	found := false
	for _, candidate := range LocalBinDirectories(dir) {
		if candidate == binDir {
			found = true
		}
	}
	if !found {
		t.Fatalf("localBinDirectories missing %s", binDir)
	}

	resolved := ResolveLspCommand("typescript-language-server", dir, "", runtime.GOOS)
	if runtime.GOOS != "windows" {
		if resolved == nil || *resolved != local {
			t.Fatalf("resolved = %v, want %s", resolved, local)
		}
	}
	if missing := ResolveLspCommand("tnt-missing-server", dir, "", runtime.GOOS); missing != nil {
		t.Fatalf("expected nil for missing server, got %s", *missing)
	}
}
