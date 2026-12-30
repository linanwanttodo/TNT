// isSecurityConcern / throwIfFileIsSecurityConcern 测试。
// 来源：core/indexing/ignore.vitest.ts
package indexing

import (
	"errors"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

func TestIsSecurityConcernSecurityFileTypes(t *testing.T) {
	trueCases := []string{
		".env", ".env.local", ".env.production", "config/.env", "/path/to/.env", "file:///path/to/.env",
		"config.json", "config.yaml", "config.yml", "settings.json", "appsettings.json",
		"appsettings.development.json", "appsettings.production.json",
		"private.key", "certificate.pem", "server.crt", "keystore.jks", "ssl/server.key", "/etc/ssl/certs/server.pem",
		"database.db", "users.sqlite", "data.sqlite3", "app.mdb", "data/users.db",
		"app.secret", "api.secrets", "auth.json", "api.token", "access.token",
		"database.bak", "config.backup", "settings.old", "app.orig",
		"docker-compose.override.yml", "docker-compose.override.yaml",
		"id_rsa", "id_dsa", "id_ecdsa", "id_ed25519", "private.ppk", "secret.gpg",
	}
	for _, input := range trueCases {
		if !IsSecurityConcern(input) {
			t.Errorf("IsSecurityConcern(%q) = false, want true", input)
		}
	}
}

func TestIsSecurityConcernSecurityDirectories(t *testing.T) {
	trueCases := []string{
		".env/", "env/", ".env/config",
		".aws/", ".gcp/", ".azure/", ".kube/", ".docker/", ".aws/credentials", ".kube/config",
		"secrets/", ".secrets/", "private/", ".private/", "certs/", "certificates/", "keys/",
		".ssh/", ".gnupg/", ".gpg/",
		".tnt/config.json",
		"tmp/secrets/", "temp/secrets/", ".tmp/", "tmp/secrets/api.key",
	}
	for _, input := range trueCases {
		if !IsSecurityConcern(input) {
			t.Errorf("IsSecurityConcern(%q) = false, want true", input)
		}
	}
}

func TestIsSecurityConcernPathVariations(t *testing.T) {
	trueCases := []string{
		"/home/user/.env", "/var/www/.secrets/", "/etc/ssl/private.key",
		"file:///home/user/.env", "file:///var/secrets/api.key",
		"project/config/.env", "src/main/resources/application.secret", "backend/certs/server.key",
	}
	for _, input := range trueCases {
		if !IsSecurityConcern(input) {
			t.Errorf("IsSecurityConcern(%q) = false, want true", input)
		}
	}
}

func TestIsSecurityConcernNonSecurityFiles(t *testing.T) {
	falseCases := []string{
		"src/main.js", "components/App.tsx", "utils/helper.py", "models/User.java", "styles/main.css",
		"package.json", "tsconfig.json", "webpack.config.js", "babel.config.js", "jest.config.js",
		"README.md", "CHANGELOG.md", "docs/api.md", "LICENSE",
		"src/", "components/", "utils/", "tests/", "docs/",
		"environment.js", "config-template.json", "secret-utils.js", "token-validator.ts",
		"tokens.py", "tokens.go", "tokens.js", "credentials.py", "credentials.go", "credentials.ts",
		"token_manager.py", "credential_helper.js",
		"", "/",
	}
	for _, input := range falseCases {
		if IsSecurityConcern(input) {
			t.Errorf("IsSecurityConcern(%q) = true, want false", input)
		}
	}
}

func TestIsSecurityConcernEdgeCases(t *testing.T) {
	trueCases := []string{
		"backup.env.old", "config.json.bak", "server.key.backup",
		".env", "project/.env", "deeply/nested/path/.env",
	}
	for _, input := range trueCases {
		if !IsSecurityConcern(input) {
			t.Errorf("IsSecurityConcern(%q) = false, want true", input)
		}
	}
}

func TestIsSecurityConcernPatternMatchingConsistency(t *testing.T) {
	for _, pattern := range DEFAULT_SECURITY_IGNORE_FILETYPES {
		var testFile string
		switch {
		case strings.HasPrefix(pattern, "*."):
			testFile = "test" + pattern[1:]
		case strings.Contains(pattern, "*"):
			testFile = strings.Replace(pattern, "*", "test", 1)
		default:
			testFile = pattern
		}
		if !IsSecurityConcern(testFile) {
			t.Errorf("pattern %q -> file %q not flagged", pattern, testFile)
		}
	}
	for _, pattern := range DEFAULT_SECURITY_IGNORE_DIRS {
		if !IsSecurityConcern(pattern) {
			t.Errorf("dir pattern %q not flagged", pattern)
		}
		if !IsSecurityConcern(pattern + "testfile.txt") {
			t.Errorf("file in dir %q not flagged", pattern+"testfile.txt")
		}
	}
}

func TestIsSecurityConcernMatchesDefaultIgnoreInstance(t *testing.T) {
	for _, file := range []string{".env", "secrets/api.key", ".aws/credentials", "regular-file.js"} {
		if IsSecurityConcern(file) != DefaultFileAndFolderSecurityIgnores.Ignores(file) {
			t.Errorf("mismatch for %q", file)
		}
	}
}

func TestThrowIfFileIsSecurityConcern(t *testing.T) {
	err := ThrowIfFileIsSecurityConcern("/repo/prod.env")
	if err == nil {
		t.Fatal("expected error for credential file")
	}
	if !strings.Contains(err.Error(), "not allowed because it is a security concern") {
		t.Errorf("unexpected message: %v", err)
	}
	var tntErr *util.TntError
	if !errors.As(err, &tntErr) {
		t.Fatalf("expected TntError, got %T", err)
	}
	if tntErr.Reason != util.TntErrorReasonFileIsSecurityConcern {
		t.Errorf("reason = %q", tntErr.Reason)
	}

	dirErr := ThrowIfFileIsSecurityConcern("/repo/.aws/credentials")
	if dirErr == nil || !strings.Contains(dirErr.Error(), "Do not attempt to read or edit this file in any way") {
		t.Errorf("unexpected dir error: %v", dirErr)
	}

	if err := ThrowIfFileIsSecurityConcern("/repo/src/main.ts"); err != nil {
		t.Errorf("ordinary path refused: %v", err)
	}
	if err := ThrowIfFileIsSecurityConcern("file:///repo/secrets/api.pem"); err == nil {
		t.Error("file:// URI should be refused")
	}
}
