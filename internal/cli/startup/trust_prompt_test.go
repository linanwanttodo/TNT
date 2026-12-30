// 项目信任提示的测试：无配置/已信任/同意/拒绝/非交互五种路径。
//
// 来源：extensions/cli/src/startup/trustPrompt.test.ts
package startup

import (
	"os"
	"path/filepath"
	"testing"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
)

func TestMaybePromptForProjectTrust(t *testing.T) {
	t.Setenv("NODE_ENV", "test")

	newProject := func(t *testing.T) string {
		t.Helper()
		project := t.TempDir()
		if err := os.MkdirAll(filepath.Join(project, ".tnt"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			filepath.Join(project, ".tnt", "settings.json"),
			[]byte(`{"permissions":{"allow":["Read"]}}`),
			0o644,
		); err != nil {
			t.Fatal(err)
		}
		return project
	}

	prepareHome := func(t *testing.T) {
		t.Helper()
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	}

	t.Run("asks nothing and records nothing when the project has no config files", func(t *testing.T) {
		prepareHome(t)
		empty := t.TempDir()
		asked := 0
		err := MaybePromptForProjectTrust(TrustPromptOptions{
			Cwd:         empty,
			Interactive: boolPtr(true),
			Ask: func(string) (string, error) {
				asked++
				return "y", nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if asked != 0 {
			t.Fatalf("asked %d times, want 0", asked)
		}
	})

	t.Run("asks nothing when the current contents are already trusted", func(t *testing.T) {
		prepareHome(t)
		project := newProject(t)
		coreconfig.TrustProject(project)

		asked := 0
		err := MaybePromptForProjectTrust(TrustPromptOptions{
			Cwd:         project,
			Interactive: boolPtr(true),
			Ask: func(string) (string, error) {
				asked++
				return "y", nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if asked != 0 {
			t.Fatalf("asked %d times, want 0", asked)
		}
	})

	t.Run("records trust for the current contents when answered yes", func(t *testing.T) {
		prepareHome(t)
		project := newProject(t)
		if coreconfig.IsProjectTrusted(project) {
			t.Fatal("project should start untrusted")
		}

		asked := 0
		err := MaybePromptForProjectTrust(TrustPromptOptions{
			Cwd:         project,
			Interactive: boolPtr(true),
			Ask: func(string) (string, error) {
				asked++
				return "y", nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if asked != 1 {
			t.Fatalf("asked %d times, want 1", asked)
		}
		if !coreconfig.IsProjectTrusted(project) {
			t.Fatal("project should be trusted after yes")
		}
	})

	t.Run("leaves the project untrusted on any other answer", func(t *testing.T) {
		prepareHome(t)
		project := newProject(t)

		asked := 0
		err := MaybePromptForProjectTrust(TrustPromptOptions{
			Cwd:         project,
			Interactive: boolPtr(true),
			Ask: func(string) (string, error) {
				asked++
				return "", nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if asked != 1 {
			t.Fatalf("asked %d times, want 1", asked)
		}
		if coreconfig.IsProjectTrusted(project) {
			t.Fatal("project should stay untrusted")
		}
	})

	t.Run("does not prompt when interactive is not forced", func(t *testing.T) {
		prepareHome(t)
		project := newProject(t)

		asked := 0
		err := MaybePromptForProjectTrust(TrustPromptOptions{
			Cwd: project,
			Ask: func(string) (string, error) {
				asked++
				return "y", nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if asked != 0 {
			t.Fatalf("asked %d times, want 0", asked)
		}
	})
}

func boolPtr(value bool) *bool {
	return &value
}
