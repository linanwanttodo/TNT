/**
 * The file side of the HTML export: where it lands and why it did not.
 *
 * A path the user typed is resolved against the working directory and written
 * once, whole. A failure keeps the reason a reader can act on - a directory
 * that is missing, a file that may not be replaced, a full disk - instead of
 * the bare `EACCES` the syscall returns.
 */

import fs from "fs";
import path from "path";

import { t } from "core/i18n/index.js";
import type { Session } from "core/index.js";

import { renderSessionHtml } from "./sessionHtml.js";

/** The name an export gets when the user gave no path. */
export function htmlExportFileName(session: Session): string {
  return `tnt-session-${slugOf(session.title)}-${session.sessionId.slice(0, 8)}.html`;
}

/** Lowercase ASCII words joined by dashes; a CJK title falls back to `untitled`. */
function slugOf(title: string): string {
  const slug = (title || "")
    .toLowerCase()
    .normalize("NFKD")
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/-+/g, "-")
    .slice(0, 40)
    .replace(/^-+|-+$/g, "");
  return slug || "untitled";
}

/** The export could not be written; `message` is what the user should read. */
export class HtmlExportError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "HtmlExportError";
  }
}

function describeWriteError(error: unknown, filePath: string): string {
  const code = (error as NodeJS.ErrnoException)?.code;
  switch (code) {
    case "ENOENT":
      return t("session.exportNoDirectory", { path: path.dirname(filePath) });
    case "EACCES":
    case "EPERM":
      return t("session.exportPermission", { path: filePath });
    case "EISDIR":
      return t("session.exportIsDirectory", { path: filePath });
    case "ENOSPC":
      return t("session.exportNoSpace", { path: filePath });
    default:
      return t("session.exportWriteFailed", {
        path: filePath,
        message: error instanceof Error ? error.message : String(error),
      });
  }
}

export interface HtmlExportOptions {
  exportedAt?: Date;
  branchSummaryIds?: ReadonlySet<string>;
}

/**
 * Renders the session and writes it out, returning the absolute path.
 * @throws {HtmlExportError} when the file cannot be written.
 */
export function writeSessionHtml(
  session: Session,
  targetPath?: string,
  options: HtmlExportOptions = {},
): string {
  const requested = targetPath?.trim();
  const filePath = path.resolve(
    process.cwd(),
    requested && requested !== "" ? requested : htmlExportFileName(session),
  );
  const html = renderSessionHtml(session, {
    exportedAt: options.exportedAt,
    branchSummaryIds: options.branchSummaryIds,
  });
  try {
    fs.writeFileSync(filePath, html, "utf8");
  } catch (error) {
    throw new HtmlExportError(describeWriteError(error, filePath));
  }
  return filePath;
}
