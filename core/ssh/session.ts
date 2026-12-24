import { quotePosix, type SshMaster } from "./master.js";
import type { ShellTransport } from "./shellTransport.js";

export interface ActiveSshSession {
  destination: string;
  master: SshMaster;
  localCwd: string;
  /** Directory the remote shell starts in; undefined means the remote home. */
  remoteCwd?: string;
  noPersist: boolean;
  localForwards: string[];
  remoteForwards: string[];
  /** Set when the local platform cannot reuse connections. */
  degraded?: string;
}

let active: ActiveSshSession | undefined;

export function setActiveSshSession(session: ActiveSshSession): void {
  active = session;
}

export function getActiveSshSession(): ActiveSshSession | undefined {
  return active;
}

export function clearActiveSshSession(): void {
  active = undefined;
}

export function isSshSession(): boolean {
  return active !== undefined;
}

/**
 * The remote shell starts in the last reported directory, so a reconnect keeps
 * the user where the model left off; environment variables still reset.
 */
export function remoteShellBootstrap(remoteCwd?: string): string {
  const cd =
    remoteCwd && remoteCwd !== "~"
      ? `cd -- ${quotePosix(remoteCwd)} 2>/dev/null || cd "$HOME"`
      : 'cd "$HOME"';
  return `${cd}; if command -v bash >/dev/null 2>&1; then exec bash --noprofile --norc; else exec sh; fi`;
}

export function createSshShellTransport(
  master: SshMaster,
  localCwd: string,
): ShellTransport {
  return {
    kind: "ssh",
    remoteLabel: master.destination,
    prepare: () => master.ensure(),
    spawn: (remoteCwd: string) => ({
      command: master.sshBinary,
      args: master.channelArgs(remoteShellBootstrap(remoteCwd)),
      cwd: localCwd,
      detached: process.platform !== "win32",
    }),
    lostMessage: () =>
      `SSH connection to ${master.destination} lost; the command's outcome is unknown`,
    restartNotice: (restoredCwd: string) =>
      `[remote shell restarted; cwd restored to ${restoredCwd}; exported variables were reset]`,
  };
}
