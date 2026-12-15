import { readFileSync } from "fs";
import path from "path";
import postcss from "postcss";
import loadPostcssConfig from "postcss-load-config";

import { verifyTailwindCss } from "./tailwindGuard";

const root = process.cwd();
const source = path.join(root, "src/index.css");

async function processIndexCss(): Promise<string> {
  const { plugins } = await loadPostcssConfig({}, root);
  const result = await postcss(plugins).process(readFileSync(source, "utf8"), {
    from: source,
  });
  return result.css;
}

describe("tailwind pipeline", () => {
  it("replaces the directives with generated stylesheets", async () => {
    const css = await processIndexCss();
    expect(css).not.toContain("@tailwind");
    expect(css.length).toBeGreaterThan(20000);
  });

  it("emits the size utilities the model popover renders its icons with", async () => {
    const css = await processIndexCss();
    const utilities: Array<[string, RegExp]> = [
      ["h-3.5", /\.h-3\\\.5\s*\{[^}]*height:\s*0?\.875rem/],
      ["w-3.5", /\.w-3\\\.5\s*\{[^}]*width:\s*0?\.875rem/],
      ["h-3", /\.h-3\s*\{[^}]*height:\s*0?\.75rem/],
      ["w-3", /\.w-3\s*\{[^}]*width:\s*0?\.75rem/],
      ["h-2", /\.h-2\s*\{[^}]*height:\s*0?\.5rem/],
      ["w-2", /\.w-2\s*\{[^}]*width:\s*0?\.5rem/],
    ];
    for (const [name, rule] of utilities) {
      expect(css, `missing .${name}`).toMatch(rule);
    }
  });

  it("scans component sources instead of only the entry files", async () => {
    const css = await processIndexCss();
    expect(css).toMatch(/\.animate-spin-slow\s*\{/);
    expect(css).toMatch(/\.bg-vsc-input-background\s*\{/);
  });

  it("refuses to serve a dev stylesheet that skipped Tailwind", () => {
    const plugin = verifyTailwindCss();
    const transform = plugin.transform as (code: string, id: string) => void;
    expect(() =>
      transform(
        'import "./x.css";\n@tailwind base;\n@tailwind utilities;',
        "/repo/src/index.css",
      ),
    ).toThrow("Tailwind CSS was not processed");
  });

  it("accepts a dev stylesheet after Tailwind ran", async () => {
    const css = await processIndexCss();
    const plugin = verifyTailwindCss();
    const transform = plugin.transform as (code: string, id: string) => unknown;
    expect(() =>
      transform(JSON.stringify(css), "/repo/src/index.css"),
    ).not.toThrow();
  });

  it("refuses a production bundle without the icon utilities", () => {
    const plugin = verifyTailwindCss();
    const generate = plugin.generateBundle as (
      options: object,
      bundle: Record<string, unknown>,
    ) => void;
    expect(() =>
      generate(
        {},
        {
          "assets/index.css": {
            type: "asset",
            fileName: "assets/index.css",
            source: "body{color:red}",
          },
        },
      ),
    ).toThrow("Tailwind CSS utilities are missing");
  });
});
