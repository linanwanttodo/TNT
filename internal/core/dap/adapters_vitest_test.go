// DAP 适配器配置测试（翻译自 core/dap/adapters.vitest.ts）。
//
// 来源：core/dap/adapters.vitest.ts
package dap

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func tempProject(t *testing.T, config any) string {
	t.Helper()
	dir := t.TempDir()
	if config != nil {
		tntDir := filepath.Join(dir, ".tnt")
		if err := os.MkdirAll(tntDir, 0o755); err != nil {
			t.Fatal(err)
		}
		data, err := json.Marshal(config)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(tntDir, "dap.json"), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func testExecutable(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe
}

func TestGetDapAdapterConfigsDefaults(t *testing.T) {
	configs := GetDapAdapterConfigs(tempProject(t, nil))
	for _, name := range []string{"debugpy", "dlv", "gdb", "lldb-dap"} {
		if _, ok := configs[name]; !ok {
			t.Fatalf("missing default adapter %s", name)
		}
	}
	if configs["dlv"].ConnectMode != DapConnectModeTCP {
		t.Fatalf("dlv connectMode = %q", configs["dlv"].ConnectMode)
	}
	if configs["debugpy"].Command != "python3" {
		t.Fatalf("debugpy command = %q", configs["debugpy"].Command)
	}
}

func TestGetDapAdapterConfigsMergesProjectOverride(t *testing.T) {
	exe := testExecutable(t)
	dir := tempProject(t, map[string]any{
		"adapters": map[string]any{
			"fake": map[string]any{
				"command":   exe,
				"args":      []string{"adapter.js"},
				"fileTypes": []string{".xyz"},
			},
			"debugpy": map[string]any{
				"args": []string{"-m", "debugpy.adapter", "--log-to-stderr"},
			},
		},
	})
	configs := GetDapAdapterConfigs(dir)
	if configs["fake"].Command != exe {
		t.Fatalf("fake.command = %q", configs["fake"].Command)
	}
	if !reflect.DeepEqual(configs["fake"].FileTypes, []string{".xyz"}) {
		t.Fatalf("fake.fileTypes = %v", configs["fake"].FileTypes)
	}
	if configs["debugpy"].Command != "python3" {
		t.Fatalf("debugpy.command = %q", configs["debugpy"].Command)
	}
	if !reflect.DeepEqual(configs["debugpy"].Args, []string{"-m", "debugpy.adapter", "--log-to-stderr"}) {
		t.Fatalf("debugpy.args = %v", configs["debugpy"].Args)
	}
	if !reflect.DeepEqual(configs["debugpy"].LaunchDefaults, map[string]any{"justMyCode": true}) {
		t.Fatalf("debugpy.launchDefaults = %v", configs["debugpy"].LaunchDefaults)
	}
}

func TestGetDapAdapterConfigsIgnoresEntryWithoutCommand(t *testing.T) {
	dir := tempProject(t, map[string]any{
		"adapters": map[string]any{"broken": map[string]any{"args": []string{"x"}}},
	})
	configs := GetDapAdapterConfigs(dir)
	if _, ok := configs["broken"]; ok {
		t.Fatal("broken adapter should be ignored")
	}
}

func TestResolveDapAdapter(t *testing.T) {
	exe := testExecutable(t)
	dir := tempProject(t, map[string]any{
		"adapters": map[string]any{
			"present": map[string]any{"command": exe},
			"absent":  map[string]any{"command": "tnt-no-such-debug-adapter-binary"},
		},
	})
	if got := ResolveDapAdapter("present", dir); got == nil || got.ResolvedCommand != exe {
		t.Fatalf("present = %#v", got)
	}
	if ResolveDapAdapter("absent", dir) != nil {
		t.Fatal("absent should be nil")
	}
	if ResolveDapAdapter("unknown", dir) != nil {
		t.Fatal("unknown should be nil")
	}
}

func TestSelectLaunchAdapter(t *testing.T) {
	exe := testExecutable(t)
	dir := tempProject(t, map[string]any{
		"adapters": map[string]any{
			"present": map[string]any{"command": exe, "fileTypes": []string{".xyz"}},
			"absent":  map[string]any{"command": "tnt-no-such-debug-adapter-binary", "fileTypes": []string{".qrs"}},
		},
	})
	ok := SelectLaunchAdapter(filepath.Join(dir, "a.xyz"), dir, "")
	if ok.Kind != "adapter" {
		t.Fatalf("kind = %q", ok.Kind)
	}
	missing := SelectLaunchAdapter(filepath.Join(dir, "a.qrs"), dir, "")
	if missing.Kind != "unavailable" || missing.Name != "absent" || missing.Command != "tnt-no-such-debug-adapter-binary" {
		t.Fatalf("missing = %#v", missing)
	}
	if got := SelectLaunchAdapter(filepath.Join(dir, "a.unknown"), dir, ""); got.Kind != "none" {
		t.Fatalf("unknown kind = %q", got.Kind)
	}
}

func TestFindExecutable(t *testing.T) {
	exe := testExecutable(t)
	if got := FindExecutable(exe); got == nil || *got != exe {
		t.Fatalf("FindExecutable(exe) = %v", got)
	}
	if FindExecutable("tnt-no-such-debug-adapter-binary") != nil {
		t.Fatal("missing binary should return nil")
	}
}
