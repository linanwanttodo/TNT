import {
  getUserSettingsPath,
  writeSettingsValue,
} from "../../../config/settingsFiles.js";
import { t } from "../../../i18n/index.js";
import {
  isLatexMathEnabled,
  parseLatexMode,
  setLatexMathEnabled,
} from "../../latexMode.js";
import type { SlashCommandResult } from "../types.js";

/**
 * `/latex` switches math rendering in narration and saves the choice, so the
 * next session starts the same way. `/latex on` and `/latex off` are the
 * explicit forms; a bare `/latex` toggles.
 */
export function handleLatex(args: string[]): SlashCommandResult {
  const requested = args.join(" ").trim();
  let next = !isLatexMathEnabled();

  if (requested !== "") {
    const parsed = parseLatexMode(requested);
    if (parsed === undefined) {
      return {
        output: t("latex.invalid", { value: requested }),
        localOnly: true,
      };
    }
    next = parsed;
  }

  setLatexMathEnabled(next);
  // Persisted so the choice outlives the session; the store only holds the
  // live value.
  writeSettingsValue(getUserSettingsPath(), "latexMath", next ? "on" : "off");

  return {
    output: next ? t("latex.enabled") : t("latex.disabled"),
    localOnly: true,
  };
}
