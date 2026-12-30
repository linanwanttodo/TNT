// 电池状态解析与读取测试：Linux sysfs/upower、macOS pmset、Windows CIM JSON。
// 来源：core/util/powerState.vitest.ts
package util

import (
	"errors"
	"strings"
	"testing"
)

func assertPowerState(t *testing.T, got PowerState, percent float64, charging, plugged bool, source string) {
	t.Helper()
	if got.Percent == nil || *got.Percent != percent {
		t.Errorf("percent = %v, want %v", got.Percent, percent)
	}
	if got.Charging == nil || *got.Charging != charging {
		t.Errorf("charging = %v, want %v", got.Charging, charging)
	}
	if got.Plugged == nil || *got.Plugged != plugged {
		t.Errorf("plugged = %v, want %v", got.Plugged, plugged)
	}
	if got.Source != source {
		t.Errorf("source = %q, want %q", got.Source, source)
	}
}

func TestLinuxBatteryParsing(t *testing.T) {
	got := ParseLinuxBatteryStatus("Discharging\n", "24\n")
	assertPowerState(t, got, 24, false, false, "battery")

	got = ParseLinuxBatteryStatus("Charging\n", "80\n")
	assertPowerState(t, got, 80, true, true, "ac")

	dump := strings.Join([]string{
		"Device: /org/freedesktop/UPower/devices/line_power_AC",
		"  percentage: 100%",
		"  state: unknown",
		"Device: /org/freedesktop/UPower/devices/battery_BAT0",
		"  state: discharging",
		"  percentage: 42%",
	}, "\n")
	got = ParseUpowerBatteryDump(dump)
	assertPowerState(t, got, 42, false, false, "battery")
}

func TestMacOSPmsetParsing(t *testing.T) {
	battery := strings.Join([]string{
		"Now drawing from 'Battery Power'",
		" -InternalBattery-0 (id=123) 15%; discharging; 0:45 remaining present: true",
	}, "\n")
	assertPowerState(t, ParsePmsetPowerState(battery), 15, false, false, "battery")

	ac := strings.Join([]string{
		"Now drawing from 'AC Power'",
		" -InternalBattery-0 (id=123) 72%; charging; 1:10 remaining present: true",
	}, "\n")
	assertPowerState(t, ParsePmsetPowerState(ac), 72, true, true, "ac")
}

func TestWindowsBatteryParsing(t *testing.T) {
	assertPowerState(t, ParseWindowsBatteryJSON(`{"EstimatedChargeRemaining":18,"BatteryStatus":1}`), 18, false, false, "battery")
	assertPowerState(t, ParseWindowsBatteryJSON(`{"EstimatedChargeRemaining":55,"BatteryStatus":6}`), 55, true, true, "ac")
	unknown := ParseWindowsBatteryJSON(`{"EstimatedChargeRemaining":50,"BatteryStatus":11}`)
	if unknown.Percent == nil || *unknown.Percent != 50 || unknown.Charging != nil || unknown.Plugged != nil || unknown.Source != "unknown" {
		t.Errorf("unknown = %#v", unknown)
	}

	malformed := ParseWindowsBatteryJSON("not json")
	if malformed.Percent != nil || malformed.Charging != nil || malformed.Plugged != nil || malformed.Source != "unknown" {
		t.Errorf("malformed = %#v", malformed)
	}
}

func TestGetPowerState(t *testing.T) {
	t.Run("reads Linux sysfs batteries", func(t *testing.T) {
		result := GetPowerState(PowerStateDeps{
			Platform: "linux",
			ReaddirSync: func(string) []string {
				return []string{"AC", "BAT0"}
			},
			ReadFileSync: func(file string) string {
				if strings.HasSuffix(file, "capacity") {
					return "20\n"
				}
				if strings.HasSuffix(file, "status") {
					return "Discharging\n"
				}
				return ""
			},
		})
		assertPowerState(t, result, 20, false, false, "battery")
	})

	t.Run("falls back to upower when sysfs has no batteries", func(t *testing.T) {
		var command string
		var args []string
		result := GetPowerState(PowerStateDeps{
			Platform:    "linux",
			ReaddirSync: func(string) []string { return nil },
			RunCommand: func(cmd string, cmdArgs []string) (string, error) {
				command = cmd
				args = cmdArgs
				return "Device: battery_BAT0\n  state: discharging\n  percentage: 33%\n", nil
			},
		})
		if result.Percent == nil || *result.Percent != 33 {
			t.Errorf("percent = %v, want 33", result.Percent)
		}
		if command != "upower" || len(args) != 1 || args[0] != "-d" {
			t.Errorf("runCommand = %s %v", command, args)
		}
	})

	t.Run("reports unknown when the platform tool fails", func(t *testing.T) {
		result := GetPowerState(PowerStateDeps{
			Platform: "darwin",
			RunCommand: func(string, []string) (string, error) {
				return "", errors.New("pmset missing")
			},
		})
		if result.Percent != nil || result.Charging != nil || result.Plugged != nil || result.Source != "unknown" {
			t.Errorf("result = %#v", result)
		}
	})

	t.Run("flags low battery only when the machine is unplugged", func(t *testing.T) {
		if !IsLowBattery(PowerState{Percent: powerFloat(20), Charging: powerBool(false), Plugged: powerBool(false), Source: "battery"}) {
			t.Error("expected low battery")
		}
		if IsLowBattery(PowerState{Percent: powerFloat(20), Charging: powerBool(true), Plugged: powerBool(true), Source: "ac"}) {
			t.Error("charging should not be low")
		}
		if IsLowBattery(PowerState{Percent: powerFloat(20), Source: "unknown"}) {
			t.Error("unknown should not be low")
		}
	})
}
