// 会议外部内核加载测试：追加发现、开关覆盖、坏文件告警。
//
// 来源：extensions/cli/src/meeting/kernels.test.ts
package meeting

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeJSONFile(t *testing.T, file string, value any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

type homeFixture struct {
	settings any
	zed      any
}

func makeHome(t *testing.T, options homeFixture) string {
	t.Helper()
	home := t.TempDir()
	if options.settings != nil {
		writeJSONFile(t, filepath.Join(home, ".tnt", "settings.json"), options.settings)
	}
	if options.zed != nil {
		writeJSONFile(t, filepath.Join(home, ".config", "zed", "settings.json"), options.zed)
	}
	return home
}

func TestLoadMeetingKernels(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", "")

	t.Run("appends discovered external backends after configured kernels", func(t *testing.T) {
		home := makeHome(t, homeFixture{
			settings: map[string]any{"acp": map[string]any{
				"kernels": []any{map[string]any{"id": "mine", "name": "Mine", "command": "/usr/bin/mine"}},
			}},
			zed: map[string]any{"agent_servers": map[string]any{
				"Zed Agent": map[string]any{"command": "/usr/bin/zed-agent", "args": []string{"acp"}},
			}},
		})
		cwd := t.TempDir()
		kernels, errors := LoadMeetingKernels(cwd, &KernelsLoadOptions{HomeDir: home})
		if len(errors) != 0 {
			t.Fatalf("errors = %v", errors)
		}
		var ids []string
		for _, kernel := range kernels {
			ids = append(ids, kernel.ID)
		}
		if strings.Join(ids, ",") != "mine,zed-agent" {
			t.Fatalf("ids = %v", ids)
		}
		discovered := kernels[1]
		if discovered.Name != "Zed Agent" || discovered.Command != "/usr/bin/zed-agent" || discovered.Source != "Zed" {
			t.Fatalf("discovered = %+v", discovered)
		}
	})

	t.Run("skips discovery when acp.discoverExternal is false", func(t *testing.T) {
		home := makeHome(t, homeFixture{
			settings: map[string]any{"acp": map[string]any{"discoverExternal": false}},
			zed: map[string]any{"agent_servers": map[string]any{
				"Zed Agent": map[string]any{"command": "/usr/bin/zed-agent"},
			}},
		})
		cwd := t.TempDir()
		kernels, _ := LoadMeetingKernels(cwd, &KernelsLoadOptions{HomeDir: home})
		if len(kernels) != 0 {
			t.Fatalf("kernels = %+v", kernels)
		}
	})

	t.Run("lets project settings override the discovery switch", func(t *testing.T) {
		home := makeHome(t, homeFixture{
			settings: map[string]any{"acp": map[string]any{"discoverExternal": false}},
			zed: map[string]any{"agent_servers": map[string]any{
				"Zed Agent": map[string]any{"command": "/usr/bin/zed-agent"},
			}},
		})
		cwd := t.TempDir()
		writeJSONFile(t, filepath.Join(cwd, ".tnt", "settings.json"), map[string]any{
			"acp": map[string]any{"discoverExternal": true},
		})
		kernels, _ := LoadMeetingKernels(cwd, &KernelsLoadOptions{HomeDir: home})
		if len(kernels) != 1 || kernels[0].ID != "zed-agent" {
			t.Fatalf("kernels = %+v", kernels)
		}
	})

	t.Run("reports malformed external configs without losing configured kernels", func(t *testing.T) {
		home := makeHome(t, homeFixture{
			settings: map[string]any{"acp": map[string]any{
				"kernels": []any{map[string]any{"id": "mine", "name": "Mine", "command": "/usr/bin/mine"}},
			}},
		})
		zedDir := filepath.Join(home, ".config", "zed")
		if err := os.MkdirAll(zedDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(zedDir, "settings.json"), []byte("{ broken"), 0o644); err != nil {
			t.Fatal(err)
		}
		cwd := t.TempDir()
		kernels, errors := LoadMeetingKernels(cwd, &KernelsLoadOptions{HomeDir: home})
		if len(kernels) != 1 || kernels[0].ID != "mine" {
			t.Fatalf("kernels = %+v", kernels)
		}
		found := false
		for _, detail := range errors {
			if strings.Contains(detail, "invalid JSON") {
				found = true
			}
		}
		if !found {
			t.Fatalf("errors = %v, want invalid JSON warning", errors)
		}
	})
}
