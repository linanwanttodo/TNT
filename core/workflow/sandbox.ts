import { Worker } from "node:worker_threads";

import type { WorkflowMeta } from "./types";

/**
 * Script sandbox: meta extraction, static escape scan, and execution in a
 * Node `vm` context inside a dedicated `worker_threads` worker.
 *
 * Why a worker: a `vm` timeout only bounds the first synchronous segment.
 * `await agent(); while (true) {}` used to freeze the host process (CLI /
 * extension host) forever, with cancellation unable to run. The script now
 * executes on its own thread; the host only exchanges JSON strings with it
 * over `postMessage`, so a synchronous infinite loop (or a getter/Proxy
 * trap) can only stall the worker. A heartbeat watchdog hard-terminates
 * the worker when its event loop stops turning for `syncTimeoutMs`
 * (default 30s, matching the old vm timeout), an optional wall-clock cap
 * terminates it regardless of heartbeats, and aborting the run signal
 * terminates it immediately. The worker gets an empty environment and a
 * memory cap, so even a sandbox escape does not inherit host secrets.
 *
 * Isolation notes:
 * - The context gets fresh intrinsics and no host globals: no `process`,
 *   `require`, `console`, timers, `fetch`, fs or network.
 * - `codeGeneration.strings` is disabled, so `eval` / `Function` cannot
 *   compile code inside the context either.
 * - Injected globals are defined by a bootstrap script *inside* the
 *   context and capture the worker-side bridge in a closure. Everything
 *   crossing between script and host is a JSON string produced inside the
 *   worker (depth/size limited), so the script never holds a host-realm
 *   object whose `constructor` chain could reach the host `Function`, and
 *   the host never traverses script objects (getter/Proxy traps stay in
 *   the worker, where the watchdog can kill them).
 * - `parallel` / `pipeline` are implemented in the bootstrap: their
 *   thunks/stages are script functions and cannot cross threads. Their
 *   semantics (null + log on item failure, cancellation rethrows) match
 *   the previous host implementation; concurrency/budget enforcement
 *   stays host-side in the `agent()` dispatch path.
 * - A static scan additionally rejects obvious escape attempts up front
 *   (require / process / import / eval / Function / globalThis /
 *   `.constructor` / timers / …) with a clear error instead of a bare
 *   ReferenceError. This is defence in depth, not the boundary itself;
 *   the vm context plus realm hygiene above is the boundary. Scripts are
 *   still host-generated code and should go through the confirm gate.
 */

export interface WorkflowSandboxBridge {
  /** Prompt/opts arrive already JSON-parsed on the host; the return value
   * is JSON-encoded by the sandbox before crossing back to the worker. */
  agent: (prompt: string, opts: unknown) => Promise<unknown>;
  phase: (title: string) => void;
  log: (message: string) => void;
  /** JSON-encoded `args`, parsed inside the context; undefined = no args. */
  argsJson: string | undefined;
  budget: {
    totalUsd: number | undefined;
    totalTokens: number | undefined;
    /** Read after every agent RPC settles and pushed to the worker before
     * the RPC reply, so `budget.spentUsd()` is current after each await. */
    spentUsd: () => number;
    spentTokens: () => number;
  };
}

export interface ExecuteWorkflowScriptOptions {
  /** Aborting terminates the worker immediately (dead loops included). */
  signal?: AbortSignal;
  /**
   * Max wall-clock time the script may block its thread without the
   * worker event loop turning (synchronous loop / microtask starvation)
   * before the worker is hard-terminated. Default 30_000. Legitimate
   * `await agent()` waits do not count: the heartbeat keeps flowing.
   */
  syncTimeoutMs?: number;
  /** Optional overall wall-clock cap for the script, heartbeats or not. */
  wallTimeoutMs?: number;
}

/** The script was hard-terminated for exceeding a timeout. */
export class WorkflowScriptTimeoutError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "WorkflowScriptTimeoutError";
  }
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
        const ident = /^[A-Za-z_$][\w$]*/.exec(this.source.slice(this.pos));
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
export function parseWorkflowMeta(script: string): WorkflowMeta | undefined {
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
 * Blank a template literal's text while keeping `${...}` interpolations
 * (real code) visible. Returns the index just past the literal.
 */
function blankTemplateLiteral(
  source: string,
  out: string[],
  start: number,
  blank: (from: number, to: number) => void,
): number {
  let j = start + 1;
  let segmentStart = start;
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
  return j;
}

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
      i = blankTemplateLiteral(source, out, i, blank);
      lastSignificant = '"';
      continue;
    }
    if (
      ch === "/" &&
      (lastSignificant === "" ||
        "(,=:[!&|?{};+-*%<>^~".includes(lastSignificant))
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
/* Execution (worker thread)                                           */
/* ------------------------------------------------------------------ */

const DEFAULT_SYNC_TIMEOUT_MS = 30_000;
const MAX_AGENT_OPTS_JSON_CHARS = 1_000_000;
const MAX_AGENT_RESULT_JSON_CHARS = 16_000_000;
const MAX_SCRIPT_RESULT_JSON_CHARS = 16_000_000;
const MAX_LOG_MESSAGE_CHARS = 4_000;
const MAX_PHASE_TITLE_CHARS = 200;

/**
 * Bootstrap evaluated inside the vm context (in the worker). It defines
 * the script globals and captures the worker-side bridge in a closure.
 * All values crossing to the host are validated/serialized here, inside
 * the worker, so getter/Proxy traps in script objects can only stall the
 * worker thread (where the host watchdog terminates it), never the host.
 */
const BOOTSTRAP = `
"use strict";
(() => {
  const host = globalThis.__workflowHost;
  delete globalThis.__workflowHost;
  // Node injects a host console into vm contexts; scripts get log()
  // instead. Atomics/SharedArrayBuffer could block the worker thread
  // (the watchdog would kill it, but remove them anyway), WebAssembly is
  // disabled but removed for good measure.
  delete globalThis.console;
  delete globalThis.Atomics;
  delete globalThis.SharedArrayBuffer;
  delete globalThis.WebAssembly;

  const MAX_DEPTH = 32;
  const MAX_OPTS_CHARS = ${MAX_AGENT_OPTS_JSON_CHARS};
  const MAX_LOG_CHARS = ${MAX_LOG_MESSAGE_CHARS};
  const MAX_PHASE_CHARS = ${MAX_PHASE_TITLE_CHARS};
  const MAX_LOGS = 1000;
  const MAX_PHASES = 1000;

  // JSON.stringify with a depth cap. Shared (non-circular) references are
  // allowed; true cycles throw, as JSON.stringify would.
  const stringifyLimited = (value) => {
    const ancestors = [];
    return JSON.stringify(value, function (key, val) {
      while (ancestors.length > 0 && ancestors[ancestors.length - 1] !== this) {
        ancestors.pop();
      }
      if (val !== null && typeof val === "object") {
        if (ancestors.includes(val)) {
          throw new TypeError("circular structure is not JSON-serializable");
        }
        ancestors.push(val);
        if (ancestors.length > MAX_DEPTH) {
          throw new TypeError(
            "value nested deeper than " + MAX_DEPTH + " levels is not allowed",
          );
        }
      }
      return val;
    });
  };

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
    if (typeof prompt !== "string") {
      throw new TypeError("agent(prompt, opts): prompt must be a string");
    }
    let optsJson;
    if (opts !== undefined && opts !== null) {
      if (typeof opts !== "object" || Array.isArray(opts)) {
        throw new TypeError("agent(prompt, opts): opts must be an object");
      }
      // Validate known fields before JSON encoding drops non-JSON values
      // (functions etc.) silently; the host re-validates the parsed copy.
      for (const field of ["agentType", "model", "label", "phase", "isolation"]) {
        if (opts[field] !== undefined && typeof opts[field] !== "string") {
          throw new TypeError("agent opts." + field + " must be a string");
        }
      }
      if (opts.retries !== undefined && typeof opts.retries !== "number") {
        throw new TypeError("agent opts.retries must be a number");
      }
      try {
        optsJson = stringifyLimited(opts);
      } catch (error) {
        throw new TypeError(
          "agent opts must be JSON-serializable: " +
            (error && error.message ? error.message : String(error)),
        );
      }
      if (optsJson === undefined || optsJson.length > MAX_OPTS_CHARS) {
        throw new TypeError(
          "agent opts must be JSON-serializable and under " +
            MAX_OPTS_CHARS +
            " characters",
        );
      }
    }
    try {
      const json = await host.agent(prompt, optsJson);
      return json === undefined ? undefined : JSON.parse(json);
    } catch (error) {
      rethrow(error);
    }
  };

  // parallel/pipeline live here because thunks/stages are script
  // functions and cannot cross to the host thread. Item failures yield
  // null (and a log line); cancellation rethrows so a cancelled run
  // cannot be mistaken for a batch of nulls.
  const isCancellation = (error) =>
    host.isCancelled() || (error && error.name === "AbortError");

  globalThis.parallel = async (thunks) => {
    if (!Array.isArray(thunks)) {
      throw new TypeError("parallel(thunks): thunks must be an array");
    }
    for (const thunk of thunks) {
      if (typeof thunk !== "function") {
        throw new TypeError("parallel(thunks): every item must be a function");
      }
    }
    return Promise.all(
      thunks.map(async (thunk, index) => {
        try {
          return await thunk();
        } catch (error) {
          if (isCancellation(error)) {
            throw error;
          }
          globalThis.log(
            "parallel item " +
              index +
              " failed: " +
              (error && error.message ? error.message : String(error)),
          );
          return null;
        }
      }),
    );
  };

  globalThis.pipeline = async (items, ...stages) => {
    if (!Array.isArray(items)) {
      throw new TypeError("pipeline(items, ...stages): items must be an array");
    }
    for (const stage of stages) {
      if (typeof stage !== "function") {
        throw new TypeError(
          "pipeline(items, ...stages): every stage must be a function",
        );
      }
    }
    // No barrier: each item flows through the stages independently;
    // the host agent semaphore is the only concurrency bound.
    return Promise.all(
      items.map(async (item, index) => {
        let prev = item;
        for (const stage of stages) {
          try {
            prev = await stage(prev, item, index);
          } catch (error) {
            if (isCancellation(error)) {
              throw error;
            }
            globalThis.log(
              "pipeline item " +
                index +
                " failed: " +
                (error && error.message ? error.message : String(error)),
            );
            return null;
          }
        }
        return prev;
      }),
    );
  };

  let phaseCount = 0;
  globalThis.phase = (title) => {
    if (typeof title !== "string") {
      throw new TypeError("phase(title): title must be a string");
    }
    if (phaseCount >= MAX_PHASES) {
      return;
    }
    phaseCount++;
    host.phase(title.slice(0, MAX_PHASE_CHARS));
  };

  let logCount = 0;
  globalThis.log = (message) => {
    if (logCount > MAX_LOGS) {
      return;
    }
    logCount++;
    if (logCount > MAX_LOGS) {
      host.log("[workflow logs truncated at " + MAX_LOGS + " entries]");
      return;
    }
    let text;
    if (typeof message === "string") {
      text = message;
    } else {
      try {
        text = stringifyLimited(message);
        if (text === undefined) {
          text = String(message);
        }
      } catch {
        text = "[unserializable log message]";
      }
    }
    host.log(text.slice(0, MAX_LOG_CHARS));
  };

  globalThis.args =
    host.argsJson === undefined ? undefined : JSON.parse(host.argsJson);
  globalThis.budget = Object.freeze({
    totalUsd: host.budget.totalUsd,
    totalTokens: host.budget.totalTokens,
    spentUsd: () => host.budget.spentUsd(),
    spentTokens: () => host.budget.spentTokens(),
    remainingUsd: () =>
      host.budget.totalUsd === undefined
        ? undefined
        : host.budget.totalUsd - host.budget.spentUsd(),
  });
})();
`;

/**
 * Worker entry point, evaluated with `new Worker(source, { eval: true })`
 * so it works identically from source, tsc output and bundled hosts
 * (CLI/VS Code) with no sibling file to ship. It must stay self-contained
 * CommonJS: no imports beyond node builtins, no template literals.
 */
const WORKER_SOURCE = `
"use strict";
const { parentPort, workerData } = require("node:worker_threads");
const vm = require("node:vm");

// A floating rejected promise in the script must not kill the worker
// (and previously could crash the host); the script's own awaited
// failures still propagate through the main promise below.
process.on("unhandledRejection", () => {});

let cancelled = false;
let spentUsd = 0;
let spentTokens = 0;
let nextId = 1;
const pending = new Map();

parentPort.on("message", (msg) => {
  if (!msg || typeof msg !== "object") return;
  if (msg.type === "agent-result") {
    const entry = pending.get(msg.id);
    if (!entry) return;
    pending.delete(msg.id);
    if (msg.ok) {
      entry.resolve(msg.json);
    } else {
      const error = new Error(msg.message || "agent dispatch failed");
      error.name = msg.name || "Error";
      entry.reject(error);
    }
  } else if (msg.type === "budget") {
    spentUsd = msg.spentUsd;
    spentTokens = msg.spentTokens;
  } else if (msg.type === "cancelled") {
    cancelled = true;
  }
});

setInterval(() => {
  parentPort.postMessage({ type: "heartbeat" });
}, workerData.heartbeatMs);

const bridge = {
  agent: (prompt, optsJson) =>
    new Promise((resolve, reject) => {
      const id = nextId++;
      pending.set(id, { resolve, reject });
      parentPort.postMessage({ type: "agent", id, prompt, optsJson });
    }),
  phase: (title) => parentPort.postMessage({ type: "phase", title }),
  log: (message) => parentPort.postMessage({ type: "log", message }),
  isCancelled: () => cancelled,
  argsJson: workerData.argsJson,
  budget: {
    totalUsd: workerData.budgetTotalUsd,
    totalTokens: workerData.budgetTotalTokens,
    spentUsd: () => spentUsd,
    spentTokens: () => spentTokens,
  },
};

// The script result must survive JSON round-trip. Validation runs here,
// in the worker, with depth/node caps, so getter/Proxy traps in the
// returned object can only stall this thread (watchdog-terminated).
function findUnserializable(value, path, seen, depth, state) {
  if (value === undefined || value === null) return undefined;
  const kind = typeof value;
  if (kind === "string" || kind === "boolean") return undefined;
  if (kind === "number") {
    return Number.isFinite(value)
      ? undefined
      : path + ": non-finite number is not JSON-serializable";
  }
  if (kind !== "object") {
    return path + ": " + kind + " is not JSON-serializable";
  }
  if (depth > 100) return path + ": nested deeper than 100 levels";
  state.nodes++;
  if (state.nodes > 100000) return path + ": more than 100000 nodes";
  if (seen.has(value)) {
    return path + ": circular reference is not JSON-serializable";
  }
  seen.add(value);
  try {
    if (Array.isArray(value)) {
      for (let i = 0; i < value.length; i++) {
        const problem = findUnserializable(
          value[i], path + "[" + i + "]", seen, depth + 1, state,
        );
        if (problem) return problem;
      }
      return undefined;
    }
    const proto = Object.getPrototypeOf(value);
    const isPlain =
      proto === null ||
      (typeof proto === "object" &&
        proto !== null &&
        Object.getPrototypeOf(proto) === null);
    if (!isPlain) return path + ": only plain objects are JSON-serializable";
    const entries = Object.entries(value);
    for (let i = 0; i < entries.length; i++) {
      const problem = findUnserializable(
        entries[i][1], path + "." + entries[i][0], seen, depth + 1, state,
      );
      if (problem) return problem;
    }
    return undefined;
  } finally {
    seen.delete(value);
  }
}

(async () => {
  try {
    const sandbox = Object.create(null);
    const context = vm.createContext(sandbox, {
      name: "tnt-workflow",
      codeGeneration: { strings: false, wasm: false },
    });
    sandbox.__workflowHost = bridge;
    new vm.Script(workerData.bootstrap, {
      filename: "workflow-bootstrap.js",
    }).runInContext(context);
    delete sandbox.__workflowHost;

    const wrapped = "(async () => {\\n" + workerData.scriptBody + "\\n})()";
    const compiled = new vm.Script(wrapped, { filename: "workflow.js" });
    // The vm timeout bounds the first synchronous segment inside the
    // worker; later segments are bounded by the host heartbeat watchdog.
    const result = compiled.runInContext(context, {
      timeout: workerData.syncTimeoutMs,
    });
    const value = await result;
    if (value === undefined) {
      parentPort.postMessage({ type: "result", json: undefined });
      return;
    }
    const problem = findUnserializable(value, "result", new Set(), 0, {
      nodes: 0,
    });
    if (problem) {
      throw new Error("workflow result is not serializable: " + problem);
    }
    const json = JSON.stringify(value);
    if (json === undefined || json.length > workerData.maxResultChars) {
      throw new Error(
        "workflow result is not serializable: exceeds " +
          workerData.maxResultChars +
          " characters",
      );
    }
    parentPort.postMessage({ type: "result", json });
  } catch (error) {
    parentPort.postMessage({
      type: "error",
      name: error && error.name ? String(error.name) : "Error",
      message: String(
        error && error.message ? error.message : error,
      ).slice(0, 4000),
    });
  }
})();
`;

function positiveMs(value: number | undefined, fallback: number): number {
  return typeof value === "number" && Number.isFinite(value) && value > 0
    ? Math.floor(value)
    : fallback;
}

/**
 * Run a script body (async function body, meta already stripped) in a
 * fresh vm context on a dedicated worker thread, with only the workflow
 * globals injected. Resolves with the script's return value (already
 * JSON-round-tripped in the worker; a plain host object).
 *
 * The worker is always terminated when this settles: on completion, on
 * error, on abort, on sync/watchdog timeout and on wall-clock timeout.
 * A synchronous infinite loop anywhere in the script therefore cannot
 * freeze or outlive the host.
 */
export function executeWorkflowScript(
  scriptBody: string,
  bridge: WorkflowSandboxBridge,
  options: ExecuteWorkflowScriptOptions = {},
): Promise<unknown> {
  const syncTimeoutMs = positiveMs(
    options.syncTimeoutMs,
    DEFAULT_SYNC_TIMEOUT_MS,
  );
  const wallTimeoutMs =
    options.wallTimeoutMs === undefined
      ? undefined
      : positiveMs(options.wallTimeoutMs, DEFAULT_SYNC_TIMEOUT_MS);
  const heartbeatMs = Math.min(
    500,
    Math.max(25, Math.floor(syncTimeoutMs / 4)),
  );

  return new Promise<unknown>((resolve, reject) => {
    if (options.signal?.aborted) {
      const error = new Error("workflow run cancelled");
      error.name = "AbortError";
      reject(error);
      return;
    }

    let settled = false;
    let lastHeartbeat = Date.now();
    let watchdog: ReturnType<typeof setInterval> | undefined;
    let wallTimer: ReturnType<typeof setTimeout> | undefined;

    const worker = new Worker(WORKER_SOURCE, {
      eval: true,
      name: "tnt-workflow",
      // No inherited secrets or host flags if the vm boundary is ever
      // escaped; the script needs neither.
      env: {},
      execArgv: [],
      resourceLimits: {
        maxOldGenerationSizeMb: 256,
        maxYoungGenerationSizeMb: 32,
        stackSizeMb: 8,
      },
      workerData: {
        scriptBody,
        bootstrap: BOOTSTRAP,
        argsJson: bridge.argsJson,
        budgetTotalUsd: bridge.budget.totalUsd,
        budgetTotalTokens: bridge.budget.totalTokens,
        syncTimeoutMs,
        heartbeatMs,
        maxResultChars: MAX_SCRIPT_RESULT_JSON_CHARS,
      },
    });

    const cleanup = () => {
      if (watchdog) {
        clearInterval(watchdog);
      }
      if (wallTimer) {
        clearTimeout(wallTimer);
      }
      options.signal?.removeEventListener("abort", onAbort);
    };
    const settle = (action: () => void) => {
      if (settled) {
        return;
      }
      settled = true;
      cleanup();
      // Hard-terminate even on success: the script may have left
      // floating promises/timers behind in the worker.
      void worker.terminate().catch(() => {});
      action();
    };
    const fail = (error: Error) => settle(() => reject(error));

    const onAbort = () => {
      try {
        worker.postMessage({ type: "cancelled" });
      } catch {
        // Worker already gone; terminate below is the real stop.
      }
      const error = new Error("workflow run cancelled");
      error.name = "AbortError";
      fail(error);
    };
    options.signal?.addEventListener("abort", onAbort, { once: true });

    watchdog = setInterval(
      () => {
        if (Date.now() - lastHeartbeat > syncTimeoutMs) {
          fail(
            new WorkflowScriptTimeoutError(
              `workflow script blocked its thread for over ${syncTimeoutMs}ms ` +
                "(synchronous infinite loop?) and was terminated",
            ),
          );
        }
      },
      Math.min(250, Math.max(25, Math.floor(syncTimeoutMs / 4))),
    );
    // The watchdog alone must not keep the host process alive.
    watchdog.unref?.();

    if (wallTimeoutMs !== undefined) {
      wallTimer = setTimeout(() => {
        fail(
          new WorkflowScriptTimeoutError(
            `workflow script exceeded its ${wallTimeoutMs}ms wall-clock limit and was terminated`,
          ),
        );
      }, wallTimeoutMs);
      wallTimer.unref?.();
    }

    const postToWorker = (message: unknown) => {
      if (settled) {
        return;
      }
      try {
        worker.postMessage(message);
      } catch {
        // Worker terminated between dispatch settle and reply.
      }
    };

    // Worker messages are batched per macrotask and handled in order.
    // Without this, each agent RPC would be fully processed (including
    // an instantly-resolving dispatch and its budget booking) in the
    // microtask drain after its message event, before the next
    // concurrently-launched agent() RPC is even delivered — turning
    // parallel() into serial execution for fast dispatches and letting
    // a fast sibling budget-block siblings already launched.
    const messageQueue: unknown[] = [];
    let flushScheduled = false;
    const handleMessage = (msg: unknown) => {
      if (settled || typeof msg !== "object" || msg === null) {
        return;
      }
      const message = msg as Record<string, unknown>;
      switch (message.type) {
        case "heartbeat":
          lastHeartbeat = Date.now();
          return;
        case "phase":
          if (typeof message.title === "string") {
            bridge.phase(message.title.slice(0, MAX_PHASE_TITLE_CHARS));
          }
          return;
        case "log":
          if (typeof message.message === "string") {
            bridge.log(message.message.slice(0, MAX_LOG_MESSAGE_CHARS));
          }
          return;
        case "agent": {
          const id = message.id;
          const reply = (payload: Record<string, unknown>) => {
            // Budget first: postMessage order guarantees the worker's
            // spent cache is current before the script resumes.
            postToWorker({
              type: "budget",
              spentUsd: bridge.budget.spentUsd(),
              spentTokens: bridge.budget.spentTokens(),
            });
            postToWorker({ type: "agent-result", id, ...payload });
          };
          if (
            typeof message.prompt !== "string" ||
            (message.optsJson !== undefined &&
              (typeof message.optsJson !== "string" ||
                message.optsJson.length > MAX_AGENT_OPTS_JSON_CHARS))
          ) {
            reply({
              ok: false,
              name: "TypeError",
              message: "agent(prompt, opts): invalid prompt or opts",
            });
            return;
          }
          let opts: unknown;
          try {
            opts =
              message.optsJson === undefined
                ? undefined
                : (JSON.parse(message.optsJson) as unknown);
          } catch {
            reply({
              ok: false,
              name: "TypeError",
              message: "agent opts must be JSON-serializable",
            });
            return;
          }
          Promise.resolve()
            .then(() => bridge.agent(message.prompt as string, opts))
            .then(
              (value) => {
                let json: string | undefined;
                try {
                  json =
                    value === undefined ? undefined : JSON.stringify(value);
                } catch {
                  json = undefined;
                }
                if (
                  (value !== undefined && json === undefined) ||
                  (json !== undefined &&
                    json.length > MAX_AGENT_RESULT_JSON_CHARS)
                ) {
                  reply({
                    ok: false,
                    name: "Error",
                    message:
                      "agent result is not JSON-serializable or too large",
                  });
                  return;
                }
                reply({ ok: true, json });
              },
              (error: unknown) => {
                reply({
                  ok: false,
                  name:
                    error instanceof Error && error.name ? error.name : "Error",
                  message: (error instanceof Error
                    ? error.message
                    : String(error)
                  ).slice(0, 4000),
                });
              },
            );
          return;
        }
        case "result": {
          if (message.json === undefined) {
            settle(() => resolve(undefined));
            return;
          }
          if (
            typeof message.json !== "string" ||
            message.json.length > MAX_SCRIPT_RESULT_JSON_CHARS
          ) {
            fail(new Error("workflow result is not serializable: too large"));
            return;
          }
          try {
            const value = JSON.parse(message.json) as unknown;
            settle(() => resolve(value));
          } catch {
            fail(new Error("workflow result is not serializable"));
          }
          return;
        }
        case "error": {
          const rawMessage =
            typeof message.message === "string"
              ? message.message.slice(0, 4000)
              : "workflow script failed";
          // A vm timeout for the first synchronous segment means the
          // worker's thread was blocked past syncTimeoutMs and was
          // terminated, the same outcome the host watchdog reports.
          const vmTimedOut = /^Script execution timed out after \d+ms$/.test(
            rawMessage,
          );
          const error = new Error(
            vmTimedOut
              ? `workflow script blocked its thread for over ${syncTimeoutMs}ms ` +
                  "(synchronous infinite loop?) and was terminated"
              : rawMessage,
          );
          error.name = vmTimedOut
            ? "WorkflowScriptTimeoutError"
            : typeof message.name === "string" && message.name
              ? message.name
              : "Error";
          fail(error);
          return;
        }
        default:
          return;
      }
    };
    worker.on("message", (msg: unknown) => {
      if (
        typeof msg === "object" &&
        msg !== null &&
        (msg as Record<string, unknown>).type === "heartbeat"
      ) {
        lastHeartbeat = Date.now();
        return;
      }
      messageQueue.push(msg);
      if (!flushScheduled) {
        flushScheduled = true;
        setImmediate(() => {
          flushScheduled = false;
          const batch = messageQueue.splice(0, messageQueue.length);
          for (const queued of batch) {
            handleMessage(queued);
          }
        });
      }
    });
    worker.on("error", (error: Error) => {
      fail(new Error(`workflow script worker failed: ${error.message}`));
    });
    worker.on("exit", (code) => {
      if (!settled) {
        fail(
          new Error(
            `workflow script worker exited unexpectedly (code ${code})`,
          ),
        );
      }
    });
  });
}
