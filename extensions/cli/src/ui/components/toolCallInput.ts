import { formatToolArgument } from "core/tools/formatters.js";

/** Keys that describe a call best, most specific first. */
export const DESCRIPTION_KEYS = [
  "command",
  "file_path",
  "path",
  "pattern",
  "url",
  "query",
  "prompt",
  "text",
  "name",
];

/**
 * The complete input of a call, shown once the row is expanded. A title that
 * already carries every argument (one short subject) needs no second copy, so
 * this returns an empty string there. A clipped command or a call with extra
 * arguments gets the full text so nothing stays hidden behind the one-line
 * summary.
 */
export function describeFullInput(shell: boolean, args: any): string {
  if (!args || typeof args !== "object" || Array.isArray(args)) {
    return "";
  }
  const entries = Object.entries(args as Record<string, unknown>).filter(
    ([, value]) => value !== undefined && value !== null,
  );
  if (entries.length === 0) {
    return "";
  }

  const chosenKey =
    DESCRIPTION_KEYS.find((key) => key in (args as Record<string, unknown>)) ??
    entries[0][0];
  const chosenValue = (args as Record<string, unknown>)[chosenKey];
  const chosenText =
    typeof chosenValue === "string" ? chosenValue : String(chosenValue);
  const formatted = formatToolArgument(chosenText.split("\n")[0].trim());
  const titleCarriesIt =
    entries.length === 1 &&
    !chosenText.includes("\n") &&
    formatted.length <= 100;
  if (titleCarriesIt) {
    return "";
  }

  if (shell && typeof (args as Record<string, unknown>).command === "string") {
    const rest: Record<string, unknown> = {};
    for (const [key, value] of entries) {
      if (key !== "command") {
        rest[key] = value;
      }
    }
    const extra =
      Object.keys(rest).length > 0 ? ` ${JSON.stringify(rest)}` : "";
    return `${chosenText}${extra}`;
  }
  return JSON.stringify(args, (_key, value) =>
    typeof value === "string" && value.length > FULL_INPUT_STRING_LIMIT
      ? `${value.slice(0, FULL_INPUT_STRING_LIMIT)}… (${
          value.length - FULL_INPUT_STRING_LIMIT
        } more characters)`
      : value,
  );
}

/** String argument values are clipped to this length in the expanded input. */
const FULL_INPUT_STRING_LIMIT = 4_000;
