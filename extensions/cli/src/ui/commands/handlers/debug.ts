import { formatSessionList } from "core/dap/format.js";
import { debugSessions } from "core/dap/session.js";

import { t } from "../../../i18n/index.js";
import type { SlashCommandResult } from "../types.js";

/**
 * `/debug` shows the active debug session: status, where the program is
 * paused, and the breakpoints it holds. The text is built in core so a
 * second host shows the same state without re-implementing the layout.
 */
export function handleDebug(): SlashCommandResult {
  const sessions = debugSessions().listSessions();
  return {
    output:
      sessions.length === 0 ? t("debug.none") : formatSessionList(sessions),
    localOnly: true,
  };
}
