import readline from "readline";

import { globalDir } from "core/util/globalDir.js";
import { logger } from "core/util/log.js";
import {
  maybeRunAutoRetention,
  runRetention,
  type RetentionReport,
} from "core/util/retention.js";

import {
  collectDoctorReport,
  formatBytes,
  type DoctorReport,
} from "./doctorReport.js";
import { waitForCurrentSessionId } from "./waitForCurrentSessionId.js";

export {
  collectDoctorReport,
  formatBytes,
  type DoctorDirEntry,
  type DoctorIndexReport,
  type DoctorReport,
} from "./doctorReport.js";

/**
 * `tnt doctor` - a read-only health check of the state directory, plus
 * `--clean` to apply the retention policy (see core/util/retention.ts) on
 * demand.
 *
 * The report is built as data first (`collectDoctorReport`) and rendered
 * second, so `--json` and the text view can never disagree. Cleaning is the
 * only write path, and it goes through the same `runRetention` the automatic
 * daily pass uses: expired sessions move to the trash, the trash is pruned,
 * active sessions are never touched.
 */

export function formatDoctorReport(report: DoctorReport): string {
  const lines: string[] = [];
  lines.push(`TNT state directory: ${report.root}`);
  lines.push(`Total: ${formatBytes(report.totalBytes)}`);
  lines.push("");
  for (const dir of report.directories) {
    if (!dir.present) continue;
    lines.push(
      `  ${dir.name.padEnd(16)} ${formatBytes(dir.sizeBytes).padStart(10)}` +
        `  (${dir.fileCount} files)`,
    );
  }
  if (report.rootFilesBytes > 0) {
    lines.push(
      `  ${"(root files)".padEnd(16)} ${formatBytes(report.rootFilesBytes).padStart(10)}`,
    );
  }
  lines.push("");
  lines.push(
    `Sessions: ${report.sessions.count}, ${formatBytes(report.sessions.totalBytes)}`,
  );
  for (const session of report.sessions.largest) {
    lines.push(
      `  ${formatBytes(session.sizeBytes).padStart(10)}  ${session.id}` +
        (session.title ? `  ${session.title}` : "") +
        `  (updated ${session.updatedAt.slice(0, 10)})`,
    );
  }
  if (report.index.present) {
    lines.push(
      `Index: index.sqlite ${formatBytes(report.index.sqliteBytes)}` +
        (report.index.walBytes > 0
          ? ` + WAL ${formatBytes(report.index.walBytes)}`
          : ""),
    );
    if (report.index.tables) {
      const rows = Object.entries(report.index.tables)
        .map(([table, n]) => `${table}=${n}`)
        .join(", ");
      if (rows) lines.push(`  rows: ${rows}`);
    }
    if (report.index.orphanEstimate) {
      lines.push(
        `  orphan estimate: ${report.index.orphanEstimate.danglingChunkTags} ` +
          `dangling chunk tags, ${report.index.orphanEstimate.duplicateChunks} ` +
          "duplicate chunks",
      );
    }
    if (report.index.note) lines.push(`  note: ${report.index.note}`);
  }
  lines.push(
    `Trash: ${report.trash.entries} entr(ies), ${formatBytes(report.trash.totalBytes)}`,
  );
  const attachments = report.hooks.find((h) => h.name === "attachments");
  if (attachments && attachments.fileCount !== undefined) {
    lines.push(
      `Attachments: ${attachments.fileCount} files, ` +
        formatBytes(attachments.sizeBytes ?? 0) +
        (attachments.expiredCount
          ? ` (${attachments.expiredCount} past the age limit` +
            (attachments.actionableCount === 0
              ? ", kept: no reference information registered)"
              : ")")
          : ""),
    );
  }
  lines.push(
    `Retention: ${report.retention.enabled ? "on" : "off"} ` +
      `(${report.retention.source}); sessions ` +
      `${Math.round(report.retention.policy.sessionMaxAgeMs / 86400000)}d / ` +
      `${formatBytes(report.retention.policy.sessionMaxTotalBytes)}, trash ` +
      `${Math.round(report.retention.policy.trashMaxAgeMs / 86400000)}d / ` +
      `${formatBytes(report.retention.policy.trashMaxTotalBytes)}`,
  );
  lines.push("");
  lines.push("Recommendations:");
  for (const recommendation of report.recommendations) {
    lines.push(`  - ${recommendation}`);
  }
  return lines.join("\n");
}

export interface DoctorOptions {
  clean?: boolean;
  yes?: boolean;
  json?: boolean;
  root?: string;
  now?: number;
  /** Injectable for tests; defaults to a readline y/N prompt. */
  confirm?: (question: string) => Promise<boolean>;
  write?: (text: string) => void;
  isTTY?: boolean;
}

export interface DoctorOutcome {
  report: DoctorReport;
  cleaned: boolean;
  needsConfirmation: boolean;
  cleanResult?: RetentionReport;
}

async function promptConfirm(question: string): Promise<boolean> {
  const rl = readline.createInterface({
    input: process.stdin,
    output: process.stderr,
  });
  try {
    const answer = await new Promise<string>((resolve) =>
      rl.question(question, resolve),
    );
    return /^y(es)?$/i.test(answer.trim());
  } finally {
    rl.close();
  }
}

/** The itemised list shown before the confirmation prompt. */
function formatCleanPlan(plan: RetentionReport): string {
  const lines = ["\nCleanup plan:"];
  for (const removed of plan.sessions.removed) {
    lines.push(
      `  move session ${removed.id} (${formatBytes(removed.sizeBytes)}, ` +
        `${removed.reason}) to trash`,
    );
  }
  for (const removed of plan.trash.removed) {
    lines.push(
      `  delete trash ${removed.path} (${formatBytes(removed.sizeBytes)}, ` +
        `${removed.reason})`,
    );
  }
  for (const hook of plan.hooks) {
    // Only what a prune would actually remove belongs in the plan;
    // expired-but-blocked files (attachments with no reference
    // information) are reported in the summary, not promised here.
    const actionable = hook.actionableCount ?? hook.expiredCount;
    if (actionable) {
      lines.push(
        `  ${hook.name}: ${actionable} expired file(s)` +
          (hook.note ? ` - ${hook.note}` : ""),
      );
    }
  }
  return lines.join("\n");
}

export async function doctorCommand(
  options: DoctorOptions = {},
): Promise<DoctorOutcome> {
  const root = options.root ?? globalDir();
  const now = options.now ?? Date.now();
  const write = options.write ?? ((text: string) => console.log(text));
  const report = await collectDoctorReport(root, now);
  const outcome: DoctorOutcome = {
    report,
    cleaned: false,
    needsConfirmation: false,
  };

  if (!options.clean) {
    write(
      options.json
        ? JSON.stringify(report, null, 2)
        : formatDoctorReport(report),
    );
    return outcome;
  }

  // Manual --clean is an explicit request, so it runs even when the
  // automatic pass is switched off; the report says which state it is in.
  const plan = await runRetention(root, {
    policy: report.retention.policy,
    now,
    dryRun: true,
  });
  const nothingToDo =
    plan.sessions.removed.length === 0 &&
    plan.trash.removed.length === 0 &&
    plan.hooks.every((hook) => !(hook.actionableCount ?? hook.expiredCount));

  if (nothingToDo) {
    if (options.json) {
      write(JSON.stringify({ ...report, clean: plan }, null, 2));
    } else {
      write(formatDoctorReport(report));
      write("\nNothing to clean: everything is within the retention limits.");
    }
    outcome.cleanResult = plan;
    return outcome;
  }

  if (!options.yes) {
    const interactive =
      !options.json && (options.isTTY ?? Boolean(process.stdin.isTTY));
    if (!interactive) {
      outcome.needsConfirmation = true;
      outcome.cleanResult = plan;
      if (options.json) {
        write(
          JSON.stringify(
            { ...report, clean: plan, needsConfirmation: true },
            null,
            2,
          ),
        );
      } else {
        write(formatDoctorReport(report));
        write(
          "\nRe-run with --yes to apply this cleanup (stdin is not a TTY, " +
            "so no confirmation prompt is possible).",
        );
      }
      return outcome;
    }
    write(formatDoctorReport(report));
    write(formatCleanPlan(plan));
    const confirmed = await (options.confirm ?? promptConfirm)(
      "Apply this cleanup? [y/N] ",
    );
    if (!confirmed) {
      write("Aborted; nothing was changed.");
      outcome.needsConfirmation = true;
      outcome.cleanResult = plan;
      return outcome;
    }
  }

  const result = await runRetention(root, {
    policy: report.retention.policy,
    now,
  });
  outcome.cleaned = true;
  outcome.cleanResult = result;
  if (options.json) {
    write(JSON.stringify({ ...report, clean: result }, null, 2));
  } else {
    if (options.yes) write(formatDoctorReport(report));
    write(
      `\nCleaned: ${result.sessions.removed.length} session(s) moved to ` +
        `trash, ${result.trash.removed.length} trash entr(ies) deleted, ` +
        `${formatBytes(result.freedBytes)} freed.`,
    );
    for (const error of result.errors) {
      write(`  error: ${error.path}: ${error.message}`);
    }
  }
  return outcome;
}

/**
 * The automatic pass, scheduled off the startup path: the throttle check is
 * a single small file read, and the pass itself runs after the first tick so
 * it never delays the prompt. A short-lived headless run may exit before it
 * fires; the timestamp is only written on completion, so the next start
 * retries. Failures are logged, never surfaced to the session.
 */
export function scheduleAutoRetention(): void {
  void import("./storage.js").then(({ scheduleAutoStorageCaps }) =>
    scheduleAutoStorageCaps(),
  );
  setImmediate(() => {
    void (async () => {
      // Protect this process's current session explicitly. The lease and
      // activity-window checks usually cover it, but a resumed session
      // whose lease has not been taken yet (or an old transcript being
      // reopened) must never be expired out from under the user by the
      // startup pass.
      //
      // This is scheduled before chat() creates or resumes a session, so
      // reading the current id on the first tick almost always found
      // none and the pass ran with an empty protected set. Wait until a
      // session exists (the resume picker can take a while) before
      // running at all; if none appears, skip this start entirely —
      // the daily throttle is only stamped by a completed pass, so the
      // next start retries. The ids are also passed as a provider, so
      // a session switched to mid-pass is re-checked before each rename.
      let session: typeof import("core/session/index.js");
      try {
        session = await import("core/session/index.js");
      } catch {
        // No session module state to protect; lease checks still apply.
        return maybeRunAutoRetention(globalDir());
      }
      const currentSessionId = () =>
        session.hasSession() ? session.getCurrentSessionId() : undefined;
      if (!(await waitForCurrentSessionId(currentSessionId))) {
        logger.debug(
          "Automatic retention skipped: no current session appeared; " +
            "the next start will retry.",
        );
        return { ran: false, reason: "not-due" as const };
      }
      return maybeRunAutoRetention(globalDir(), {
        protectedIds: () => {
          const id = currentSessionId();
          return new Set(id ? [id] : []);
        },
      });
    })()
      .then((result) => {
        if (result.ran && result.report) {
          const { sessions, trash, freedBytes } = result.report;
          if (sessions.removed.length > 0 || trash.removed.length > 0) {
            logger.info(
              `Retention: moved ${sessions.removed.length} expired ` +
                `session(s) to trash, deleted ${trash.removed.length} ` +
                `trash entr(ies), freed ${formatBytes(freedBytes)}. ` +
                "Disable with TNT_RETENTION=off.",
            );
          }
        }
      })
      .catch((error: unknown) => {
        logger.debug(
          `Automatic retention failed: ${
            error instanceof Error ? error.message : String(error)
          }`,
        );
      });
  });
}
