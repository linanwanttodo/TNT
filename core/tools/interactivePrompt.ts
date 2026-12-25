/**
 * Recognises the end of a command's output when it is a prompt waiting for an
 * answer on standard input. A command that sits at a prompt would otherwise
 * look like a slow command and hold the turn until the inactivity timeout.
 *
 * The detection feeds two decisions: a secret prompt (password, passphrase)
 * must be answered by the person at the keyboard, while a confirmation or a
 * plain value prompt may also be answered in advance through the tool's input
 * parameter. The text here is model-facing; the UI localises its own labels.
 */

/**
 * How long a command's output must be quiet before its tail is read as a
 * prompt. A program that prints "Password:" and keeps working is not waiting;
 * one that stops there is.
 */
export const PROMPT_DEBOUNCE_MS = 150;

export type InteractivePromptKind = "password" | "confirmation" | "input";

export interface InteractivePrompt {
  kind: InteractivePromptKind;
  /** True when the answer is a secret that must never be echoed or logged. */
  masked: boolean;
  /** The command's own prompt text, taken from the last line of its output. */
  prompt: string;
}

const ANSI_ESCAPES =
  // CSI sequences, OSC sequences and two-byte escapes. Prompts often colour
  // the prompt text, and a raw ESC in the line would defeat every pattern.
  /\u001b\[[0-?]*[ -/]*[@-~]|\u001b\][^\u0007]*(?:\u0007|\u001b\\)|\u001b[@-_]/g;

const PASSWORD_PATTERNS = [
  /\bpassword(?:\s+for\s+[^:]*)?\s*:\s*$/i,
  /\bpassphrase(?:\s+for\s+[^:]*)?\s*:\s*$/i,
  /\bpasscode(?:\s+for\s+[^:]*)?\s*:\s*$/i,
  /\b(?:enter\s+)?pin(?:\s+for\s+[^:]*)?\s*:\s*$/i,
  /(?:请输入|输入)?(?:密码|口令|验证码)\s*[：:]\s*$/,
];

const CONFIRMATION_PATTERNS = [
  /[\[(]\s*(?:y\s*\/\s*n|yes\s*\/\s*no|j\s*\/\s*n|是\s*\/\s*否)\s*[\])]\s*[:?？]?\s*$/i,
  /(?:are you sure|do you want to continue|do you want to proceed|continue\?|proceed\?|overwrite\?|replace\?|confirm\?|ok to proceed)\b[^\n]*$/i,
  /(?:是否继续|是否覆盖|是否替换|要继续吗|请确认)\s*[?？]?\s*$/,
];

const INPUT_ENDING = /[:?？]\s*$/;

function stripAnsi(text: string): string {
  return text.replace(ANSI_ESCAPES, "");
}

function lastNonEmptyLine(text: string): string {
  const lines = text.split("\n");
  for (let index = lines.length - 1; index >= 0; index -= 1) {
    const line = lines[index].trim();
    if (line.length > 0) {
      return line;
    }
  }
  return "";
}

/**
 * Look at the tail of a command's output for a prompt that is asking for an
 * answer. Returns undefined when the output does not end in one.
 *
 * A strong prompt (password or confirmation) is recognised wherever it sits
 * on the last line. A generic value prompt only counts when the output stops
 * mid-line, because a line that ends in ':' followed by a newline is usually
 * ordinary output.
 */
export function detectInteractivePrompt(
  output: string,
): InteractivePrompt | undefined {
  if (!output) {
    return undefined;
  }
  const clean = stripAnsi(output).replace(/\r\n?/g, "\n");
  const prompt = lastNonEmptyLine(clean);
  if (!prompt) {
    return undefined;
  }

  // The cursor is still on the prompt's line: no newline has followed it.
  const midLine = !clean.endsWith("\n");
  if (PASSWORD_PATTERNS.some((pattern) => pattern.test(prompt))) {
    return { kind: "password", masked: true, prompt };
  }
  if (
    midLine &&
    CONFIRMATION_PATTERNS.some((pattern) => pattern.test(prompt))
  ) {
    return { kind: "confirmation", masked: false, prompt };
  }
  if (midLine && INPUT_ENDING.test(prompt)) {
    return { kind: "input", masked: false, prompt };
  }
  return undefined;
}
