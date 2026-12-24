import os from "os";

import { readBatteryStatus, type BatteryStatus } from "../util/battery.js";

/**
 * Machine facts for the volatile environment section: the host the session is
 * running on and its battery. Everything here is read from this machine only
 * and is rendered into the prompt; nothing is sent anywhere else.
 */
export interface MachineInfo {
  readonly hostname?: string;
  readonly os?: string;
  readonly battery?: BatteryStatus;
}

export function readMachineInfo(): MachineInfo {
  let hostname: string | undefined;
  try {
    hostname = os.hostname() || undefined;
  } catch {
    hostname = undefined;
  }
  const osLabel = `${os.type()} ${os.release()}`.trim();
  return {
    hostname,
    os: osLabel === "" ? undefined : osLabel,
    battery: readBatteryStatus(),
  };
}
