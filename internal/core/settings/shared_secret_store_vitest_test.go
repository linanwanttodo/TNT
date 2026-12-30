// 共享密钥存储测试：跨实例往返、不落明文/名称、权限收紧、路径逃逸、
// 覆盖/删除、篡改读取、符号链接拒绝、名称/值校验与主密钥原子发布。
//
// 来源：core/settings/sharedSecretStore.vitest.ts
package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

const testSecret = "sk-test-do-not-leak-1234567890"

func TestSharedSecretStore(t *testing.T) {
	t.Run("round-trips across independent instances", func(t *testing.T) {
		globalDir := t.TempDir()
		writer := CreateSharedSecretStore(globalDir)
		if err := writer.Store("model:deepseek-flash", testSecret); err != nil {
			t.Fatal(err)
		}
		reader := CreateSharedSecretStore(globalDir)
		if value, ok := reader.Get("model:deepseek-flash"); !ok || value != testSecret {
			t.Fatalf("read = %q, %v", value, ok)
		}
		if _, ok := reader.Get("model:missing"); ok {
			t.Fatal("missing secret should not resolve")
		}
	})

	t.Run("never stores plaintext or name on disk", func(t *testing.T) {
		globalDir := t.TempDir()
		if err := CreateSharedSecretStore(globalDir).Store("model:deepseek-flash", testSecret); err != nil {
			t.Fatal(err)
		}
		dir := SharedSecretsDir(globalDir)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if strings.Contains(entry.Name(), "deepseek") {
				t.Fatalf("entry name leaks secret name: %s", entry.Name())
			}
			content, err := os.ReadFile(filepath.Join(dir, entry.Name()))
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(content), testSecret) {
				t.Fatalf("file %s contains plaintext secret", entry.Name())
			}
		}
	})

	t.Run("tightens directory and file permissions", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("chmod semantics differ on Windows")
		}
		globalDir := t.TempDir()
		dir := SharedSecretsDir(globalDir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := CreateSharedSecretStore(globalDir).Store("model:a", testSecret); err != nil {
			t.Fatal(err)
		}
		if info, _ := os.Stat(dir); info.Mode().Perm() != 0o700 {
			t.Fatalf("dir mode = %o", info.Mode().Perm())
		}
		entries, _ := os.ReadDir(dir)
		binFile := ""
		for _, entry := range entries {
			info, _ := os.Stat(filepath.Join(dir, entry.Name()))
			if info.Mode().Perm() != 0o600 {
				t.Fatalf("entry %s mode = %o", entry.Name(), info.Mode().Perm())
			}
			if strings.HasSuffix(entry.Name(), ".bin") {
				binFile = filepath.Join(dir, entry.Name())
			}
		}
		if err := os.Chmod(binFile, 0o644); err != nil {
			t.Fatal(err)
		}
		if value, ok := CreateSharedSecretStore(globalDir).Get("model:a"); !ok || value != testSecret {
			t.Fatal("read after loosening should succeed")
		}
		if info, _ := os.Stat(binFile); info.Mode().Perm() != 0o600 {
			t.Fatalf("reading must re-tighten file mode: %o", info.Mode().Perm())
		}
	})

	t.Run("traversal-shaped name cannot escape secrets dir", func(t *testing.T) {
		globalDir := t.TempDir()
		store := CreateSharedSecretStore(globalDir)
		if err := store.Store("../../etc/passwd", testSecret); err != nil {
			t.Fatal(err)
		}
		if value, ok := store.Get("../../etc/passwd"); !ok || value != testSecret {
			t.Fatalf("read = %q, %v", value, ok)
		}
		if _, err := os.Stat(filepath.Join(globalDir, "etc")); err == nil {
			t.Fatal("path escaped secrets dir")
		}
		entries, _ := os.ReadDir(SharedSecretsDir(globalDir))
		if len(entries) != 2 {
			t.Fatalf("entries = %d, want 2 (master key + secret)", len(entries))
		}
	})

	t.Run("overwrites and deletes", func(t *testing.T) {
		store := CreateSharedSecretStore(t.TempDir())
		if err := store.Store("model:a", testSecret); err != nil {
			t.Fatal(err)
		}
		if err := store.Store("model:a", "sk-rotated"); err != nil {
			t.Fatal(err)
		}
		if value, _ := store.Get("model:a"); value != "sk-rotated" {
			t.Fatalf("value = %q", value)
		}
		store.Delete("model:a")
		if _, ok := store.Get("model:a"); ok {
			t.Fatal("deleted secret should be absent")
		}
		store.Delete("model:a")
	})

	t.Run("corrupt or tampered ciphertext reads as missing", func(t *testing.T) {
		globalDir := t.TempDir()
		store := CreateSharedSecretStore(globalDir)
		if err := store.Store("model:a", testSecret); err != nil {
			t.Fatal(err)
		}
		dir := SharedSecretsDir(globalDir)
		entries, _ := os.ReadDir(dir)
		binFile := ""
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".bin") {
				binFile = filepath.Join(dir, entry.Name())
			}
		}
		data, _ := os.ReadFile(binFile)
		var envelope map[string]any
		if err := json.Unmarshal(data, &envelope); err != nil {
			t.Fatal(err)
		}
		envelope["data"] = "dGFtcGVyZWQ=" // "tampered"
		tampered, _ := json.Marshal(envelope)
		if err := os.WriteFile(binFile, tampered, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, ok := store.Get("model:a"); ok {
			t.Fatal("tampered ciphertext must read as missing")
		}
		if err := os.WriteFile(binFile, []byte("not json at all"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, ok := store.Get("model:a"); ok {
			t.Fatal("corrupt envelope must read as missing")
		}
	})

	t.Run("refuses symlinked secrets directory", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("symlink creation requires privileges on Windows")
		}
		globalDir := t.TempDir()
		elsewhere := t.TempDir()
		if err := os.Symlink(elsewhere, SharedSecretsDir(globalDir)); err != nil {
			t.Fatal(err)
		}
		store := CreateSharedSecretStore(globalDir)
		if err := store.Store("model:a", testSecret); err == nil || !strings.Contains(err.Error(), "symbolic link") {
			t.Fatalf("store error = %v", err)
		}
		if _, ok := store.Get("model:a"); ok {
			t.Fatal("symlinked store must not resolve")
		}
		entries, _ := os.ReadDir(elsewhere)
		if len(entries) != 0 {
			t.Fatalf("wrote through symlink: %v", entries)
		}
	})

	t.Run("rejects empty names and values without echoing", func(t *testing.T) {
		store := CreateSharedSecretStore(t.TempDir())
		if err := store.Store("", testSecret); err == nil || err.Error() != "Invalid secret name." {
			t.Fatalf("empty name error = %v", err)
		}
		if err := store.Store("model:a", ""); err == nil || err.Error() != "Invalid secret value." {
			t.Fatalf("empty value error = %v", err)
		}
	})

	t.Run("publishes master key whole without staging files", func(t *testing.T) {
		globalDir := t.TempDir()
		store := CreateSharedSecretStore(globalDir)
		if err := store.Store("model:a", testSecret); err != nil {
			t.Fatal(err)
		}
		dir := SharedSecretsDir(globalDir)
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			if strings.Contains(entry.Name(), ".tmp-") {
				t.Fatalf("staging file left behind: %s", entry.Name())
			}
		}
		key, err := os.ReadFile(filepath.Join(dir, ".master-key"))
		if err != nil {
			t.Fatal(err)
		}
		if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(string(key)) {
			t.Fatalf("master key = %q", key)
		}
	})
}
