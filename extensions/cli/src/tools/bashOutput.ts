import { inlineToolResultMaxChars, spillNote } from "core/tools/toolOutput.js";
import {
  envOrScaledOutputChars,
  parseEnvNumber,
  truncateOutputFromStart,
} from "core/util/truncateOutput.js";

// Output truncation defaults, tuned for a 200k window and scaled to the
// model's window at run time. 30k chars is about 7.5k tokens: every byte
// past this rides in every later request of the session.
const DEFAULT_BASH_MAX_CHARS = 30000;
const DEFAULT_BASH_MAX_LINES = 1000;

export function getBashMaxChars(contextWindow?: number): number {
  return envOrScaledOutputChars(
    process.env.TNT_BASH_MAX_OUTPUT_CHARS,
    DEFAULT_BASH_MAX_CHARS,
    contextWindow,
  );
}

export function getBashMaxLines(): number {
  return parseEnvNumber(
    process.env.TNT_BASH_MAX_OUTPUT_LINES,
    DEFAULT_BASH_MAX_LINES,
  );
}

function parallelLimitNote(
  output: string,
  parallelCount: number,
  baseMaxChars: number,
  baseMaxLines: number,
): string {
  if (parallelCount <= 1) return output;
  return (
    output +
    `\n\n(Note: output limit reduced due to ${parallelCount} parallel tool calls. ` +
    `Single-tool limit: ${baseMaxChars.toLocaleString()} characters or ${baseMaxLines.toLocaleString()} lines.)`
  );
}

/**
 * The output as the model receives it: the tail inside the inline budget,
 * and - when anything was cut - a note saying how much and where the whole
 * output was spilled. Truncating without the spill used to destroy the head
 * of a build log irretrievably; the model then re-ran the command piped
 * through head/tail to recover it, paying for the run twice.
 *
 * The inline budget is the session's 25k tool-result cap (toolOutput.ts),
 * not this tool's own 30k ceiling: past the session cap the stream layer
 * head-previews the result, which would discard exactly the tail kept here.
 * Headroom is reserved for the notes appended after the cut.
 */
export function presentBashOutput(
  output: string,
  limits: { maxChars: number; maxLines: number; parallelCount: number },
): string {
  const { maxLines, parallelCount } = limits;
  const inlineBudget = Math.max(
    500,
    Math.min(limits.maxChars, inlineToolResultMaxChars() - 800),
  );
  const truncation = truncateOutputFromStart(output, {
    maxChars: inlineBudget,
    maxLines,
  });
  if (!truncation.wasTruncated) {
    return truncation.output;
  }
  const omittedChars = Math.max(0, output.length - truncation.output.length);
  const note = spillNote({
    toolName: "Bash",
    fullContent: output,
    omittedDescription: `about ${omittedChars.toLocaleString()} of ${output.length.toLocaleString()} characters were omitted from the start; the end of the output is shown`,
  });
  return parallelLimitNote(
    `${truncation.output}\n\n${note}`,
    parallelCount,
    getBashMaxChars(),
    getBashMaxLines(),
  );
}
