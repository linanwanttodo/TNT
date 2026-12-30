// `checks` 在非 git 仓库里检测不到 PR 时必须说明原因并以非零退出，而不是打印空状态列表。
// 来源：extensions/cli/e2e/checks-no-pr.test.ts
package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChecksOutsideRepository(t *testing.T) {
	ctx := createTestContext(t)
	globalDir := filepath.Join(ctx.TestDir, ".tnt")
	if err := os.MkdirAll(globalDir, 0o755); err != nil {
		t.Fatalf("mkdir global dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(globalDir, "settings.json"), []byte(`{"locale":"en"}`), 0o644); err != nil {
		t.Fatalf("write settings.json: %v", err)
	}

	result := runCLI(t, ctx, CLIRunOptions{
		Args:    []string{"checks"},
		Env:     map[string]string{"TNT_GLOBAL_DIR": globalDir},
		Timeout: 30_000_000_000,
	})

	if result.ExitCode != 1 {
		t.Errorf("exit code = %d, want 1", result.ExitCode)
	}
	output := result.Stdout + "\n" + result.Stderr
	for _, needle := range []string{
		"Auto-detecting PR from current branch",
		"Could not detect a PR",
		"Please provide a PR URL",
	} {
		if !strings.Contains(output, needle) {
			t.Errorf("output missing %q: %q", needle, output)
		}
	}
}
