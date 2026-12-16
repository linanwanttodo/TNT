import {
  readPermissionAudit,
  type PermissionAuditEntry,
} from "@tnt/engine/permissions/auditLog.js";
import { getCurrentSessionId } from "@tnt/engine/session/index.js";

import { t } from "../i18n/index.js";
import { safeStdout } from "../startup/init.js";

export interface AuditOptions {
  /** true for the current session, a string for an explicit id. */
  session?: boolean | string;
  json?: boolean;
  limit?: string;
}

function resolveSessionId(
  option: boolean | string | undefined,
): string | undefined {
  if (!option) return undefined;
  if (typeof option === "string") return option;
  try {
    return getCurrentSessionId();
  } catch {
    return undefined;
  }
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
    preview,
  ].join("  ");
}

/**
 * `tnt audit` reads the permission decision trail. It is read-only: the file is
 * appended by the permission manager and never rewritten here.
 */
export async function auditCommand(options: AuditOptions = {}): Promise<void> {
  const limit = Number.parseInt(options.limit ?? "", 10);
  const entries = readPermissionAudit({
    sessionId: resolveSessionId(options.session),
    ...(Number.isFinite(limit) && limit > 0 ? { limit } : {}),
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
