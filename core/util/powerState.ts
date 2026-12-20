import { execFile } from "child_process";
import * as fs from "fs";
import * as path from "path";

/**
 * Battery state reported by the operating system. Unknown values stay null:
 * a desktop without a battery, a missing command or an unparseable reading
 * must never be guessed into a low-battery decision.
 */
export interface PowerState {
  /** Charge percentage 0-100, or null when unavailable. */
  percent: number | null;
  /** Whether the battery is charging, or null when unavailable. */
  charging: boolean | null;
  /** Whether external power is connected, or null when unavailable. */
  plugged: boolean | null;
  /** "battery" while drawing from the battery, "ac" on external power. */
  source: "battery" | "ac" | "unknown";
}

export interface PowerStateDeps {
  platform?: NodeJS.Platform;
  readdirSync?: (dir: string) => string[];
  readFileSync?: (file: string, encoding: "utf8") => string;
  runCommand?: (command: string, args: string[]) => Promise<string>;
}

const UNKNOWN: PowerState = {
  percent: null,
  charging: null,
  plugged: null,
  source: "unknown",
};

function clampPercent(value: unknown): number | null {
  const parsed = typeof value === "number" ? value : Number(value);
  if (!Number.isFinite(parsed)) return null;
  const rounded = Math.round(parsed);
  return rounded >= 0 && rounded <= 100 ? rounded : null;
}

/** Parses a Linux sysfs battery status word into the common shape. */
export function parseLinuxBatteryStatus(
  statusText: string,
  capacityText: string,
): PowerState {
  const percent = clampPercent(capacityText.trim());
  const status = statusText.trim().toLowerCase();
  if (percent === null && !status) return UNKNOWN;
  if (status === "charging") {
    return { percent, charging: true, plugged: true, source: "ac" };
  }
  if (status === "discharging") {
    return { percent, charging: false, plugged: false, source: "battery" };
  }
  if (status === "full" || status === "not charging") {
    return { percent, charging: false, plugged: true, source: "ac" };
  }
  if (status === "empty") {
    return { percent, charging: false, plugged: false, source: "battery" };
  }
  return { percent, charging: null, plugged: null, source: "unknown" };
}

/** Parses the `upower -d` device dump, using the first battery device. */
export function parseUpowerBatteryDump(output: string): PowerState {
  const blocks = output.split(/\n(?=Device:)/);
  for (const block of blocks) {
    if (!/battery/i.test(block)) continue;
    const percentMatch = block.match(/^\s*percentage:\s*([\d.]+)\s*%/m);
    const stateMatch = block.match(/^\s*state:\s*([a-z-]+)/m);
    if (!percentMatch && !stateMatch) continue;
    const percent = percentMatch ? clampPercent(percentMatch[1]) : null;
    const state = (stateMatch?.[1] ?? "").toLowerCase();
    if (state === "charging") {
      return { percent, charging: true, plugged: true, source: "ac" };
    }
    if (state === "discharging") {
      return { percent, charging: false, plugged: false, source: "battery" };
    }
    if (state === "fully-charged") {
      return { percent, charging: false, plugged: true, source: "ac" };
    }
    return { percent, charging: null, plugged: null, source: "unknown" };
  }
  return UNKNOWN;
}

/** Parses `pmset -g batt` output. */
export function parsePmsetBattery(output: string): PowerState {
  const percentMatch = output.match(/(\d{1,3})%/);
  const percent = percentMatch ? clampPercent(percentMatch[1]) : null;
  const drawingFrom = output.match(/Now drawing from '([^']+)'/i)?.[1] ?? "";
  const stateLine = output
    .split("\n")
    .find((line) => /\d{1,3}%/.test(line) && /;/.test(line));
  const state = (stateLine?.split(";")[1] ?? "").trim().toLowerCase();
  if (!percentMatch && !drawingFrom && !state) return UNKNOWN;
  const onBattery =
    /battery power/i.test(drawingFrom) || state === "discharging";
  if (onBattery) {
    return { percent, charging: false, plugged: false, source: "battery" };
  }
  const charging = /charging|finishing charge/.test(state);
  const onAc = /ac power/i.test(drawingFrom) || charging || state === "charged";
  return {
    percent,
    charging: charging ? true : onAc ? false : null,
    plugged: onAc ? true : null,
    source: onAc ? "ac" : "unknown",
  };
}

interface WindowsBatteryReading {
  EstimatedChargeRemaining?: number;
  BatteryStatus?: number;
}

/**
 * Parses PowerShell `Get-CimInstance Win32_Battery` JSON. BatteryStatus is the
 * CIM value: 1 discharging, 2 AC/not charging, 3 full, 4 low, 5 critical,
 * 6-9 charging, 10 undefined, 11 partially charged.
 */
export function parseWindowsBatteryJson(json: string): PowerState {
  let parsed: unknown;
  try {
    parsed = JSON.parse(json);
  } catch {
    return UNKNOWN;
  }
  const reading = (
    Array.isArray(parsed) ? parsed[0] : parsed
  ) as WindowsBatteryReading | null;
  if (!reading || typeof reading !== "object") return UNKNOWN;
  const percent = clampPercent(reading.EstimatedChargeRemaining);
  const status = reading.BatteryStatus;
  if (percent === null && status === undefined) return UNKNOWN;
  switch (status) {
    case 1:
    case 4:
    case 5:
      return { percent, charging: false, plugged: false, source: "battery" };
    case 3:
      return { percent, charging: false, plugged: true, source: "ac" };
    case 2:
    case 6:
    case 7:
    case 8:
    case 9:
      return {
        percent,
        charging: status !== 2,
        plugged: true,
        source: "ac",
      };
    default:
      return { percent, charging: null, plugged: null, source: "unknown" };
  }
}

/**
 * True when the machine is known to be running on battery at or below the
 * threshold. Unknown readings return false so callers never throttle blindly.
 */
export function isLowBattery(state: PowerState, threshold = 30): boolean {
  return (
    state.percent !== null &&
    state.percent <= threshold &&
    state.plugged === false
  );
}

function defaultRunCommand(
  command: string,
  args: string[],
  timeoutMs = 2500,
): Promise<string> {
  return new Promise((resolve, reject) => {
    execFile(
      command,
      args,
      { timeout: timeoutMs, windowsHide: true, maxBuffer: 1024 * 1024 },
      (error, stdout) => {
        if (error) {
          reject(error);
          return;
        }
        resolve(String(stdout));
      },
    );
  });
}

async function readLinuxPowerState(deps: Required<PowerStateDeps>) {
  const { readdirSync, readFileSync, runCommand } = deps;
  try {
    const supplyDir = "/sys/class/power_supply";
    const batteries = readdirSync(supplyDir).filter((name) =>
      /^BAT/i.test(name),
    );
    for (const battery of batteries) {
      try {
        const dir = path.join(supplyDir, battery);
        const capacity = readFileSync(path.join(dir, "capacity"), "utf8");
        const status = readFileSync(path.join(dir, "status"), "utf8");
        const parsed = parseLinuxBatteryStatus(status, capacity);
        if (parsed.source !== "unknown" || parsed.percent !== null) {
          return parsed;
        }
      } catch {
        // Try the next battery before falling back to upower.
      }
    }
  } catch {
    // sysfs is unavailable (container or non-standard host): fall back.
  }
  try {
    const output = await runCommand("upower", ["-d"]);
    return parseUpowerBatteryDump(output);
  } catch {
    return UNKNOWN;
  }
}

/**
 * Reads the machine's power state on Linux, macOS, or Windows. Never throws:
 * unavailable platform tools or unexpected output yield unknown fields.
 */
export async function getPowerState(
  deps: PowerStateDeps = {},
): Promise<PowerState> {
  const platform = deps.platform ?? process.platform;
  const readdirSync =
    deps.readdirSync ??
    ((dir: string) => {
      try {
        return fs.readdirSync(dir);
      } catch {
        return [];
      }
    });
  const readFileSync =
    deps.readFileSync ??
    ((file: string, encoding: "utf8") => fs.readFileSync(file, encoding));
  const runCommand = deps.runCommand ?? defaultRunCommand;
  const resolved: Required<PowerStateDeps> = {
    platform,
    readdirSync,
    readFileSync,
    runCommand,
  };

  try {
    if (platform === "linux") {
      return await readLinuxPowerState(resolved);
    }
    if (platform === "darwin") {
      return parsePmsetBattery(await runCommand("pmset", ["-g", "batt"]));
    }
    if (platform === "win32") {
      const output = await runCommand("powershell.exe", [
        "-NoProfile",
        "-NonInteractive",
        "-Command",
        "Get-CimInstance Win32_Battery | Select-Object -First 1 EstimatedChargeRemaining,BatteryStatus | ConvertTo-Json -Compress",
      ]);
      return parseWindowsBatteryJson(output);
    }
  } catch {
    return UNKNOWN;
  }
  return UNKNOWN;
}
