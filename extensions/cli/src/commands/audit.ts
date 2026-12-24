import { t } from "core/i18n/index.js";
import {
  readPermissionAudit,
  type PermissionAuditEntry,
} from "core/permissions/auditLog.js";
import { currentOrLatestSessionId } from "core/session/index.js";

import { safeStdout } from "../startup/init.js";

export interface AuditOptions {
  /** true for the current session, a string for an explicit id. */
  session?: boolean | string;
  json?: boolean;
  limit?: string;
  since?: string;
  until?: string;
}

function resolveSessionId(
  option: boolean | string | undefined,
): string | undefined {
  if (!option) return undefined;
  if (typeof option === "string") return option;
  try {
    return currentOrLatestSessionId();
  } catch {
    return undefined;
  }
}

function parseTimeBound(
  value: string | undefined,
  option: string,
): number | undefined {
  if (value === undefined) return undefined;
  const time = Date.parse(value);
  if (!Number.isFinite(time)) {
    throw new Error(t("audit.invalidTime", { option, value }));
  }
  return time;
}

function formatEntry(entry: PermissionAuditEntry): string {
  const argumentsText = entry.arguments ?? "";
  const preview =
    argumentsText.length > 120
      ? `${argumentsText.slice(0, 117)}...`
      : argumentsText;
  return [
    entry.timestamp,
    entry.decision.padEnd(9),
    entry.toolName.padEnd(14),
    entry.sessionId,
    (entry.source ?? "manual").padEnd(6),
    preview,
  ].join("  ");
}

/**
 * `tnt audit` reads the permission decision trail. It is read-only: the file is
 * appended by the permission manager and never rewritten here.
 */
export async function auditCommand(options: AuditOptions = {}): Promise<void> {
  const limit = Number.parseInt(options.limit ?? "", 10);
  const since = parseTimeBound(options.since, "--since");
  const until = parseTimeBound(options.until, "--until");
  const sessionId = resolveSessionId(options.session);
  // A requested session that cannot be named matches nothing. Reading the
  // whole trail instead would answer a narrower question with other sessions'
  // decisions.
  const sessionUnresolved = Boolean(options.session) && sessionId === undefined;
  const entries = sessionUnresolved
    ? []
    : readPermissionAudit({
        ...(sessionId === undefined ? {} : { sessionId }),
        ...(Number.isFinite(limit) && limit > 0 ? { limit } : {}),
        ...(since === undefined ? {} : { since }),
        ...(until === undefined ? {} : { until }),
      });

  if (options.json) {
    safeStdout(`${JSON.stringify(entries, null, 2)}\n`);
    return;
  }
  if (entries.length === 0) {
    safeStdout(`${t("audit.noEntries")}\n`);
    return;
  }
  safeStdout(
    [t("audit.header"), ...entries.map(formatEntry)].join("\n") + "\n",
  );
}
