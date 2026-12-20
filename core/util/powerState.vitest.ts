import { describe, expect, it, vi } from "vitest";

import {
  getPowerState,
  isLowBattery,
  parseLinuxBatteryStatus,
  parsePmsetBattery,
  parseUpowerBatteryDump,
  parseWindowsBatteryJson,
} from "./powerState";

describe("Linux battery parsing", () => {
  it("reads discharging and charging sysfs values", () => {
    expect(parseLinuxBatteryStatus("Discharging\n", "24\n")).toEqual({
      percent: 24,
      charging: false,
      plugged: false,
      source: "battery",
    });
    expect(parseLinuxBatteryStatus("Charging\n", "80\n")).toEqual({
      percent: 80,
      charging: true,
      plugged: true,
      source: "ac",
    });
  });

  it("reads an upower dump and ignores non-battery devices", () => {
    const dump = [
      "Device: /org/freedesktop/UPower/devices/line_power_AC",
      "  percentage: 100%",
      "  state: unknown",
      "Device: /org/freedesktop/UPower/devices/battery_BAT0",
      "  state: discharging",
      "  percentage: 42%",
    ].join("\n");
    expect(parseUpowerBatteryDump(dump)).toEqual({
      percent: 42,
      charging: false,
      plugged: false,
      source: "battery",
    });
  });
});

describe("macOS pmset parsing", () => {
  it("reads battery and AC lines", () => {
    const battery = [
      "Now drawing from 'Battery Power'",
      " -InternalBattery-0 (id=123) 15%; discharging; 0:45 remaining present: true",
    ].join("\n");
    expect(parsePmsetBattery(battery)).toEqual({
      percent: 15,
      charging: false,
      plugged: false,
      source: "battery",
    });

    const ac = [
      "Now drawing from 'AC Power'",
      " -InternalBattery-0 (id=123) 72%; charging; 1:10 remaining present: true",
    ].join("\n");
    expect(parsePmsetBattery(ac)).toEqual({
      percent: 72,
      charging: true,
      plugged: true,
      source: "ac",
    });
  });
});

describe("Windows battery parsing", () => {
  it("reads discharging, charging and unknown statuses", () => {
    expect(
      parseWindowsBatteryJson(
        JSON.stringify({
          EstimatedChargeRemaining: 18,
          BatteryStatus: 1,
        }),
      ),
    ).toEqual({
      percent: 18,
      charging: false,
      plugged: false,
      source: "battery",
    });
    expect(
      parseWindowsBatteryJson(
        JSON.stringify({
          EstimatedChargeRemaining: 55,
          BatteryStatus: 6,
        }),
      ),
    ).toEqual({
      percent: 55,
      charging: true,
      plugged: true,
      source: "ac",
    });
    expect(
      parseWindowsBatteryJson(
        JSON.stringify({
          EstimatedChargeRemaining: 50,
          BatteryStatus: 11,
        }),
      ),
    ).toEqual({
      percent: 50,
      charging: null,
      plugged: null,
      source: "unknown",
    });
  });

  it("returns unknown for malformed output", () => {
    expect(parseWindowsBatteryJson("not json")).toEqual({
      percent: null,
      charging: null,
      plugged: null,
      source: "unknown",
    });
  });
});

describe("getPowerState", () => {
  it("reads Linux sysfs batteries", async () => {
    const readFileSync = vi.fn((file: string) => {
      if (file.endsWith("capacity")) return "20\n";
      if (file.endsWith("status")) return "Discharging\n";
      throw new Error("unexpected");
    });
    const result = await getPowerState({
      platform: "linux",
      readdirSync: () => ["AC", "BAT0"],
      readFileSync,
    });
    expect(result).toEqual({
      percent: 20,
      charging: false,
      plugged: false,
      source: "battery",
    });
  });

  it("falls back to upower when sysfs has no batteries", async () => {
    const runCommand = vi.fn(async () => {
      return "Device: battery_BAT0\n  state: discharging\n  percentage: 33%\n";
    });
    const result = await getPowerState({
      platform: "linux",
      readdirSync: () => [],
      runCommand,
    });
    expect(result.percent).toBe(33);
    expect(runCommand).toHaveBeenCalledWith("upower", ["-d"]);
  });

  it("reports unknown when the platform tool fails", async () => {
    const result = await getPowerState({
      platform: "darwin",
      runCommand: async () => {
        throw new Error("pmset missing");
      },
    });
    expect(result).toEqual({
      percent: null,
      charging: null,
      plugged: null,
      source: "unknown",
    });
  });

  it("flags low battery only when the machine is unplugged", () => {
    expect(
      isLowBattery({
        percent: 20,
        charging: false,
        plugged: false,
        source: "battery",
      }),
    ).toBe(true);
    expect(
      isLowBattery({
        percent: 20,
        charging: true,
        plugged: true,
        source: "ac",
      }),
    ).toBe(false);
    expect(
      isLowBattery({
        percent: 20,
        charging: null,
        plugged: null,
        source: "unknown",
      }),
    ).toBe(false);
  });
});
