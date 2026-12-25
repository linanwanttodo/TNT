import { spawn } from "child_process";
import path from "path";

import type {
  AutonomousHeartbeatContext,
  AutonomousRunResult,
} from "core/autonomous/index.js";
import { t } from "core/i18n/index.js";

export interface AutonomousExecutorOptions {
  /** Entry script to run; defaults to this CLI's own entry. */
  entry?: string;
  /** Node binary; defaults to the current process. */
  nodePath?: string;
  /** Extra environment entries for the child process. */
  env?: NodeJS.ProcessEnv;
}

interface StreamResultLine {
  type?: unknown;
  subtype?: unknown;
  content?: unknown;
  error?: unknown;
  usage?: {
    promptTokens?: unknown;
    completionTokens?: unknown;
    totalCost?: unknown;
  };
}

function parseResultLine(output: string): StreamResultLine | undefined {
  const lines = output
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean);
  for (let index = lines.length - 1; index >= 0; index--) {
    try {
      const parsed = JSON.parse(lines[index]) as StreamResultLine;
      if (parsed && parsed.type === "result") {
        return parsed;
      }
    } catch {
      // Non-JSON lines are ignored; the result line is the last JSON object.
    }
  }
  return undefined;
}

function sectionItems(lines: string[], label: string): string[] {
  const pattern = new RegExp(`^\\s*${label}\\s*:\\s*(.*)$`, "i");
  const items: string[] = [];
  let capturing = false;
  for (const line of lines) {
    const match = line.match(pattern);
    if (match) {
      capturing = true;
      const inline = match[1].trim();
      if (inline) {
        items.push(...inline.split(";").map((item) => item.trim()));
      }
      continue;
    }
    if (!capturing) {
      continue;
    }
    const bullet = line.match(/^\s*(?:[-*]|\d+\.)\s+(.+)$/);
    if (bullet) {
      items.push(bullet[1].trim());
      continue;
    }
    if (line.trim()) {
      capturing = false;
    }
  }
  return items.filter(Boolean);
}

function parseProgress(lines: string[], evidenceCount: number): boolean {
  const flag = lines
    .map((line) => line.match(/^\s*Progress\s*:\s*(yes|no|true|false)\s*$/i))
    .find((match): match is RegExpMatchArray => match !== null);
  if (flag) {
    return /^(yes|true)$/i.test(flag[1]);
  }
  return evidenceCount > 0;
}

function firstSummaryLine(content: string): string {
  for (const line of content.split("\n")) {
    const trimmed = line.trim();
    if (
      trimmed &&
      !/^(evidence|progress|next step|blockers?)\s*:/i.test(trimmed)
    ) {
      return trimmed.slice(0, 500);
    }
  }
  return content.trim().slice(0, 500) || "autonomous run completed";
}

/** Converts one headless stream-json run into the heartbeat result shape. */
export function parseAutonomousRunOutput(
  output: string,
  exitCode: number,
): AutonomousRunResult {
  const resultLine = parseResultLine(output);
  if (exitCode !== 0 || resultLine?.subtype === "error") {
    const detail =
      typeof resultLine?.error === "string" && resultLine.error.trim()
        ? resultLine.error.trim()
        : output.trim().slice(-2000);
    throw new Error(detail || t("goals.executorFailed", { exitCode }));
  }
  const content =
    typeof resultLine?.content === "string"
      ? resultLine.content
      : output.trim();
  const lines = content.split("\n");
  const evidence = sectionItems(lines, "evidence");
  if (evidence.length === 0) {
    evidence.push(...sectionItems(lines, "proof"));
  }
  const blockers = sectionItems(lines, "blockers").concat(
    sectionItems(lines, "blocker"),
  );
  const tokensRaw =
    Number(resultLine?.usage?.promptTokens ?? 0) +
    Number(resultLine?.usage?.completionTokens ?? 0);
  const costRaw = Number(resultLine?.usage?.totalCost ?? 0);
  const nextStep = sectionItems(lines, "next step")[0];
  const result: AutonomousRunResult = {
    summary: firstSummaryLine(content),
    evidence,
    progress: parseProgress(lines, evidence.length),
  };
  if (Number.isFinite(tokensRaw) && tokensRaw > 0) {
    result.tokens = tokensRaw;
  }
  if (Number.isFinite(costRaw) && costRaw > 0) {
    result.costUsd = costRaw;
  }
  if (nextStep) {
    result.nextStep = nextStep;
  }
  if (blockers.length > 0) {
    result.blockers = blockers;
  }
  return result;
}

function buildArgs(
  context: AutonomousHeartbeatContext,
  entry: string,
): string[] {
  const cliArgs = [
    "-p",
    context.wakePrompt,
    "--format",
    "stream-json",
    "--permission-mode",
    "auto",
  ];
  return entry.endsWith(".ts")
    ? ["--import", "tsx", entry, ...cliArgs]
    : [entry, ...cliArgs];
}

/**
 * Spawn this CLI headless in the goal workspace and turn its result line into
 * an autonomous run result. A non-zero exit or a result error rejects so the
 * heartbeat records a failure and applies backoff/rate-limit spacing.
 */
export function executeAutonomousGoal(
  context: AutonomousHeartbeatContext,
  options: AutonomousExecutorOptions = {},
): Promise<AutonomousRunResult> {
  return new Promise((resolve, reject) => {
    const entry = options.entry ?? process.argv[1];
    const nodePath = options.nodePath ?? process.execPath;
    const args = buildArgs(context, entry);
    const workspace = context.goal.workspace;
    if (!workspace || !path.isAbsolute(workspace)) {
      reject(
        new Error(
          `Autonomous goal workspace must be an absolute path: ${JSON.stringify(workspace)}`,
        ),
      );
      return;
    }
    const child = spawn(nodePath, args, {
      cwd: workspace,
      env: {
        ...process.env,
        ...options.env,
        TNT_AUTONOMOUS_GOAL_ID: context.goal.id,
      },
      stdio: ["ignore", "pipe", "pipe"],
    });
    let output = "";
    const collect = (chunk: Buffer) => {
      output = (output + chunk.toString()).slice(-64_000);
    };
    child.stdout.on("data", collect);
    child.stderr.on("data", collect);
    const onAbort = () => {
      if (!child.killed) {
        child.kill("SIGTERM");
      }
    };
    context.signal.addEventListener("abort", onAbort, { once: true });
    child.on("error", (error) => {
      context.signal.removeEventListener("abort", onAbort);
      reject(
        new Error(
          t("goals.executorStartFailed", {
            entry,
            message: error.message,
          }),
        ),
      );
    });
    child.on("close", (code) => {
      context.signal.removeEventListener("abort", onAbort);
      if (context.signal.aborted) {
        reject(new Error(t("goals.executorAborted")));
        return;
      }
      try {
        resolve(parseAutonomousRunOutput(output, code ?? 1));
      } catch (error) {
        reject(error);
      }
    });
  });
}
