/**
 * LaTeX math, rendered as terminal text.
 *
 * A model writes math as `$...$` or `$$...$$`, and the terminal has no
 * typesetting engine. This module maps a fixed, documented subset onto Unicode
 * and passes everything else through untouched: a reader sees either a finished
 * expression or the source they already had, never a half-converted one.
 *
 * `renderLatex` answers for one expression and returns undefined when the
 * subset does not cover it, so a caller can keep the original bytes.
 * `latexText.ts` is the prose side: it finds the spans and applies this.
 *
 * Nothing here consults terminal width, colour, locale or renderer state: the
 * same input always produces the same string. Fractions are linear (`1/2`), not
 * stacked, and matrices and other environments are deliberately outside the
 * subset (see docs/cli/tui.mdx).
 */

import {
  ACCENTS,
  BLACKBOARD,
  FONT_SWITCH_COMMANDS,
  IGNORED_COMMANDS,
  NEGATED_SYMBOLS,
  NEGATIVE_SPACING_COMMANDS,
  PLAIN_WRAPPERS,
  SIZE_COMMANDS,
  SPACING_COMMANDS,
  SUBSCRIPTS,
  SUPERSCRIPTS,
} from "./latexMarks.js";
import {
  DISPLAY_LIMIT_SYMBOLS,
  LIMIT_OPERATORS,
  NAMED_OPERATORS,
  RELATION_COMMANDS,
  SYMBOLS,
} from "./latexSymbols.js";

/** Longer expressions are passed through; a paragraph is not a formula. */
const MAX_EXPRESSION_LENGTH = 4000;

/** Deeper nesting is passed through rather than risking a blown stack. */
const MAX_NESTING_DEPTH = 32;

/** A backslash in front of these prints the character itself. */
const ESCAPED_CHARACTERS = new Set(["{", "}", "$", "%", "#", "_", "&"]);

const NAMED_OPERATOR_START = "\u{f0004}";
const NAMED_OPERATOR_END = "\u{f0005}";
const NAMED_OPERATOR_LEFT_SPACING = /(?<=[\p{L}\p{N})\]])\u{f0004}/gu;
const NAMED_OPERATOR_RIGHT_SPACING = /\u{f0005}(?=[\p{L}\p{N}\u221a])/gu;

/**
 * Thrown when an expression leaves the subset. A shared instance rather than a
 * class: there is exactly one failure, it carries no payload, and the catch
 * below only needs identity.
 */
const UNSUPPORTED_EXPRESSION = new Error("unsupported LaTeX expression");

function replaceCharacters(
  value: string,
  replacements: Readonly<Record<string, string>>,
): string | undefined {
  let result = "";
  for (const character of value) {
    const replacement = replacements[character];
    if (replacement === undefined) {
      return undefined;
    }
    result += replacement;
  }
  return result;
}

function normalizeScriptValue(value: string): string {
  return value.trim().replace(/\s*([=+-])\s*/g, "$1");
}

function formatUnicodeScript(
  value: string,
  kind: "sub" | "sup",
): string | undefined {
  return replaceCharacters(
    normalizeScriptValue(value),
    kind === "sub" ? SUBSCRIPTS : SUPERSCRIPTS,
  );
}

function formatScript(value: string, kind: "sub" | "sup"): string {
  const normalized = normalizeScriptValue(value);
  const unicode = formatUnicodeScript(normalized, kind);
  if (unicode !== undefined) {
    return unicode;
  }

  const prefix = kind === "sub" ? "_" : "^";
  if (
    Array.from(normalized).length === 1 ||
    (kind === "sub" && /^[A-Za-z]+$/.test(normalized))
  ) {
    return `${prefix}${normalized}`;
  }
  return `${prefix}(${normalized})`;
}

function formatFraction(numerator: string, denominator: string): string {
  const top = numerator.trim();
  const bottom = denominator.trim();
  const simpleTop = /^[\p{L}\p{N}.]+$/u.test(top);
  const simpleBottom =
    /^[\p{N}.]+$/u.test(bottom) || Array.from(bottom).length === 1;
  return `${simpleTop ? top : `(${top})`}/${simpleBottom ? bottom : `(${bottom})`}`;
}

function formatRoot(value: string, symbol = "\u221a"): string {
  const trimmed = value.trim();
  return /^[\p{L}\p{N}.]+$/u.test(trimmed)
    ? `${symbol}${trimmed}`
    : `${symbol}(${trimmed})`;
}

function normalizeOutput(value: string): string {
  return value
    .replace(NAMED_OPERATOR_LEFT_SPACING, " ")
    .replaceAll(NAMED_OPERATOR_START, "")
    .replace(NAMED_OPERATOR_RIGHT_SPACING, " ")
    .replaceAll(NAMED_OPERATOR_END, "")
    .split("\n")
    .map((line) => line.replace(/[ \t]+/g, " ").trim())
    .join("\n")
    .trim();
}

class LatexParser {
  private position = 0;
  private nesting = 0;

  constructor(private readonly source: string) {}

  render(): string {
    const value = this.parseSequence();
    if (this.position < this.source.length) {
      throw UNSUPPORTED_EXPRESSION;
    }
    return value;
  }

  private enter(): void {
    this.nesting += 1;
    if (this.nesting > MAX_NESTING_DEPTH) {
      throw UNSUPPORTED_EXPRESSION;
    }
  }

  private leave(): void {
    this.nesting -= 1;
  }

  private skipSpaces(): void {
    while (
      this.position < this.source.length &&
      /\s/.test(this.source[this.position] ?? "")
    ) {
      this.position += 1;
    }
  }

  private parseSequence(nested = false): string {
    let result = "";
    while (this.position < this.source.length) {
      const character = this.source[this.position] ?? "";
      if (character === "}") {
        this.position += 1;
        return result;
      }
      if (character === "{") {
        this.enter();
        this.position += 1;
        result += this.parseSequence(true);
        this.leave();
        continue;
      }
      if (character === "\\") {
        result += this.parseCommand();
        continue;
      }
      if (character === "^" || character === "_") {
        this.position += 1;
        const script = this.parseScripts(character);
        // A named operator keeps its scripts inside its own markers, so the
        // spacing pass still sees where the operator ends.
        result = result.endsWith(NAMED_OPERATOR_END)
          ? `${result.slice(0, -NAMED_OPERATOR_END.length)}${script}${NAMED_OPERATOR_END}`
          : result.trimEnd() + script;
        continue;
      }
      if (character === "~") {
        this.position += 1;
        result += " ";
        continue;
      }
      if (character === "&") {
        this.position += 1;
        continue;
      }
      if (character === "=" || character === "<" || character === ">") {
        this.position += 1;
        result = `${result.trimEnd()} ${character} `;
        continue;
      }
      if (/\s/.test(character)) {
        this.skipSpaces();
        result += " ";
        continue;
      }
      result += character;
      this.position += 1;
    }
    if (nested) {
      throw UNSUPPORTED_EXPRESSION;
    }
    return result;
  }

  private nextScriptMarker(): "^" | "_" | undefined {
    let position = this.position;
    while (
      position < this.source.length &&
      /[ \t]/.test(this.source[position] ?? "")
    ) {
      position += 1;
    }
    const character = this.source[position];
    if (character !== "^" && character !== "_") {
      return undefined;
    }
    this.position = position + 1;
    return character;
  }

  private parseLimits(initial?: "^" | "_"): {
    lower?: string;
    upper?: string;
  } {
    let marker: "^" | "_" | undefined = initial ?? this.nextScriptMarker();
    let lower: string | undefined;
    let upper: string | undefined;
    while (marker !== undefined) {
      const value = this.parseArgument();
      if (marker === "_") {
        if (lower !== undefined) {
          throw UNSUPPORTED_EXPRESSION;
        }
        lower = value;
      } else {
        if (upper !== undefined) {
          throw UNSUPPORTED_EXPRESSION;
        }
        upper = value;
      }
      marker = this.nextScriptMarker();
    }
    return { lower, upper };
  }

  private parseScripts(initial: "^" | "_"): string {
    const { lower, upper } = this.parseLimits(initial);
    let result = "";
    if (lower !== undefined) {
      result += formatScript(lower, "sub");
    }
    if (upper !== undefined) {
      result += formatScript(upper, "sup");
    }
    return result;
  }

  private parseOperatorValue(
    operator: string,
    lowerStyle: "bracket" | "script",
    spaced: boolean,
  ): string {
    const { lower, upper } = this.parseLimits();
    let rendered = operator;
    if (lower !== undefined) {
      const value = lower.replaceAll(" ", "");
      rendered +=
        lowerStyle === "bracket" ? `[${value}]` : formatScript(value, "sub");
    }
    if (upper !== undefined) {
      rendered += formatScript(upper.replaceAll(" ", ""), "sup");
    }
    return spaced ? ` ${rendered} ` : rendered;
  }

  private parseArgument(): string {
    this.skipSpaces();
    if (this.position >= this.source.length) {
      throw UNSUPPORTED_EXPRESSION;
    }
    const character = this.source[this.position] ?? "";
    if (character === "{") {
      this.enter();
      this.position += 1;
      const value = this.parseSequence(true);
      this.leave();
      return value;
    }
    if (character === "\\") {
      return this.parseCommand();
    }
    if (character === "}") {
      throw UNSUPPORTED_EXPRESSION;
    }
    this.position += 1;
    return character;
  }

  private parseOptionalArgument(): string | undefined {
    let position = this.position;
    while (
      position < this.source.length &&
      /[ \t]/.test(this.source[position] ?? "")
    ) {
      position += 1;
    }
    if (this.source[position] !== "[") {
      return undefined;
    }
    const end = this.source.indexOf("]", position + 1);
    if (end < 0) {
      throw UNSUPPORTED_EXPRESSION;
    }
    const value = this.source.slice(position + 1, end);
    this.position = end + 1;
    return new LatexParser(value).render();
  }

  private parseCommand(): string {
    this.position += 1;
    if (this.position >= this.source.length) {
      throw UNSUPPORTED_EXPRESSION;
    }

    const first = this.source[this.position] ?? "";
    if (first === "\n" || first === "\r") {
      return this.parseLineBreak(first);
    }
    const command = this.readCommandName(first);
    const literal = this.parseLiteralCommand(command);
    if (literal !== undefined) {
      return literal;
    }
    if (LIMIT_OPERATORS.has(command)) {
      return this.parseOperatorValue(command, "bracket", true);
    }
    const symbol = SYMBOLS[command];
    if (symbol !== undefined) {
      return this.parseSymbol(command, symbol);
    }
    if (NAMED_OPERATORS.has(command)) {
      return this.parseNamedOperator(command);
    }
    const structure = this.parseStructureCommand(command);
    if (structure !== undefined) {
      return structure;
    }
    throw UNSUPPORTED_EXPRESSION;
  }

  private parseLineBreak(first: string): string {
    this.position += 1;
    if (first === "\r" && this.source[this.position] === "\n") {
      this.position += 1;
    }
    return " ";
  }

  private readCommandName(first: string): string {
    if (!/[A-Za-z]/.test(first)) {
      this.position += 1;
      return first;
    }
    const start = this.position;
    while (
      this.position < this.source.length &&
      /[A-Za-z]/.test(this.source[this.position] ?? "")
    ) {
      this.position += 1;
    }
    return this.source.slice(start, this.position);
  }

  /** Commands that print a fixed string and consume nothing else. */
  private parseLiteralCommand(command: string): string | undefined {
    if (command === "\\") {
      return "\n";
    }
    if (SPACING_COMMANDS.has(command)) {
      return " ";
    }
    if (NEGATIVE_SPACING_COMMANDS.has(command)) {
      return "";
    }
    if (FONT_SWITCH_COMMANDS.has(command)) {
      this.skipSpaces();
      return "";
    }
    if (IGNORED_COMMANDS.has(command)) {
      return "";
    }
    if (ESCAPED_CHARACTERS.has(command)) {
      return command;
    }
    if (command === "|") {
      return "\u2016";
    }
    if (command === "not") {
      return this.parseNegation();
    }
    return undefined;
  }

  private parseNegation(): string {
    const value = this.parseArgument().trim();
    const negated = NEGATED_SYMBOLS[value];
    if (negated !== undefined) {
      return ` ${negated} `;
    }
    const characters = Array.from(value);
    if (characters.length === 0) {
      throw UNSUPPORTED_EXPRESSION;
    }
    return ` ${characters[0]}\u0338${characters.slice(1).join("")} `;
  }

  private parseSymbol(command: string, symbol: string): string {
    if (DISPLAY_LIMIT_SYMBOLS.has(command)) {
      return this.parseOperatorValue(symbol, "script", false);
    }
    return command === "cdot" ||
      command === "times" ||
      RELATION_COMMANDS.has(command)
      ? ` ${symbol} `
      : symbol;
  }

  /** Commands that read arguments and build a value out of them. */
  private parseStructureCommand(command: string): string | undefined {
    if (SIZE_COMMANDS.has(command)) {
      return "";
    }
    if (command === "left" || command === "middle" || command === "right") {
      if (this.source[this.position] === ".") {
        this.position += 1;
      }
      return "";
    }
    if (command === "frac" || command === "dfrac" || command === "tfrac") {
      return formatFraction(this.parseArgument(), this.parseArgument());
    }
    if (command === "sqrt") {
      return this.parseRoot();
    }
    if (command === "boxed" || command === "fbox") {
      return `[${this.parseArgument().trim()}]`;
    }
    if (command === "binom" || command === "dbinom" || command === "tbinom") {
      return `(${this.parseArgument().trim()} choose ${this.parseArgument().trim()})`;
    }
    const accent = ACCENTS[command];
    if (accent !== undefined) {
      const value = this.parseArgument();
      return Array.from(value).length === 1
        ? `${value}${accent}`
        : `${command}(${value})`;
    }
    if (command === "mathbb") {
      return this.parseBlackboard();
    }
    if (command === "operatorname") {
      if (this.source[this.position] === "*") {
        this.position += 1;
      }
      return this.parseNamedOperator(this.parseArgument().trim());
    }
    if (command === "mod" || command === "bmod") {
      return " mod ";
    }
    if (command === "pmod" || command === "pod") {
      const value = this.parseArgument().trim();
      return command === "pmod" ? ` (mod ${value})` : ` (${value})`;
    }
    if (command === "overset" || command === "stackrel") {
      return this.parseOverlay("sup");
    }
    if (command === "underset") {
      return this.parseOverlay("sub");
    }
    if (PLAIN_WRAPPERS.has(command)) {
      return this.parseWrapper(command);
    }
    return undefined;
  }

  private parseRoot(): string {
    const degree = this.parseOptionalArgument()?.trim();
    const value = this.parseArgument();
    if (degree === undefined || degree === "" || degree === "2") {
      return formatRoot(value);
    }
    if (degree === "3") {
      return formatRoot(value, "\u221b");
    }
    if (degree === "4") {
      return formatRoot(value, "\u221c");
    }
    return `${formatScript(degree, "sup")}${formatRoot(value)}`;
  }

  private parseBlackboard(): string {
    return Array.from(
      this.parseArgument().trim(),
      (character) => BLACKBOARD[character] ?? character,
    ).join("");
  }

  private parseOverlay(kind: "sub" | "sup"): string {
    const script = this.parseArgument();
    const value = this.parseArgument().trim();
    return `${value}${formatScript(script, kind)}`;
  }

  private parseWrapper(command: string): string {
    const value = this.parseArgument();
    return command.startsWith("text") || command === "mbox"
      ? value
      : value.trim();
  }

  private parseNamedOperator(name: string): string {
    const { lower, upper } = this.parseLimits();
    let body = name;
    if (lower !== undefined) {
      body += formatScript(lower.replaceAll(" ", ""), "sub");
    }
    if (upper !== undefined) {
      body += formatScript(upper.replaceAll(" ", ""), "sup");
    }
    return `${NAMED_OPERATOR_START}${body}${NAMED_OPERATOR_END}`;
  }
}

/**
 * Renders one LaTeX expression (the part between the delimiters) as Unicode
 * text, or returns undefined when the expression uses anything outside the
 * documented subset or is malformed.
 */
export function renderLatex(source: string): string | undefined {
  if (source.trim() === "" || source.length > MAX_EXPRESSION_LENGTH) {
    return undefined;
  }
  let rendered: string;
  try {
    rendered = new LatexParser(source).render();
  } catch (error) {
    if (error === UNSUPPORTED_EXPRESSION) {
      return undefined;
    }
    throw error;
  }
  const normalized = normalizeOutput(rendered);
  return normalized === "" ? undefined : normalized;
}
