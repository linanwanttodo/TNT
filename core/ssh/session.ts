import path from "path";

import { setWorkspaceFileService } from "../tools/workspaceFiles.js";

import type { ShellTransport } from "./shellTransport.js";

import { quotePosix, type SshMaster } from "./master.js";
import { SshIde, ensureRemotePathWithinRoot } from "./remoteIde.js";
import { SshWorkspaceFileService } from "./workspaceFileService.js";

export interface ActiveSshSession {
  destination: string;
  master: SshMaster;
  localCwd: string;
  /** Directory the remote shell and file tools start in. */
  remoteCwd?: string;
  /** Absolute remote workspace root; resolved from --cwd or the remote home. */
  remoteRoot?: string;
  noPersist: boolean;
  localForwards: string[];
  remoteForwards: string[];
  /** Set when the local platform cannot reuse connections. */
  degraded?: string;
}

let active: ActiveSshSession | undefined;
let cachedIde: { session: ActiveSshSession; ide: SshIde } | undefined;

export function setActiveSshSession(session: ActiveSshSession): void {
  active = session;
  cachedIde = undefined;
}

export function getActiveSshSession(): ActiveSshSession | undefined {
  return active;
}

export function clearActiveSshSession(): void {
  if (active) setWorkspaceFileService(null);
  active = undefined;
  cachedIde = undefined;
}

export function isSshSession(): boolean {
  return active !== undefined;
}

/** Installs the remote workspace file service for the active SSH session. */
export function installSshWorkspace(session: ActiveSshSession): SshIde {
  const ide = getIdeFor(session);
  setWorkspaceFileService(
    new SshWorkspaceFileService(
      ide,
      session.localCwd,
      session.remoteRoot ?? session.remoteCwd ?? "/",
    ),
  );
  return ide;
}

function getIdeFor(session: ActiveSshSession): SshIde {
  if (cachedIde?.session === session) return cachedIde.ide;
  const ide = new SshIde({
    master: session.master,
    remoteRoot: session.remoteRoot ?? session.remoteCwd ?? "/",
  });
  cachedIde = { session, ide };
  return ide;
}

export function getActiveSshIde(): SshIde | undefined {
  if (!active) return undefined;
  return getIdeFor(active);
}

/**
 * Resolves a tool's path argument against the remote workspace root. Local
 * workspace-relative paths and remote-absolute paths are both accepted, but
 * the result must stay inside the remote root.
 */
export function remoteToolPath(pathArg?: string): string {
  const session = active;
  if (!session) throw new Error("No SSH session is active.");
  const root = session.remoteRoot ?? session.remoteCwd ?? "/";
  if (!pathArg || pathArg === ".") return root;
  if (pathArg.startsWith("/")) {
    return ensureRemotePathWithinRoot(root, pathArg);
  }
  const localAbsolute = path.resolve(session.localCwd, pathArg);
  const relative = path.relative(path.resolve(session.localCwd), localAbsolute);
  if (relative === "") return root;
  if (!relative.startsWith("..") && !path.isAbsolute(relative)) {
    return ensureRemotePathWithinRoot(root, relative.split(path.sep).join("/"));
  }
  return ensureRemotePathWithinRoot(root, pathArg.split(path.sep).join("/"));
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
