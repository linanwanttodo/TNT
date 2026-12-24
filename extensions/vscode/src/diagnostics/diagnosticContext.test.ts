import { describe, expect, it } from "vitest";

import {
  combineRanges,
  extractDiagnosticTargets,
  formatDiagnosticCode,
  formatDiagnosticPrompt,
  normalizeDiagnostic,
  severityName,
  type DiagnosticContext,
} from "./diagnosticContext";

function context(
  overrides: Partial<DiagnosticContext> = {},
): DiagnosticContext {
  const range = {
    start: { line: 11, character: 4 },
    end: { line: 11, character: 7 },
  };
  return {
    uri: "file:///repo/src/app.ts",
    filePath: "src/app.ts",
    diagnostics: [
      {
        message: "Cannot find name 'foo'.",
        range,
        severity: "error",
        source: "typescript",
        code: "2304",
      },
    ],
    range,
    snippetRange: {
      start: { line: 9, character: 0 },
      end: { line: 13, character: 0 },
    },
    snippet: "const x = foo();",
    ...overrides,
  };
}

describe("diagnosticContext", () => {
  it("maps VS Code severity numbers to readable names", () => {
    expect(severityName(0)).toBe("error");
    expect(severityName(1)).toBe("warning");
    expect(severityName(2)).toBe("info");
    expect(severityName(3)).toBe("hint");
    expect(severityName(undefined)).toBe("error");
  });

  it("unwraps code objects and string codes", () => {
    expect(formatDiagnosticCode(2304)).toBe("2304");
    expect(formatDiagnosticCode({ value: "E001", target: {} })).toBe("E001");
    expect(formatDiagnosticCode(undefined)).toBeUndefined();
  });

  it("formats a fix prompt with path, location, severity, source and message", () => {
    const prompt = formatDiagnosticPrompt(context(), "fix");
    expect(prompt).toBe(
      [
        "Fix the following problem in src/app.ts:",
        "",
        "src/app.ts:12:5 error [typescript(2304)]: Cannot find name 'foo'.",
      ].join("\n"),
    );
  });

  it("uses an insertion prompt for Add to TNT", () => {
    const prompt = formatDiagnosticPrompt(context(), "add");
    expect(prompt).toContain("Address the following problem in src/app.ts:");
    expect(prompt).toContain("src/app.ts:12:5 error");
  });

  it("combines the range of multiple diagnostics", () => {
    const combined = combineRanges([
      { start: { line: 5, character: 3 }, end: { line: 5, character: 9 } },
      { start: { line: 3, character: 1 }, end: { line: 6, character: 2 } },
    ]);
    expect(combined).toEqual({
      start: { line: 3, character: 1 },
      end: { line: 6, character: 2 },
    });
  });

  it("normalizes a diagnostic from a marker argument", () => {
    const resource = {
      scheme: "file",
      path: "/repo/src/app.ts",
      fsPath: "/repo/src/app.ts",
      toString: () => "file:///repo/src/app.ts",
    };
    const targets = extractDiagnosticTargets({
      resource,
      marker: {
        message: "Cannot find name 'foo'.",
        severity: 0,
        source: "typescript",
        code: 2304,
        range: {
          startLineNumber: 12,
          startColumn: 5,
          endLineNumber: 12,
          endColumn: 8,
        },
      },
    });
    expect(targets).toHaveLength(1);
    expect(targets[0].uri).toBe("file:///repo/src/app.ts");
    expect(targets[0].filePath).toBe("/repo/src/app.ts");
    expect(targets[0].diagnostic.message).toBe("Cannot find name 'foo'.");
    expect(targets[0].diagnostic.range).toEqual({
      start: { line: 11, character: 4 },
      end: { line: 11, character: 7 },
    });
    const normalized = normalizeDiagnostic(targets[0].diagnostic);
    expect(normalized.severity).toBe("error");
    expect(normalized.code).toBe("2304");
  });

  it("extracts a bare Problems marker that carries its resource", () => {
    const targets = extractDiagnosticTargets({
      resource: "file:///repo/src/app.ts",
      message: "Cannot find name 'foo'.",
      severity: 0,
      range: {
        startLineNumber: 3,
        startColumn: 1,
        endLineNumber: 3,
        endColumn: 4,
      },
    });
    expect(targets).toHaveLength(1);
    expect(targets[0].uri).toBe("file:///repo/src/app.ts");
    expect(targets[0].diagnostic.range.start.line).toBe(2);
  });

  it("extracts diagnostics from uri/diagnostic pairs and arrays", () => {
    const targets = extractDiagnosticTargets([
      {
        uri: "file:///repo/a.ts",
        diagnostic: {
          message: "first",
          range: {
            start: { line: 0, character: 0 },
            end: { line: 0, character: 1 },
          },
        },
      },
      {
        filePath: "/repo/b.ts",
        diagnostic: {
          message: "second",
          severity: 1,
          range: {
            start: { line: 1, character: 0 },
            end: { line: 1, character: 1 },
          },
        },
      },
    ]);
    expect(targets.map((target) => target.diagnostic.message)).toEqual([
      "first",
      "second",
    ]);
    expect(targets[0].uri).toBe("file:///repo/a.ts");
    expect(targets[1].filePath).toBe("/repo/b.ts");
  });

  it("ignores arguments that do not carry a diagnostic", () => {
    expect(extractDiagnosticTargets(undefined)).toEqual([]);
    expect(extractDiagnosticTargets({ message: "not a diagnostic" })).toEqual(
      [],
    );
  });
});
