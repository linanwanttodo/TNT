import fs from "fs";
import os from "os";
import path from "path";

import { afterEach, describe, expect, it } from "vitest";

import {
  parsePmsetBattery,
  parseWindowsBattery,
  readBatteryStatus,
  readLinuxBattery,
  resetBatteryProbeCache,
} from "./battery.js";

function makeSupply(
  root: string,
  name: string,
  kind: string,
  capacity: string,
  status: string,
): void {
  const dir = path.join(root, name);
  fs.mkdirSync(dir, { recursive: true });
  fs.writeFileSync(path.join(dir, "type"), `${kind}\n`);
  fs.writeFileSync(path.join(dir, "capacity"), `${capacity}\n`);
  fs.writeFileSync(path.join(dir, "status"), `${status}\n`);
}

afterEach(() => {
  resetBatteryProbeCache();
});

describe("battery reading", () => {
  it("reads percentage and charging state from Linux power supplies", () => {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-battery-"));
    try {
      makeSupply(root, "AC", "Mains", "100", "Not charging");
      makeSupply(root, "BAT0", "Battery", "82", "Discharging");
      expect(readLinuxBattery(root)).toEqual({
        percent: 82,
        state: "discharging",
      });
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it("reports nothing on a machine without a battery", () => {
    const root = fs.mkdtempSync(path.join(os.tmpdir(), "tnt-battery-"));
    try {
      makeSupply(root, "AC", "Mains", "100", "Not charging");
      expect(readLinuxBattery(root)).toBeUndefined();
    } finally {
      fs.rmSync(root, { recursive: true, force: true });
    }
  });

  it("reports nothing when the power supply directory is missing", () => {
    expect(
      readLinuxBattery(path.join(os.tmpdir(), "tnt-no-such-power-supply")),
    ).toBeUndefined();
  });

  it("parses macOS pmset output", () => {
    const output = [
      "Now drawing from 'Battery Power'",
      " -InternalBattery-0 (id=1234567)\t64%; discharging; 3:12 remaining present: true",
    ].join("\n");
    expect(parsePmsetBattery(output)).toEqual({
      percent: 64,
      state: "discharging",
    });
  });

  it("parses the charging line from pmset", () => {
    const output =
      " -InternalBattery-0 (id=1234567)\t100%; charged; 0:00 remaining present: true";
    expect(parsePmsetBattery(output)).toEqual({ percent: 100, state: "full" });
  });

  it("parses Windows Win32_Battery rows", () => {
    expect(
      parseWindowsBattery(
        JSON.stringify({
          EstimatedChargeRemaining: 47,
          BatteryStatus: 2,
        }),
      ),
    ).toEqual({ percent: 47, state: "charging" });
    expect(
      parseWindowsBattery(
        JSON.stringify([{ EstimatedChargeRemaining: 31, BatteryStatus: 1 }]),
      ),
    ).toEqual({ percent: 31, state: "discharging" });
    expect(parseWindowsBattery("not json")).toBeUndefined();
  });

  it("omits the probe on platforms it cannot read", () => {
    expect(readBatteryStatus("freebsd" as NodeJS.Platform)).toBeUndefined();
  });
});
