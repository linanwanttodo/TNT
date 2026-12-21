import fs from "fs";

import { workspaceRoot } from "../utils/workspaceScope.js";

/**
 * The three filesystem stances a run can have.
 *
 * - `read-only`: the workspace is mounted read-only.
 * - `workspace-write`: the workspace is writable, the rest of the filesystem
 *   stays read-only.
 * - `danger-full-access`: no sandbox; the historical behavior.
 */
export type SandboxLevel =
  "read-only" | "workspace-write" | "danger-full-access";

export interface SandboxPolicy {
  level: SandboxLevel;
  /** When false, the sandbox has no network namespace access. */
  network: boolean;
  workspace: string;
}

export function sandboxLevelFromEnv(
  value: string | undefined = process.env.TNT_SANDBOX,
): SandboxLevel {
  switch (value) {
    case "read-only":
    case "workspace-write":
    case "danger-full-access":
      return value;
    default:
      return "danger-full-access";
  }
}

export function sandboxPolicyFromEnv(): SandboxPolicy {
  return {
    level: sandboxLevelFromEnv(),
    network: process.env.TNT_SANDBOX_NETWORK !== "0",
    workspace: workspaceRoot(),
  };
}

/** The bubblewrap binary, or null when this platform has no backend. */
export function bubblewrapBinary(): string | null {
  if (process.platform !== "linux") return null;
  const configured = process.env.TNT_BWRAP;
  if (configured && fs.existsSync(configured)) return configured;
  for (const candidate of [
    "/usr/bin/bwrap",
    "/bin/bwrap",
    "/usr/local/bin/bwrap",
  ]) {
    if (fs.existsSync(candidate)) return candidate;
  }
  return null;
}

export interface SandboxedCommand {
  command: string;
  args: string[];
  sandboxed: boolean;
  /** Why the sandbox was not applied; the caller surfaces it to the user. */
  reason?: string;
}

/**
 * Wrap a shell invocation in bubblewrap for the policy's level.
 *
 * `danger-full-access`, a missing binary, or a non-Linux platform returns the
 * command unchanged with a reason, so a caller can tell the user the sandbox
 * was not applied instead of silently pretending it was.
 */
export function wrapWithSandbox(
  shell: string,
  shellArgs: string[],
  policy: SandboxPolicy = sandboxPolicyFromEnv(),
  cwd: string = policy.workspace,
): SandboxedCommand {
  if (policy.level === "danger-full-access") {
    return { command: shell, args: shellArgs, sandboxed: false };
  }
  const bwrap = bubblewrapBinary();
  if (!bwrap) {
    return {
      command: shell,
      args: shellArgs,
      sandboxed: false,
      reason:
        process.platform === "linux"
          ? "bubblewrap is not installed; the command runs without the sandbox."
          : "the sandbox backend is only available on Linux for now.",
    };
  }

  const bind = policy.level === "read-only" ? "--ro-bind" : "--bind";
  const args = [
    "--die-with-parent",
    "--new-session",
    "--unshare-all",
    ...(policy.network ? ["--share-net"] : []),
    "--proc",
    "/proc",
    "--dev",
    "/dev",
    "--tmpfs",
    "/tmp",
    "--ro-bind",
    "/",
    "/",
    bind,
    policy.workspace,
    policy.workspace,
    "--chdir",
    cwd,
    "--",
    shell,
    ...shellArgs,
  ];
  return { command: bwrap, args, sandboxed: true };
}
