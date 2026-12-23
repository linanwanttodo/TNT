import {
  getUserSettingsPath,
  writeSettingsValue,
} from "../../../config/settingsFiles.js";
import { t } from "../../../i18n/index.js";
import {
  getEditorMode,
  parseEditorMode,
  setEditorMode,
} from "../../../session/editorMode.js";
import type { EditorMode } from "../../../session/editorMode.js";
import type { SlashCommandResult } from "../types.js";

/**
 * `/vim` switches the composer between plain typing and vim keys and saves the
 * choice, so the next session starts the same way. `/vim on` and `/vim off` are
 * the explicit forms; a bare `/vim` toggles.
 */
export function handleVim(args: string[]): SlashCommandResult {
  const requested = args.join(" ").trim();
  let next: EditorMode = getEditorMode() === "vim" ? "default" : "vim";

  if (requested !== "") {
    const parsed = parseEditorMode(requested);
    if (requested.toLowerCase() === "on") {
      next = "vim";
    } else if (parsed) {
      next = parsed;
    } else {
      return {
        output: t("vim.invalid", { value: requested }),
        localOnly: true,
      };
    }
  }

  setEditorMode(next);
  // Persisted so the choice outlives the session; the store only holds the
  // live value.
  writeSettingsValue(getUserSettingsPath(), "editorMode", next);

  return {
    output: next === "vim" ? t("vim.enabled") : t("vim.disabled"),
    localOnly: true,
  };
}
