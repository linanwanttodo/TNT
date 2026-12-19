import * as vm from "node:vm";

import type { WorkflowMeta } from "./types";

/**
 * Script sandbox: meta extraction, static escape scan, and execution in a
 * Node `vm` context.
 *
 * Isolation notes:
 * - The context gets fresh intrinsics and no host globals: no `process`,
 *   `require`, `console`, timers, `fetch`, fs or network.
 * - `codeGeneration.strings` is disabled, so `eval` / `Function` cannot
 *   compile code inside the context either.
 * - Injected globals are defined by a bootstrap script *inside* the
 *   context and capture the host bridge in a closure. Results crossing
 *   back into the script are JSON-cloned with context intrinsics, so the
 *   script never holds a host-realm object whose `constructor` chain
 *   could reach the host `Function`.
 * - A static scan additionally rejects obvious escape attempts up front
 *   (require / process / import / eval / Function / globalThis /
 *   `.constructor` / timers / …) with a clear error instead of a bare
 *   ReferenceError. This is defence in depth, not the boundary itself;
 *   the vm context plus realm hygiene above is the boundary. Scripts are
 *   still host-generated code and should go through the confirm gate.
 */

export interface WorkflowSandboxBridge {
  agent: (prompt: unknown, opts: unknown) => Promise<unknown>;
  parallel: (thunks: unknown) => Promise<unknown>;
  pipeline: (items: unknown, stages: unknown[]) => Promise<unknown>;
  phase: (title: unknown) => void;
  log: (message: unknown) => void;
  /** JSON-encoded `args`, parsed inside the context; undefined = no args. */
  argsJson: string | undefined;
  budget: {
    totalUsd: number | undefined;
    totalTokens: number | undefined;
    spentUsd: () => number;
    spentTokens: () => number;
    remainingUsd: () => number | undefined;
  };
}

/* ------------------------------------------------------------------ */
/* Meta extraction                                                     */
/* ------------------------------------------------------------------ */

const META_DECLARATION =
  /export\s+const\s+meta\s*(?::\s*[\w<>\[\],\s|&.?]+?)?=\s*/;

/** Scan a balanced `{...}` starting at `start` (which must be `{`). */
function scanBalancedObject(
  source: string,
  start: number,
): { text: string; end: number } | undefined {
  let depth = 0;
  let i = start;
  while (i < source.length) {
    const ch = source[i];
    const next = source[i + 1];
    if (ch === "/" && next === "/") {
      const nl = source.indexOf("\n", i);
      i = nl === -1 ? source.length : nl;
      continue;
    }
    if (ch === "/" && next === "*") {
      const close = source.indexOf("*/", i + 2);
      if (close === -1) {
        return undefined;
      }
      i = close + 2;
      continue;
    }
    if (ch === '"' || ch === "'" || ch === "`") {
      i = skipString(source, i);
      if (i === -1) {
        return undefined;
      }
      continue;
    }
    if (ch === "{") {
      depth++;
    } else if (ch === "}") {
      depth--;
      if (depth === 0) {
        return { text: source.slice(start, i + 1), end: i + 1 };
      }
    }
    i++;
  }
  return undefined;
}

/** Index just past the string starting at `start`, or -1 if unterminated. */
function skipString(source: string, start: number): number {
  const quote = source[start];
  let i = start + 1;
  while (i < source.length) {
    const ch = source[i];
    if (ch === "\\") {
      i += 2;
      continue;
    }
    if (quote === "`" && ch === "$" && source[i + 1] === "{") {
      // Template interpolation: skip the balanced expression.
      let depth = 1;
      i += 2;
      while (i < source.length && depth > 0) {
        const c = source[i];
        if (c === '"' || c === "'" || c === "`") {
          const after = skipString(source, i);
          if (after === -1) {
            return -1;
          }
          i = after;
          continue;
        }
        if (c === "{") {
          depth++;
        } else if (c === "}") {
          depth--;
        }
        i++;
      }
      continue;
    }
    if (ch === quote) {
      return i + 1;
    }
    if (quote !== "`" && ch === "\n") {
      return -1;
    }
    i++;
  }
  return -1;
}

interface MetaStatement {
  /** The object literal source, e.g. `{ name: "x" }`. */
  literal: string;
  /** Span of the whole `export const meta = {...};` statement. */
  start: number;
  end: number;
}

function findMetaStatement(script: string): MetaStatement | undefined {
  const match = META_DECLARATION.exec(script);
  if (!match) {
    return undefined;
  }
  const objectStart = match.index + match[0].length;
  if (script[objectStart] !== "{") {
    return undefined;
  }
  const balanced = scanBalancedObject(script, objectStart);
  if (!balanced) {
    return undefined;
  }
  let end = balanced.end;
  // Swallow one trailing semicolon (and horizontal whitespace before it).
  let probe = end;
  while (script[probe] === " " || script[probe] === "\t") {
    probe++;
  }
  if (script[probe] === ";") {
    end = probe + 1;
  }
  return { literal: balanced.text, start: match.index, end };
}

/* Safe literal parser: only JSON-like literals, nothing executable. */

class LiteralParser {
  private pos = 0;

  constructor(private readonly source: string) {}

  parse(): unknown {
    const value = this.parseValue();
    this.skipTrivia();
    if (this.pos !== this.source.length) {
      throw new Error("trailing content after literal");
    }
    return value;
  }

  private skipTrivia(): void {
    for (;;) {
      const ch = this.source[this.pos];
      if (ch === " " || ch === "\t" || ch === "\n" || ch === "\r") {
        this.pos++;
      } else if (ch === "/" && this.source[this.pos + 1] === "/") {
        const nl = this.source.indexOf("\n", this.pos);
        this.pos = nl === -1 ? this.source.length : nl;
      } else if (ch === "/" && this.source[this.pos + 1] === "*") {
        const close = this.source.indexOf("*/", this.pos + 2);
        if (close === -1) {
          throw new Error("unterminated comment");
        }
        this.pos = close + 2;
      } else {
        return;
      }
    }
  }

  private expect(ch: string): void {
    this.skipTrivia();
    if (this.source[this.pos] !== ch) {
      throw new Error(`expected "${ch}" at ${this.pos}`);
    }
    this.pos++;
  }

  private parseValue(): unknown {
    this.skipTrivia();
    const ch = this.source[this.pos];
    if (ch === "{") {
      return this.parseObject();
    }
    if (ch === "[") {
      return this.parseArray();
    }
    if (ch === '"' || ch === "'" || ch === "`") {
      return this.parseString();
    }
    if (ch === "-" || ch === "." || (ch >= "0" && ch <= "9")) {
      return this.parseNumber();
    }
    for (const [word, value] of [
      ["true", true],
      ["false", false],
      ["null", null],
      ["undefined", undefined],
    ] as const) {
      if (this.source.startsWith(word, this.pos)) {
        const after = this.source[this.pos + word.length];
        if (after === undefined || !/[\w$]/.test(after)) {
          this.pos += word.length;
          return value;
        }
      }
    }
    throw new Error(`non-literal value at ${this.pos}`);
  }

  private parseObject(): Record<string, unknown> {
    this.expect("{");
    const out: Record<string, unknown> = {};
    this.skipTrivia();
    if (this.source[this.pos] === "}") {
      this.pos++;
      return out;
    }
    for (;;) {
      this.skipTrivia();
      const ch = this.source[this.pos];
      let key: string;
      if (ch === '"' || ch === "'" || ch === "`") {
        key = this.parseString();
      } else {
        const ident = /^[A-Za-z_$][\w$]*/.exec(
          this.source.slice(this.pos),
        );
        if (!ident) {
          throw new Error(`invalid object key at ${this.pos}`);
        }
        key = ident[0];
        this.pos += key.length;
      }
      this.expect(":");
      out[key] = this.parseValue();
      this.skipTrivia();
      if (this.source[this.pos] === ",") {
        this.pos++;
        this.skipTrivia();
        if (this.source[this.pos] === "}") {
          this.pos++;
          return out;
        }
        continue;
      }
      this.expect("}");
      return out;
    }
  }

  private parseArray(): unknown[] {
    this.expect("[");
    const out: unknown[] = [];
    this.skipTrivia();
    if (this.source[this.pos] === "]") {
      this.pos++;
      return out;
    }
    for (;;) {
      out.push(this.parseValue());
      this.skipTrivia();
      if (this.source[this.pos] === ",") {
        this.pos++;
        this.skipTrivia();
        if (this.source[this.pos] === "]") {
          this.pos++;
          return out;
        }
        continue;
      }
      this.expect("]");
      return out;
    }
  }

  private parseString(): string {
    const start = this.pos;
    const end = skipString(this.source, start);
    if (end === -1) {
      throw new Error("unterminated string");
    }
    const raw = this.source.slice(start, end);
    this.pos = end;
    const quote = raw[0];
    const body = raw.slice(1, -1);
    if (quote === "`" && body.includes("${")) {
      throw new Error("template interpolation is not a literal");
    }
    if (quote === '"') {
      return JSON.parse(raw) as string;
    }
    return body.replace(/\\(.)/g, (_m, esc: string) => {
      switch (esc) {
        case "n":
          return "\n";
        case "t":
          return "\t";
        case "r":
          return "\r";
        default:
          return esc;
      }
    });
  }

  private parseNumber(): number {
    const match = /^-?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?/.exec(
      this.source.slice(this.pos),
    );
    if (!match) {
      throw new Error(`invalid number at ${this.pos}`);
    }
    this.pos += match[0].length;
    return Number(match[0]);
  }
}

function toWorkflowMeta(value: unknown): WorkflowMeta | undefined {
  if (typeof value !== "object" || value === null || Array.isArray(value)) {
    return undefined;
  }
  const record = value as Record<string, unknown>;
  if (typeof record.name !== "string" || record.name.length === 0) {
    return undefined;
  }
  const meta: WorkflowMeta = { name: record.name };
  if (record.description !== undefined) {
    if (typeof record.description !== "string") {
      return undefined;
    }
    meta.description = record.description;
  }
  if (record.phases !== undefined) {
    if (
      !Array.isArray(record.phases) ||
      !record.phases.every((p) => typeof p === "string")
    ) {
      return undefined;
    }
    meta.phases = [...record.phases];
  }
  return meta;
}

/**
 * Parse `export const meta = {...}` from a workflow script. The literal is
 * evaluated by a safe literal parser (objects / arrays / strings / numbers /
 * booleans / null only — no identifiers, calls or interpolation). Returns
 * undefined when absent or not a valid literal meta.
 */
export function parseWorkflowMeta(
  script: string,
): WorkflowMeta | undefined {
  try {
    const statement = findMetaStatement(script);
    if (!statement) {
      return undefined;
    }
    return toWorkflowMeta(new LiteralParser(statement.literal).parse());
  } catch {
    return undefined;
  }
}

/** Remove the `export const meta = {...};` statement so the body can run. */
export function stripWorkflowMeta(script: string): string {
  const statement = findMetaStatement(script);
  if (!statement) {
    return script;
  }
  return script.slice(0, statement.start) + script.slice(statement.end);
}

/* ------------------------------------------------------------------ */
/* Static escape scan                                                  */
/* ------------------------------------------------------------------ */

/**
 * Blank out string / template-literal text / comment / regex contents so
 * identifier scanning does not false-positive on prose, while keeping
 * template interpolations (real code) visible.
 */
function blankNonCode(source: string): string {
  const out = source.split("");
  const blank = (from: number, to: number) => {
    for (let i = from; i < to && i < out.length; i++) {
      if (out[i] !== "\n") {
        out[i] = " ";
      }
    }
  };

  let i = 0;
  // Last significant code character, for the regex-vs-divide heuristic.
  let lastSignificant = "";
  while (i < source.length) {
    const ch = source[i];
    const next = source[i + 1];
    if (ch === "/" && next === "/") {
      const nl = source.indexOf("\n", i);
      const end = nl === -1 ? source.length : nl;
      blank(i, end);
      i = end;
      continue;
    }
    if (ch === "/" && next === "*") {
      const close = source.indexOf("*/", i + 2);
      const end = close === -1 ? source.length : close + 2;
      blank(i, end);
      i = end;
      continue;
    }
    if (ch === '"' || ch === "'") {
      const end = skipString(source, i);
      const stop = end === -1 ? source.length : end;
      blank(i, stop);
      i = stop;
      lastSignificant = '"';
      continue;
    }
    if (ch === "`") {
      // Blank literal segments, keep ${...} code.
      let j = i + 1;
      let segmentStart = i;
      while (j < source.length) {
        if (source[j] === "\\") {
          j += 2;
          continue;
        }
        if (source[j] === "$" && source[j + 1] === "{") {
          blank(segmentStart, j);
          // Find the matching close brace, honouring nested strings.
          let depth = 1;
          let k = j + 2;
          while (k < source.length && depth > 0) {
            const c = source[k];
            if (c === '"' || c === "'" || c === "`") {
              const after = skipString(source, k);
              k = after === -1 ? source.length : after;
              continue;
            }
            if (c === "{") {
              depth++;
            } else if (c === "}") {
              depth--;
            }
            k++;
          }
          // Recursively blank non-code inside the interpolation.
          const inner = blankNonCode(source.slice(j + 2, k - 1));
          for (let m = 0; m < inner.length; m++) {
            out[j + 2 + m] = inner[m];
          }
          j = k;
          segmentStart = k;
          continue;
        }
        if (source[j] === "`") {
          j++;
          break;
        }
        j++;
      }
      blank(segmentStart, j);
      i = j;
      lastSignificant = '"';
      continue;
    }
    if (
      ch === "/" &&
      (lastSignificant === "" || "(,=:[!&|?{};+-*%<>^~".includes(lastSignificant))
    ) {
      // Likely a regex literal: blank through the closing slash + flags.
      let j = i + 1;
      let inClass = false;
      while (j < source.length) {
        const c = source[j];
        if (c === "\\") {
          j += 2;
          continue;
        }
        if (c === "[") {
          inClass = true;
        } else if (c === "]") {
          inClass = false;
        } else if (c === "/" && !inClass) {
          j++;
          break;
        } else if (c === "\n") {
          break;
        }
        j++;
      }
      while (j < source.length && /[a-z]/i.test(source[j])) {
        j++;
      }
      blank(i, j);
      i = j;
      lastSignificant = '"';
      continue;
    }
    if (!/\s/.test(ch)) {
      lastSignificant = ch;
    }
    i++;
  }
  return out.join("");
}

const FORBIDDEN_IDENTIFIERS = [
  "require",
  "process",
  "eval",
  "Function",
  "globalThis",
  "Buffer",
  "__dirname",
  "__filename",
  "setTimeout",
  "setInterval",
  "setImmediate",
  "importScripts",
];

/**
 * Scan a script body (meta already stripped) for obvious sandbox escapes.
 * Returns an error message when rejected, undefined when clean.
 */
export function scanWorkflowScript(scriptBody: string): string | undefined {
  // Bracket-string access to constructor/__proto__ hides in string
  // contents, so check the raw source for those two specifically.
  if (/\[\s*(['"`])(?:constructor|__proto__)\1\s*\]/.test(scriptBody)) {
    return 'forbidden property access "constructor"/"__proto__"';
  }
  const code = blankNonCode(scriptBody);
  if (/(?<![\w$.])import\s*\(/.test(code)) {
    return "dynamic import() is not available in workflow scripts";
  }
  if (/(?<![\w$.])import\s+[\w*{]/.test(code)) {
    return "import statements are not available in workflow scripts";
  }
  if (/(?<![\w$.])export\b/.test(code)) {
    return "export statements are not available in workflow scripts (only export const meta)";
  }
  if (/\.\s*constructor\b/.test(code) || /\.\s*__proto__\b/.test(code)) {
    return 'forbidden property access "constructor"/"__proto__"';
  }
  for (const identifier of FORBIDDEN_IDENTIFIERS) {
    if (new RegExp(`(?<![\\w$.])${identifier}\\b`).test(code)) {
      return `forbidden identifier "${identifier}" in workflow script`;
    }
  }
  return undefined;
}

/* ------------------------------------------------------------------ */
/* Execution                                                           */
/* ------------------------------------------------------------------ */

const BOOTSTRAP = `
"use strict";
(() => {
  const host = globalThis.__workflowHost;
  delete globalThis.__workflowHost;
  // Node injects a host console into vm contexts; scripts get log()
  // instead. Atomics/SharedArrayBuffer could block the host thread,
  // WebAssembly is disabled but removed for good measure.
  delete globalThis.console;
  delete globalThis.Atomics;
  delete globalThis.SharedArrayBuffer;
  delete globalThis.WebAssembly;
  const clone = (value) =>
    value === undefined ? undefined : JSON.parse(JSON.stringify(value));
  const rethrow = (error) => {
    const wrapped = new Error(
      error && error.message ? String(error.message) : String(error),
    );
    if (error && error.name) {
      wrapped.name = String(error.name);
    }
    throw wrapped;
  };
  globalThis.agent = async (prompt, opts) => {
    try {
      return clone(await host.agent(prompt, opts));
    } catch (error) {
      rethrow(error);
    }
  };
  globalThis.parallel = async (thunks) => {
    try {
      return clone(await host.parallel(thunks));
    } catch (error) {
      rethrow(error);
    }
  };
  globalThis.pipeline = async (items, ...stages) => {
    try {
      return clone(await host.pipeline(items, stages));
    } catch (error) {
      rethrow(error);
    }
  };
  globalThis.phase = (title) => {
    try {
      host.phase(title);
    } catch (error) {
      rethrow(error);
    }
  };
  globalThis.log = (message) => {
    try {
      host.log(message);
    } catch (error) {
      rethrow(error);
    }
  };
  globalThis.args =
    host.argsJson === undefined ? undefined : JSON.parse(host.argsJson);
  globalThis.budget = Object.freeze({
    totalUsd: host.budget.totalUsd,
    totalTokens: host.budget.totalTokens,
    spentUsd: () => host.budget.spentUsd(),
    spentTokens: () => host.budget.spentTokens(),
    remainingUsd: () => host.budget.remainingUsd(),
  });
})();
`;

/**
 * Run a script body (async function body, meta already stripped) in a fresh
 * vm context with only the workflow globals injected. Resolves with the
 * script's return value (context-realm; caller validates/clones).
 */
export async function executeWorkflowScript(
  scriptBody: string,
  bridge: WorkflowSandboxBridge,
): Promise<unknown> {
  const sandbox: Record<string, unknown> = Object.create(null);
  const context = vm.createContext(sandbox, {
    name: "tnt-workflow",
    codeGeneration: { strings: false, wasm: false },
  });
  sandbox.__workflowHost = bridge;
  new vm.Script(BOOTSTRAP, { filename: "workflow-bootstrap.js" }).runInContext(
    context,
  );
  // The bootstrap captured the bridge in a closure and deleted the global;
  // make sure nothing host-realm remains reachable from the sandbox object.
  delete sandbox.__workflowHost;

  const wrapped = `(async () => {\n${scriptBody}\n})()`;
  const compiled = new vm.Script(wrapped, { filename: "workflow.js" });
  // The vm timeout bounds only the initial synchronous segment (a sync
  // infinite loop before the first await); async work is bounded by the
  // host dispatch and cancellation.
  const result = compiled.runInContext(context, { timeout: 30_000 });
  return await (result as Promise<unknown>);
}
