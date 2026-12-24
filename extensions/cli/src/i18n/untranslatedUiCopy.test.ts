import fs from "fs";
import path from "path";
import { fileURLToPath } from "url";

import ts from "typescript";
import { describe, expect, it } from "vitest";

const src = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");

/**
 * The render path is not a console call, so `untranslatedOutput.test.ts` never
 * saw it: a hard-coded sentence inside a component or inside a slash handler's
 * `output` reached a Chinese-speaking reader in English while the guards stayed
 * green. This walk closes that gap for the copy a UI surface renders.
 *
 * It looks at two shapes only, both user-visible by construction:
 * - text and literal children inside JSX (a component's own render copy);
 * - literals assigned to `output`, `message`, `error` or `notice` in the slash
 *   command handlers (the answer printed back in the transcript).
 *
 * Logs, command flags, JSON keys and plain data values are not render copy and
 * stay outside the rule. Brand names (`TNT CLI v`) are the only frozen row.
 */
const KNOWN_UNTRANSLATED_UI_COPY = ["TNT CLI v"];

const SKIP_DIRS = new Set(["node_modules", "dist", "__mocks__"]);

/** Developer debug panel: its labels are diagnostics, not product copy. */
const SKIP_FILES = new Set([path.join(src, "ui", "ServiceDebugger.tsx")]);

function productionFiles(dir: string, filter: (file: string) => boolean) {
  const found: string[] = [];
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    if (SKIP_DIRS.has(entry.name)) continue;
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) {
      found.push(...productionFiles(full, filter));
    } else if (
      !entry.name.includes(".test.") &&
      !SKIP_FILES.has(full) &&
      filter(full)
    ) {
      found.push(full);
    }
  }
  return found;
}

function hasEnglishWords(text: string): boolean {
  return /[A-Za-z]{4,}/.test(text.replace(/\s+/g, " ").trim());
}

function copyOf(node: ts.Node, source: ts.SourceFile): string {
  return node
    .getText(source)
    .replace(/\$\{[\s\S]*?\}/g, "")
    .replace(/\s+/g, " ")
    .trim();
}

function offenderKey(file: string, line: number, copy: string): string {
  return `${path.relative(src, file).split(path.sep).join("/")}:${line} :: ${copy}`;
}

function scanFile(file: string): string[] {
  const sourceText = fs.readFileSync(file, "utf-8");
  const source = ts.createSourceFile(
    file,
    sourceText,
    ts.ScriptTarget.Latest,
    true,
    file.endsWith("x") ? ts.ScriptKind.TSX : ts.ScriptKind.TS,
  );
  const offenders: string[] = [];
  const lineOf = (node: ts.Node) =>
    source.getLineAndCharacterOfPosition(node.getStart(source)).line + 1;

  const visit = (node: ts.Node) => {
    if (ts.isJsxText(node)) {
      const copy = node.getText(source).replace(/\s+/g, " ").trim();
      if (hasEnglishWords(copy) && !KNOWN_UNTRANSLATED_UI_COPY.includes(copy)) {
        offenders.push(offenderKey(file, lineOf(node), copy));
      }
    }

    if (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node)) {
      const expression = node.parent;
      const isJsxChild =
        ts.isJsxExpression(expression) && !ts.isJsxAttribute(expression.parent);
      if (isJsxChild && hasEnglishWords(node.text)) {
        offenders.push(offenderKey(file, lineOf(node), node.text.trim()));
      }
    }

    if (
      ts.isPropertyAssignment(node) &&
      file.startsWith(path.join(src, "ui", "commands", "handlers"))
    ) {
      const key = node.name.getText(source).replace(/["']/g, "");
      if (["output", "message", "error", "notice"].includes(key)) {
        const value = node.initializer;
        if (
          ts.isStringLiteral(value) ||
          ts.isNoSubstitutionTemplateLiteral(value)
        ) {
          if (hasEnglishWords(value.text)) {
            offenders.push(offenderKey(file, lineOf(node), value.text.trim()));
          }
        } else if (ts.isTemplateExpression(value)) {
          const copy = copyOf(value, source);
          if (hasEnglishWords(copy) && !value.getText(source).includes("t(")) {
            offenders.push(offenderKey(file, lineOf(node), copy));
          }
        }
      }
    }

    ts.forEachChild(node, visit);
  };
  visit(source);
  return offenders;
}

/** Find UI copy no guard had scanned before, keyed by file, line and text. */
export function untranslatedUiCopy(): string[] {
  const files = [
    ...productionFiles(path.join(src, "ui"), (file) => /\.tsx?$/.test(file)),
    ...productionFiles(path.join(src, "commands", "review"), (file) =>
      file.endsWith(".tsx"),
    ),
    ...productionFiles(path.join(src, "ui", "commands", "handlers"), (file) =>
      file.endsWith(".ts"),
    ),
  ];
  return [...new Set(files.flatMap(scanFile))].sort();
}

describe("the copy the UI renders", () => {
  it("finds the UI tree it is checking", () => {
    const scanned = productionFiles(path.join(src, "ui"), (file) =>
      /\.tsx?$/.test(file),
    );
    expect(scanned.length).toBeGreaterThan(50);
  });

  it("adds no raw English render copy", () => {
    expect(untranslatedUiCopy()).toEqual([]);
  });

  it("catches a hard-coded sentence in a component or handler", () => {
    const component = path.join(src, "ui", "__mocks__", "guardProbe.tsx");
    const handler = path.join(
      src,
      "ui",
      "commands",
      "handlers",
      "guardProbe.ts",
    );
    fs.writeFileSync(
      component,
      "export const Probe = () => <Text>Hello there</Text>;\n",
    );
    fs.writeFileSync(
      handler,
      'export const out = { output: "Raw English answer" };\n',
    );
    try {
      expect(scanFile(component)).toHaveLength(1);
      expect(scanFile(handler)).toHaveLength(1);
    } finally {
      fs.rmSync(component, { force: true });
      fs.rmSync(handler, { force: true });
    }
  });
});
