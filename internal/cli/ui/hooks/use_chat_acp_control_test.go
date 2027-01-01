// 内置 ACP 控制端接线的开关与环境变量测试。
package hooks

import (
	"os"
	"testing"

	acp "github.com/linanwanttodo/TNT/internal/cli/acp"
)

func TestSetupACPControlStartsAndStopsSocket(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	t.Setenv("TNT_ACP_CONTROL", "")
	stop := setupACPControl(&ChatController{})
	if _, err := os.Stat(acp.ControlSocketPath()); err != nil {
		t.Fatalf("control socket not created: %v", err)
	}
	stop()
	if _, err := os.Stat(acp.ControlSocketPath()); err == nil {
		t.Fatalf("control socket not removed on cleanup")
	}
}

func TestSetupACPControlDisabledByEnv(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	t.Setenv("TNT_ACP_CONTROL", "off")
	stop := setupACPControl(&ChatController{})
	defer stop()
	if _, err := os.Stat(acp.ControlSocketPath()); err == nil {
		t.Fatalf("control socket should not be created when disabled")
	}
}
