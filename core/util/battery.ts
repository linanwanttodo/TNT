import { execFileSync } from "child_process";
import fs from "fs";
import path from "path";

/**
 * Best-effort local battery reading for the environment block.
 *
 * A model asked "how much battery is left" can only answer from context it was
 * given, so the percentage and charging state are read from the operating
 * system and rendered into the volatile environment section. Desktop and
 * server machines without a battery report nothing and produce no error.
 */

export type BatteryState =
  "charging" | "discharging" | "full" | "idle" | "unknown";

export interface BatteryStatus {
  readonly percent: number;
  readonly state: BatteryState;
}

const PROBE_CACHE_MS = 30_000;
const PROBE_TIMEOUT_MS = 2_000;

let cached: { at: number; value: BatteryStatus | undefined } | undefined;

function clampPercent(value: number): number {
  if (!Number.isFinite(value)) return 0;
  return Math.min(100, Math.max(0, Math.round(value)));
}

function mapLinuxStatus(raw: string): BatteryState {
  switch (raw.trim().toLowerCase()) {
    case "charging":
      return "charging";
    case "discharging":
      return "discharging";
    case "full":
      return "full";
    case "not charging":
      return "idle";
    default:
      return "unknown";
  }
}

/** Reads the aggregate battery from Linux's `/sys/class/power_supply`. */
export function readLinuxBattery(
  root = "/sys/class/power_supply",
): BatteryStatus | undefined {
  let entries: fs.Dirent[];
  try {
    entries = fs.readdirSync(root, { withFileTypes: true });
  } catch {
    return undefined;
  }

  let totalCapacity = 0;
  let counted = 0;
  let state: BatteryState | undefined;
  for (const entry of entries) {
    if (!entry.isDirectory() && !entry.isSymbolicLink()) continue;
    const dir = path.join(root, entry.name);
    let kind = "";
    try {
      kind = fs.readFileSync(path.join(dir, "type"), "utf-8").trim();
    } catch {
      continue;
    }
    if (kind !== "Battery") continue;
    let capacity = Number.NaN;
    try {
      capacity = Number.parseFloat(
        fs.readFileSync(path.join(dir, "capacity"), "utf-8").trim(),
      );
    } catch {
      continue;
    }
    if (!Number.isFinite(capacity)) continue;
    totalCapacity += capacity;
    counted += 1;
    if (state === undefined || state === "unknown") {
      try {
        state = mapLinuxStatus(
          fs.readFileSync(path.join(dir, "status"), "utf-8"),
        );
      } catch {
        state = "unknown";
      }
    }
  }

  if (counted === 0) return undefined;
  return {
    percent: clampPercent(totalCapacity / counted),
    state: state ?? "unknown",
  };
}

/** Reads the first battery line of macOS `pmset -g batt`. */
export function parsePmsetBattery(output: string): BatteryStatus | undefined {
  for (const line of output.split("\n")) {
    const percent = /(\d+)%/.exec(line);
    if (!percent) continue;
    const lower = line.toLowerCase();
    let state: BatteryState = "unknown";
    if (lower.includes("discharging")) state = "discharging";
    else if (lower.includes("charging")) state = "charging";
    else if (lower.includes("charged")) state = "full";
    else if (lower.includes("ac attached")) state = "idle";
    return { percent: clampPercent(Number(percent[1])), state };
  }
  return undefined;
}

function mapWindowsStatus(raw: number): BatteryState {
  if (raw === 6 || raw === 7 || raw === 8 || raw === 9) {
    return "charging";
  }
  // 2 is "AC attached, charging state unknown": plugged in but not charging.
  if (raw === 2) return "idle";
  if (raw === 3) return "full";
  if (raw === 1 || raw === 4 || raw === 5 || raw === 11) return "discharging";
  return "unknown";
}

/** Reads a `Win32_Battery` JSON row from PowerShell. */
export function parseWindowsBattery(output: string): BatteryStatus | undefined {
  let parsed: unknown;
  try {
    parsed = JSON.parse(output);
  } catch {
    return undefined;
  }
  const row = Array.isArray(parsed) ? parsed[0] : parsed;
  if (!row || typeof row !== "object") return undefined;
  const entries = row as Record<string, unknown>;
  const percentRaw = entries.EstimatedChargeRemaining;
  if (typeof percentRaw !== "number" || !Number.isFinite(percentRaw)) {
    return undefined;
  }
  const statusRaw = entries.BatteryStatus;
  return {
    percent: clampPercent(percentRaw),
    state:
      typeof statusRaw === "number" ? mapWindowsStatus(statusRaw) : "unknown",
  };
}

function runQuietly(command: string, args: string[]): string | undefined {
  try {
    return execFileSync(command, args, {
      encoding: "utf-8",
      timeout: PROBE_TIMEOUT_MS,
      stdio: ["ignore", "pipe", "ignore"],
    });
  } catch {
    return undefined;
  }
}

function probeBattery(platform: NodeJS.Platform): BatteryStatus | undefined {
  if (platform === "linux") return readLinuxBattery();
  if (platform === "darwin") {
    const output = runQuietly("pmset", ["-g", "batt"]);
    return output ? parsePmsetBattery(output) : undefined;
  }
  if (platform === "win32") {
    const output = runQuietly("powershell.exe", [
      "-NoProfile",
      "-NonInteractive",
      "-Command",
      "Get-CimInstance Win32_Battery | Select-Object -First 1 EstimatedChargeRemaining,BatteryStatus | ConvertTo-Json -Compress",
    ]);
    return output ? parseWindowsBattery(output) : undefined;
  }
  return undefined;
}

/**
 * Reads this machine's battery, returning undefined where there is none or the
 * platform cannot answer. Results are cached briefly so a rebuild per request
 * does not spawn a process each time.
 */
export function readBatteryStatus(
  platform: NodeJS.Platform = process.platform,
): BatteryStatus | undefined {
  const now = Date.now();
  if (cached !== undefined && now - cached.at < PROBE_CACHE_MS) {
    return cached.value;
  }
  const value = probeBattery(platform);
  cached = { at: now, value };
  return value;
}

/** Test seam: drops the short-lived probe cache between cases. */
export function resetBatteryProbeCache(): void {
  cached = undefined;
}
