import { isHeadlessMode as checkIsHeadlessMode } from "./cli.js";

/**
 * Output that must survive the headless console interception.
 *
 * The original stream writers are captured when this module loads, before the
 * host installs the headless overrides, so every engine module that reports
 * through `safeStdout`/`safeStderr` keeps a way out after the host has silenced
 * `console` and `process.stdout`/`stderr`.
 */
const isHeadlessMode = checkIsHeadlessMode();

const originalStdoutWrite = process.stdout.write.bind(process.stdout);
const originalStderrWrite = process.stderr.write.bind(process.stderr);
const originalConsole = {
  log: console.log,
  info: console.info,
  warn: console.warn,
  error: console.error,
  debug: console.debug,
  trace: console.trace,
  table: console.table,
  dir: console.dir,
  dirxml: console.dirxml,
  group: console.group,
  groupEnd: console.groupEnd,
  groupCollapsed: console.groupCollapsed,
  time: console.time,
  timeEnd: console.timeEnd,
  timeLog: console.timeLog,
  clear: console.clear,
  count: console.count,
  countReset: console.countReset,
  assert: console.assert,
};

let isHeadlessModeConfigured = false;

export function installHeadlessConsoleOverrides(): void {
  if (!isHeadlessMode) return;

  Object.keys(originalConsole).forEach((method) => {
    (console as unknown as Record<string, unknown>)[method] = () => {};
  });

  process.stdout.write = function (
    chunk: unknown,
    encoding?: unknown,
    callback?: unknown,
  ): boolean {
    if (typeof encoding === "function") {
      (encoding as () => void)();
      return true;
    }
    if (typeof callback === "function") {
      (callback as () => void)();
    }
    return true;
  } as typeof process.stdout.write;

  process.stderr.write = function (
    chunk: unknown,
    encoding?: unknown,
    callback?: unknown,
  ): boolean {
    if (typeof encoding === "function") {
      (encoding as () => void)();
      return true;
    }
    if (typeof callback === "function") {
      (callback as () => void)();
    }
    return true;
  } as typeof process.stderr.write;
}

export function configureConsoleForHeadless(headless: boolean): void {
  isHeadlessModeConfigured = headless;
}

export function safeStdout(message: string): void {
  if (isHeadlessMode || isHeadlessModeConfigured) {
    originalStdoutWrite(message);
  } else {
    process.stdout.write(message);
  }
}

export function safeStdoutRaw(chunk: Uint8Array | string): boolean {
  if (isHeadlessMode || isHeadlessModeConfigured) {
    return originalStdoutWrite(chunk as never);
  }
  return process.stdout.write(chunk as never);
}

export function safeStdoutFlush(timeoutMs = 500): Promise<void> {
  if (process.stdout.writableLength === 0) {
    return Promise.resolve();
  }
  return new Promise((resolve) => {
    let settled = false;
    const finish = (): void => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      resolve();
    };
    const timer = setTimeout(finish, timeoutMs);
    try {
      originalStdoutWrite("", finish);
    } catch {
      finish();
    }
  });
}

export function safeStderr(message: string): void {
  if (isHeadlessMode || isHeadlessModeConfigured) {
    originalStderrWrite(message);
  } else {
    process.stderr.write(message);
  }
}

export function resetConsoleOverrides(): void {
  isHeadlessModeConfigured = false;
}
