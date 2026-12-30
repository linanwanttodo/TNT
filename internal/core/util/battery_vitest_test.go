// 电池读取测试：Linux sysfs 聚合、macOS pmset、Windows Win32_Battery 与不可读平台。
// 来源：core/util/battery.vitest.ts
package util

import (
	"os"
	"path/filepath"
	"testing"
)

func makeBatterySupply(t *testing.T, root, name, kind, capacity, status string) {
	t.Helper()
	dir := filepath.Join(root, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for file, content := range map[string]string{
		"type":     kind + "\n",
		"capacity": capacity + "\n",
		"status":   status + "\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBatteryReading(t *testing.T) {
	t.Run("reads percentage and charging state from Linux power supplies", func(t *testing.T) {
		root := t.TempDir()
		makeBatterySupply(t, root, "AC", "Mains", "100", "Not charging")
		makeBatterySupply(t, root, "BAT0", "Battery", "82", "Discharging")
		got := ReadLinuxBattery(root)
		if got == nil || got.Percent != 82 || got.State != BatteryDischarging {
			t.Errorf("ReadLinuxBattery = %+v, want 82/discharging", got)
		}
	})

	t.Run("reports nothing on a machine without a battery", func(t *testing.T) {
		root := t.TempDir()
		makeBatterySupply(t, root, "AC", "Mains", "100", "Not charging")
		if got := ReadLinuxBattery(root); got != nil {
			t.Errorf("ReadLinuxBattery = %+v, want nil", got)
		}
	})

	t.Run("reports nothing when the power supply directory is missing", func(t *testing.T) {
		if got := ReadLinuxBattery(filepath.Join(os.TempDir(), "tnt-no-such-power-supply")); got != nil {
			t.Errorf("ReadLinuxBattery = %+v, want nil", got)
		}
	})

	t.Run("parses macOS pmset output", func(t *testing.T) {
		output := "Now drawing from 'Battery Power'\n" +
			" -InternalBattery-0 (id=1234567)\t64%; discharging; 3:12 remaining present: true"
		got := ParsePmsetBattery(output)
		if got == nil || got.Percent != 64 || got.State != BatteryDischarging {
			t.Errorf("ParsePmsetBattery = %+v, want 64/discharging", got)
		}
	})

	t.Run("parses the charging line from pmset", func(t *testing.T) {
		output := " -InternalBattery-0 (id=1234567)\t100%; charged; 0:00 remaining present: true"
		got := ParsePmsetBattery(output)
		if got == nil || got.Percent != 100 || got.State != BatteryFull {
			t.Errorf("ParsePmsetBattery = %+v, want 100/full", got)
		}
	})

	t.Run("parses Windows Win32_Battery rows", func(t *testing.T) {
		native := ParseWindowsBattery(`{"EstimatedChargeRemaining":47,"BatteryStatus":2}`)
		if native == nil || native.Percent != 47 || native.State != BatteryIdle {
			t.Errorf("single row = %+v, want 47/idle", native)
		}
		array := ParseWindowsBattery(`[{"EstimatedChargeRemaining":31,"BatteryStatus":1}]`)
		if array == nil || array.Percent != 31 || array.State != BatteryDischarging {
			t.Errorf("array row = %+v, want 31/discharging", array)
		}
		if ParseWindowsBattery("not json") != nil {
			t.Error("invalid JSON should be nil")
		}
	})

	t.Run("omits the probe on platforms it cannot read", func(t *testing.T) {
		ResetBatteryProbeCache()
		if got := ReadBatteryStatus("freebsd"); got != nil {
			t.Errorf("ReadBatteryStatus(freebsd) = %+v, want nil", got)
		}
		ResetBatteryProbeCache()
	})
}
