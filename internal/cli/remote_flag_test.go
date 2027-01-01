package cli_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli"
)

// `tnt --remote` 未登录时必须直接说明需要登录，而不是启动本地会话。
func TestRootRemoteFlagRequiresLogin(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	t.Setenv("TNT_TEST", "true")
	var stdout, stderr bytes.Buffer
	code := cli.Run([]string{"--remote"}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 (stdout=%q stderr=%q)", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "signed-in account") {
		t.Fatalf("stderr should explain the sign-in requirement, got %q", stderr.String())
	}
}
