// LocalPlatformClient 移植测试：~/.tnt/.env、workspace .env、process.env 的优先级。
//
// 来源：core/config/yaml/LocalPlatformClient.vitest.ts
package yaml

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

type testIDE struct {
	core.IDE
	workspaceDirs []string
	fileExists    func(string) (bool, error)
	readFile      func(string) (string, error)
}

func (t *testIDE) GetWorkspaceDirs(ctx context.Context) ([]string, error) {
	return t.workspaceDirs, nil
}
func (t *testIDE) FileExists(ctx context.Context, fileURI string) (bool, error) {
	if t.fileExists != nil {
		return t.fileExists(fileURI)
	}
	return false, nil
}
func (t *testIDE) ReadFile(ctx context.Context, fileURI string) (string, error) {
	if t.readFile != nil {
		return t.readFile(fileURI)
	}
	return "", nil
}

func newTestClientIDE() *testIDE {
	return &testIDE{workspaceDirs: []string{"/workspace"}}
}

func testFQSN(name string) FQSN {
	return FQSN{
		PackageSlugs: []PackageSlug{{OwnerSlug: "test-owner-slug", PackageSlug: "test-package-slug"}},
		SecretName:   name,
	}
}

func TestCannotResolveMissingFQSN(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	_ = os.Unsetenv("TEST_CONTINUE_SECRET_KEY")
	client := NewLocalPlatformClient(newTestClientIDE())
	results := client.ResolveFQSNs(context.Background(), []FQSN{testFQSN("TEST_CONTINUE_SECRET_KEY")})
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
	if results[0] != nil {
		t.Fatalf("expected not found, got %+v", results[0])
	}
}

func TestReadsSecretsFromGlobalDotEnv(t *testing.T) {
	globalDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)
	secretValue := "42"
	if err := os.WriteFile(filepath.Join(globalDir, ".env"), []byte("TEST_CONTINUE_SECRET_KEY="+secretValue+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	client := NewLocalPlatformClient(newTestClientIDE())
	results := client.ResolveFQSNs(context.Background(), []FQSN{testFQSN("TEST_CONTINUE_SECRET_KEY")})
	if len(results) != 1 || results[0] == nil || results[0].Value != secretValue {
		t.Fatalf("unexpected results: %+v", results)
	}
}

func TestReadsSecretsFromWorkspaceEnvFiles(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	ide := newTestClientIDE()
	ide.fileExists = func(uri string) (bool, error) { return strings.Contains(uri, ".env"), nil }
	ide.readFile = func(uri string) (string, error) {
		if strings.Contains(uri, ".tnt/.env") {
			return "TEST_CONTINUE_SECRET_KEY=continue-dir-7\n", nil
		}
		if strings.Contains(uri, ".env") {
			return "TEST_WORKSPACE_SECRET_KEY=workspace-9\n", nil
		}
		return "", nil
	}
	client := NewLocalPlatformClient(ide)
	results := client.ResolveFQSNs(context.Background(), []FQSN{
		testFQSN("TEST_CONTINUE_SECRET_KEY"),
		testFQSN("TEST_WORKSPACE_SECRET_KEY"),
	})
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	if results[0] == nil || !strings.Contains(results[0].Value, "continue-dir-7") {
		t.Fatalf("unexpected first result: %+v", results[0])
	}
	if results[1] == nil || !strings.Contains(results[1].Value, "workspace-9") {
		t.Fatalf("unexpected second result: %+v", results[1])
	}
}

func TestWorkspaceTntEnvBeforeWorkspaceDotEnv(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	ide := newTestClientIDE()
	ide.fileExists = func(uri string) (bool, error) { return strings.Contains(uri, ".env"), nil }
	ide.readFile = func(uri string) (string, error) {
		if strings.Contains(uri, ".tnt/.env") {
			return "TEST_CONTINUE_SECRET_KEY=continue-dir-7\n", nil
		}
		return "TEST_CONTINUE_SECRET_KEY=workspace-9\n", nil
	}
	client := NewLocalPlatformClient(ide)
	results := client.ResolveFQSNs(context.Background(), []FQSN{testFQSN("TEST_CONTINUE_SECRET_KEY")})
	if results[0] == nil || !strings.Contains(results[0].Value, "continue-dir-7") {
		t.Fatalf("workspace .tnt/.env should win: %+v", results[0])
	}
	if strings.Contains(results[0].Value, "workspace-9") {
		t.Fatalf("workspace .env must not override: %+v", results[0])
	}
}

func TestResolvesFromProcessEnv(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	t.Setenv("TEST_CONTINUE_SECRET_KEY", "secret-from-process-env")
	ide := newTestClientIDE()
	ide.fileExists = func(string) (bool, error) { return false, nil }
	client := NewLocalPlatformClient(ide)
	results := client.ResolveFQSNs(context.Background(), []FQSN{testFQSN("TEST_CONTINUE_SECRET_KEY")})
	result := results[0]
	if result == nil || !result.Found || result.Value != "secret-from-process-env" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.SecretLocation == nil || result.SecretLocation.SecretType != SecretTypeProcessEnv {
		t.Fatalf("unexpected location: %+v", result.SecretLocation)
	}
	if result.SecretLocation.SecretName != "TEST_CONTINUE_SECRET_KEY" {
		t.Fatalf("unexpected secret name: %+v", result.SecretLocation)
	}
}

func TestReturnsNotFoundWhenMissingEverywhere(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	_ = os.Unsetenv("TEST_CONTINUE_SECRET_KEY")
	ide := newTestClientIDE()
	ide.fileExists = func(string) (bool, error) { return false, nil }
	client := NewLocalPlatformClient(ide)
	results := client.ResolveFQSNs(context.Background(), []FQSN{testFQSN("TEST_CONTINUE_SECRET_KEY")})
	if len(results) != 1 || results[0] != nil {
		t.Fatalf("unexpected results: %+v", results)
	}
}

func TestLocalDotEnvPrioritizedOverProcessEnv(t *testing.T) {
	globalDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)
	if err := os.WriteFile(filepath.Join(globalDir, ".env"), []byte("TEST_CONTINUE_SECRET_KEY=secret-from-local-dot-continue-env\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_CONTINUE_SECRET_KEY", "secret-from-process-env-should-be-ignored")
	client := NewLocalPlatformClient(newTestClientIDE())
	results := client.ResolveFQSNs(context.Background(), []FQSN{testFQSN("TEST_CONTINUE_SECRET_KEY")})
	if results[0] == nil || results[0].Value != "secret-from-local-dot-continue-env" {
		t.Fatalf("unexpected result: %+v", results[0])
	}
	if results[0].SecretLocation.SecretType != SecretTypeLocalEnv {
		t.Fatalf("unexpected secret type: %v", results[0].SecretLocation.SecretType)
	}
}

func TestWorkspaceEnvPrioritizedOverProcessEnv(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	ide := newTestClientIDE()
	ide.fileExists = func(uri string) (bool, error) { return strings.Contains(uri, ".tnt/.env"), nil }
	ide.readFile = func(uri string) (string, error) {
		return "TEST_CONTINUE_SECRET_KEY=secret-from-workspace-continue-env\n", nil
	}
	t.Setenv("TEST_CONTINUE_SECRET_KEY", "secret-from-process-env-should-be-ignored")
	client := NewLocalPlatformClient(ide)
	results := client.ResolveFQSNs(context.Background(), []FQSN{testFQSN("TEST_CONTINUE_SECRET_KEY")})
	if results[0] == nil || results[0].Value != "secret-from-workspace-continue-env" {
		t.Fatalf("unexpected result: %+v", results[0])
	}
	if results[0].SecretLocation.SecretType != SecretTypeLocalEnv {
		t.Fatalf("unexpected secret type: %v", results[0].SecretLocation.SecretType)
	}
}
