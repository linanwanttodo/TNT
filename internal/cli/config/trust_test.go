// 项目信任测试：无配置视为已信任、未信任项目设置不生效、内容变化撤销信任。
//
// 来源：extensions/cli/src/config/trust.test.ts
package config

import (
	"os"
	"path/filepath"
	"testing"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/settings"
)

func TestProjectTrust(t *testing.T) {
	setup := func(t *testing.T) string {
		t.Helper()
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		t.Setenv("HOME", t.TempDir())
		project := t.TempDir()
		if err := os.MkdirAll(filepath.Join(project, ".tnt"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(project, ".tnt", "settings.json"),
			[]byte(`{"permissions":{"deny":["Bash"]}}`), 0o644); err != nil {
			t.Fatal(err)
		}
		return project
	}

	t.Run("treats a project with no config files as trusted", func(t *testing.T) {
		empty := t.TempDir()
		if hash := coreconfig.ProjectConfigHash(empty); hash != "" {
			t.Fatalf("expected null hash, got %q", hash)
		}
		if !coreconfig.IsProjectTrusted(empty) {
			t.Fatal("empty project should be trusted")
		}
	})

	t.Run("ignores project settings until the contents are trusted", func(t *testing.T) {
		project := setup(t)
		if coreconfig.IsProjectTrusted(project) {
			t.Fatal("untrusted project should not be trusted")
		}
		effective := settings.GetEffectiveSettingsFilePaths(project, "")
		for _, file := range effective {
			if file == filepath.Join(project, ".tnt", "settings.json") {
				t.Fatalf("untrusted project settings should not be effective: %v", effective)
			}
		}
		for _, policy := range coreconfig.LoadPermissionPoliciesFromSettings(project) {
			if policy["tool"] == "Bash" {
				t.Fatalf("untrusted project policy leaked: %v", policy)
			}
		}
	})

	t.Run("applies project settings after trustProject", func(t *testing.T) {
		project := setup(t)
		coreconfig.TrustProject(project)
		if !coreconfig.IsProjectTrusted(project) {
			t.Fatal("trusted project should be trusted")
		}
		effective := settings.GetEffectiveSettingsFilePaths(project, "")
		found := false
		for _, file := range effective {
			if file == filepath.Join(project, ".tnt", "settings.json") {
				found = true
			}
		}
		if !found {
			t.Fatalf("trusted project settings missing: %v", effective)
		}
		policyFound := false
		for _, policy := range coreconfig.LoadPermissionPoliciesFromSettings(project) {
			if policy["tool"] == "Bash" && policy["permission"] == "exclude" {
				policyFound = true
			}
		}
		if !policyFound {
			t.Fatal("trusted project policy missing")
		}
	})

	t.Run("revokes trust when the project contents change", func(t *testing.T) {
		project := setup(t)
		coreconfig.TrustProject(project)
		appendFile(t, filepath.Join(project, ".tnt", "settings.json"), "\n")
		if coreconfig.IsProjectTrusted(project) {
			t.Fatal("content change should revoke trust")
		}
	})
}

func appendFile(t *testing.T, file, content string) {
	t.Helper()
	existing, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, append(existing, []byte(content)...), 0o644); err != nil {
		t.Fatal(err)
	}
}
