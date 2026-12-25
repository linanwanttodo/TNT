import { execFile } from "node:child_process";
import { promisify } from "node:util";
import type {
  AgentPanelBranches,
  AgentPanelContext,
  AgentPanelMachine,
} from "core/protocol/coreWebview";

const execFileAsync = promisify(execFile);

export type GitRunner = (cwd: string, args: string[]) => Promise<string>;

export function runGit(cwd: string, args: string[]): Promise<string> {
  return execFileAsync("git", args, { cwd }).then((result) => result.stdout);
}

export function parseBranchList(output: string): string[] {
  return output
    .split(/\r?\n/)
    .map((line) => line.trim())
    .filter((line) => line.length > 0);
}

export function normalizeCurrentBranch(output: string): string | undefined {
  const branch = output.trim();
  return branch && branch !== "HEAD" ? branch : undefined;
}

export function isValidBranchName(name: string): boolean {
  const trimmed = name.trim();
  if (!trimmed || trimmed.startsWith("-") || trimmed.endsWith("/")) {
    return false;
  }
  return /^[\w./-]+$/.test(trimmed) && !trimmed.includes("..");
}

async function currentBranch(
  cwd: string,
  git: GitRunner,
): Promise<string | undefined> {
  try {
    return normalizeCurrentBranch(
      await git(cwd, ["rev-parse", "--abbrev-ref", "HEAD"]),
    );
  } catch {
    return undefined;
  }
}

export interface MachineInfo {
  kind: "local" | "remote";
  remoteName?: string;
}

export function buildAgentPanelMachines(
  machine: MachineInfo,
): AgentPanelMachine[] {
  if (machine.kind === "remote") {
    return [
      {
        id: "remote",
        kind: "remote",
        remoteName: machine.remoteName,
        current: true,
      },
      { id: "local", kind: "local", current: false },
    ];
  }
  return [{ id: "local", kind: "local", current: true }];
}

export async function readAgentPanelContext(
  workspacePaths: string[],
  git: GitRunner = runGit,
  machine: MachineInfo = { kind: "local" },
): Promise<AgentPanelContext> {
  const workspacePath = workspacePaths[0] ?? "";
  const branch = workspacePath
    ? await currentBranch(workspacePath, git)
    : undefined;
  return {
    branch,
    isGit: branch !== undefined,
    machine: machine.kind,
    machines: buildAgentPanelMachines(machine),
  };
}

export async function readAgentPanelBranches(
  cwd: string,
  git: GitRunner = runGit,
): Promise<AgentPanelBranches> {
  if (!cwd) {
    return { branches: [] };
  }
  try {
    const [current, list] = await Promise.all([
      currentBranch(cwd, git),
      git(cwd, ["for-each-ref", "--format=%(refname:short)", "refs/heads"]),
    ]);
    return { current, branches: parseBranchList(list) };
  } catch {
    return { branches: [] };
  }
}

/**
 * Refuses to switch branches in a dirty worktree: git would either reject the
 * checkout or carry the uncommitted work onto a different branch.
 */
export async function assertCleanWorktree(
  cwd: string,
  git: GitRunner = runGit,
): Promise<void> {
  const status = await git(cwd, ["status", "--porcelain"]);
  if (status.trim().length > 0) {
    throw new Error(
      "The workspace has uncommitted changes. Commit or stash them before switching branches.",
    );
  }
}

export async function checkoutAgentPanelBranch(
  cwd: string,
  name: string,
  git: GitRunner = runGit,
): Promise<AgentPanelBranches> {
  const trimmed = name.trim();
  if (!cwd || !isValidBranchName(trimmed)) {
    throw new Error(`Invalid branch name: ${name}`);
  }
  await assertCleanWorktree(cwd, git);
  await git(cwd, ["checkout", trimmed]);
  return readAgentPanelBranches(cwd, git);
}

export async function createAgentPanelBranch(
  cwd: string,
  name: string,
  git: GitRunner = runGit,
): Promise<AgentPanelBranches> {
  const trimmed = name.trim();
  if (!cwd || !isValidBranchName(trimmed)) {
    throw new Error(`Invalid branch name: ${name}`);
  }
  await assertCleanWorktree(cwd, git);
  await git(cwd, ["checkout", "-b", trimmed]);
  return readAgentPanelBranches(cwd, git);
}
