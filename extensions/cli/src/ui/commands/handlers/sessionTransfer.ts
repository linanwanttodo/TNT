import fs from "fs";

import chalk from "chalk";
import { t } from "core/i18n/index.js";
import type { Session } from "core/index.js";
import { v4 as uuidv4 } from "uuid";

import {
  HtmlExportError,
  writeSessionHtml,
} from "../../../export/htmlExport.js";
import { historyAdapter } from "../../../session/historyAdapter.js";
import { getCurrentSession } from "../../../session/index.js";
import { sessionStore } from "../../../session/store.js";
import type { SlashCommandResult } from "../types.js";

const EXPORTED_SESSION_VERSION = 1;

interface ExportedSession {
  version: number;
  exportedAt: string;
  session: Session;
}

function isValidExportedSession(data: unknown): data is ExportedSession {
  if (typeof data !== "object" || data === null) {
    return false;
  }
  const obj = data as Record<string, unknown>;
  return (
    obj.version === EXPORTED_SESSION_VERSION &&
    typeof obj.exportedAt === "string" &&
    typeof obj.session === "object" &&
    obj.session !== null &&
    typeof (obj.session as Record<string, unknown>).sessionId === "string" &&
    typeof (obj.session as Record<string, unknown>).title === "string" &&
    Array.isArray((obj.session as Record<string, unknown>).history)
  );
}

/**
 * The entries the session tree marked as a branch summary.
 *
 * The renderer also recognises the preamble the summary is stored with, so a
 * transcript that was never written by this build - an imported file, a draft
 * session still in memory - still labels the entry correctly. This set is the
 * exact answer when the tree is available.
 */
function branchSummaryIdsOf(sessionId: string): Set<string> | undefined {
  try {
    const view = sessionStore.readTree(sessionId);
    if (!view) {
      return undefined;
    }
    return new Set(
      view.nodes.filter((node) => node.branchSummary).map((node) => node.id),
    );
  } catch {
    return undefined;
  }
}

function exportCurrentSessionAsHtml(targetPath: string): SlashCommandResult {
  try {
    const session = getCurrentSession();
    const filePath = writeSessionHtml(session, targetPath, {
      branchSummaryIds: branchSummaryIdsOf(session.sessionId),
    });
    return {
      exit: false,
      output: chalk.green(t("session.exported", { path: filePath })),
    };
  } catch (error) {
    const message =
      error instanceof HtmlExportError
        ? error.message
        : t("session.exportFailed", {
            message: error instanceof Error ? error.message : String(error),
          });
    return { exit: false, output: chalk.red(message) };
  }
}

/**
 * `/export` picks a session and writes JSON; `/export html [path]` writes the
 * session that is open as one self-contained page.
 */
export function handleExport(args: string[]): SlashCommandResult {
  const [format, ...rest] = args;
  const normalized = format?.toLowerCase();
  if (!normalized || normalized === "json") {
    return {
      exit: false,
      openExportSelector: true,
    };
  }
  if (normalized !== "html") {
    return { exit: false, output: chalk.yellow(t("session.exportUsage")) };
  }
  return exportCurrentSessionAsHtml(rest.join(" ").trim());
}

export function handleImport(args: string[]): SlashCommandResult {
  const filePath = args.join(" ").trim();
  if (!filePath) {
    return {
      exit: false,
      output: chalk.yellow(t("session.importUsage")),
    };
  }

  if (!fs.existsSync(filePath)) {
    return {
      exit: false,
      output: chalk.red(t("session.fileNotFound", { path: filePath })),
    };
  }

  try {
    const fileContent = fs.readFileSync(filePath, "utf-8");
    const exportedData: unknown = JSON.parse(fileContent);

    if (!isValidExportedSession(exportedData)) {
      return {
        exit: false,
        output: chalk.red(t("session.invalidFile")),
      };
    }

    let session = exportedData.session;

    let existing: Session | null = null;
    try {
      existing = historyAdapter.load(session.sessionId);
    } catch {
      existing = null;
    }
    const sessionExists = existing !== null && existing.history.length > 0;

    if (sessionExists) {
      const originalId = session.sessionId;
      session = {
        ...session,
        sessionId: uuidv4(),
      };
      historyAdapter.save(session);
      return {
        exit: false,
        output: chalk.green(
          `${t("session.importedWithId", { id: session.sessionId })}\n` +
            chalk.gray(t("session.originalId", { id: originalId })),
        ),
      };
    }

    historyAdapter.save(session);
    return {
      exit: false,
      output: chalk.green(
        t("session.imported", {
          id: session.sessionId,
          title: session.title,
        }),
      ),
    };
  } catch (error: any) {
    return {
      exit: false,
      output: chalk.red(t("session.importFailed", { message: error.message })),
    };
  }
}
