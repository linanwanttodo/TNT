import fs from "fs";

import { workspaceRoot } from "core/util/workspaceScope.js";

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
  network: boolean;
  workspace: string;
  /**
   * The value the environment named, when it named one.
   *
   * A run that named no level runs in the default posture, which is full
   * access, and there is no sandbox to lose, so nothing is reported to the
   * user. A run that named one has an expectation, and the tool result says
   * which posture it actually got.
   */
  requested?: string;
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
  const configured = process.env.TNT_SANDBOX;
  return {
    level: sandboxLevelFromEnv(configured),
    network: process.env.TNT_SANDBOX_NETWORK !== "0",
    workspace: workspaceRoot(),
    requested: configured ? configured : undefined,
  };
}

/** The bubblewrap binary, or null when this platform has no backend. */
export function bubblewrapBinary(): string | null {
  if (process.platform !== "linux") return null;
  const configured = process.env.TNT_BWRAP;
  if (configured) {
    return isExecutable(configured) ? configured : null;
  }
  for (const candidate of [
    "/usr/bin/bwrap",
    "/bin/bwrap",
    "/usr/local/bin/bwrap",
  ]) {
    if (isExecutable(candidate)) return candidate;
  }
  return null;
}

function isExecutable(path: string): boolean {
  try {
    fs.accessSync(path, fs.constants.X_OK);
    return fs.statSync(path).isFile();
  } catch {
    return false;
  }
}

export interface SandboxedCommand {
  command: string;
  args: string[];
  sandboxed: boolean;
  /** Why the sandbox was not applied; the caller surfaces it to the user. */
  reason?: string;
  /** The line to show the user when the command did not run under a sandbox. */
  notice?: string;
}

/**
 * The bubblewrap arguments that enforce a policy.
 *
 * The read-only root comes first because bubblewrap applies the binds in
 * order and a later bind of the same path wins. With the root bound after
 * them, the host's own /proc and /dev take over the sandbox's, which both
 * exposes the host's processes to the command and leaves /dev unwritable.
 *
 * The workspace is bound after the root for the same reason: that bind is
 * the one that makes the workspace writable, and it has to be the last word
 * on that path.
 *
 * /tmp is a private tmpfs placed between the two: a temporary file stays
 * inside the sandbox, and a workspace that lives under /tmp still gets its
 * own bind afterwards.
 */
export function buildSandboxArgs(policy: SandboxPolicy, cwd: string): string[] {
  const workspaceBind = policy.level === "read-only" ? "--ro-bind" : "--bind";
  return [
    "--die-with-parent",
    "--new-session",
    "--unshare-all",
    ...(policy.network ? ["--share-net"] : []),
    "--ro-bind",
    "/",
    "/",
    "--proc",
    "/proc",
    "--dev",
    "/dev",
    // A private, writable /tmp: after the root bind so it is the last word on
    // that path, and before the workspace bind so a workspace under /tmp still
    // gets its own mount.
    "--tmpfs",
    "/tmp",
    workspaceBind,
    policy.workspace,
    policy.workspace,
    "--chdir",
    cwd,
    "--",
  ];
}

/**
 * The line that tells the user a command did not run under the sandbox it
 * asked for. `undefined` when the run asked for nothing.
 */
export function sandboxNotice(
  policy: SandboxPolicy,
  detail: string,
): string | undefined {
  return policy.requested ? `[sandbox] ${detail}` : undefined;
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
    const reason =
      policy.requested && policy.requested !== "danger-full-access"
        ? `TNT_SANDBOX="${policy.requested}" is not a known sandbox level, so the command runs with full access to the filesystem.`
        : "the sandbox level is danger-full-access, so the command runs with full access to the filesystem.";
    return {
      command: shell,
      args: shellArgs,
      sandboxed: false,
      reason,
      notice: sandboxNotice(policy, reason),
    };
  }
  const bwrap = bubblewrapBinary();
  if (!bwrap) {
    const configured = process.env.TNT_BWRAP;
    const reason =
      process.platform === "linux"
        ? configured
          ? `TNT_BWRAP="${configured}" is not an executable bubblewrap binary, so the command runs without the sandbox.`
          : "bubblewrap is not available, so the command runs without the sandbox."
        : "the sandbox backend is only available on Linux for now, so the command runs without the sandbox.";
    return {
      command: shell,
      args: shellArgs,
      sandboxed: false,
      reason,
      notice: sandboxNotice(policy, reason),
    };
  }
  return {
    command: bwrap,
    args: [...buildSandboxArgs(policy, cwd), shell, ...shellArgs],
    sandboxed: true,
  };
}

/**
 * Put the sandbox notice in front of what a command produced.
 *
 * The notice is absent when the sandbox was applied, or when the run named no
 * level at all and the default posture applied without being asked for.
 */
export function withSandboxNotice(
  notice: string | undefined,
  output: string,
): string {
  return notice ? `${notice}\n${output}` : output;
}

/**
 * `withSandboxNotice` for a pending command result, whose rejection may be a
 * model-facing string message or an Error whose message becomes the result.
 */
export function withSandboxNoticeOn<T>(
  notice: string | undefined,
  pending: Promise<T>,
): Promise<T> {
  if (!notice) return pending;
  return pending.then(
    (value) =>
      (typeof value === "string"
        ? withSandboxNotice(notice, value)
        : value) as T,
    (error: unknown) => {
      if (typeof error === "string") {
        throw withSandboxNotice(notice, error);
      }
      if (error instanceof Error) {
        error.message = withSandboxNotice(notice, error.message);
      }
      throw error;
    },
  );
}

/**
 * The notice for a command path that cannot apply the sandbox itself, such as
 * a terminal owned by the editor client.
 */
export function unappliedSandboxNotice(detail: string): string | undefined {
  return sandboxNotice(sandboxPolicyFromEnv(), detail);
}
