import { execFile } from "node:child_process";
import { basename } from "node:path";
import { promisify } from "node:util";
import type {
  AgentPanelBranches,
  AgentPanelContext,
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

export async function readAgentPanelContext(
  workspacePaths: string[],
  git: GitRunner = runGit,
  machine: "local" | "remote" = "local",
): Promise<AgentPanelContext> {
  const workspacePath = workspacePaths[0] ?? "";
  const branch = workspacePath
    ? await currentBranch(workspacePath, git)
    : undefined;
  return {
    workspaceName: workspacePath ? basename(workspacePath) : "",
    workspacePath,
    workspaces: workspacePaths,
    branch,
    isGit: branch !== undefined,
    machine,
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

export async function checkoutAgentPanelBranch(
  cwd: string,
  name: string,
  git: GitRunner = runGit,
): Promise<AgentPanelBranches> {
  const trimmed = name.trim();
  if (!cwd || !isValidBranchName(trimmed)) {
    throw new Error(`Invalid branch name: ${name}`);
  }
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
  await git(cwd, ["checkout", "-b", trimmed]);
  return readAgentPanelBranches(cwd, git);
}
