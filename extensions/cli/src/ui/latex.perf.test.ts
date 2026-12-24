import { describe, expect, it } from "vitest";

import { renderLatex } from "./latex.js";
import { renderLatexInText } from "./latexText.js";

/**
 * A budget, not a benchmark suite: the scanner is a single linear pass, and the
 * bound is loose enough that a slow CI box passes while a quadratic rewrite
 * does not. The measured value is printed so a regression is visible in the log
 * before it fails.
 */
const BUDGET_MS = 2000;

function median(values: number[]): number {
  const sorted = [...values].sort((left, right) => left - right);
  return sorted[Math.floor(sorted.length / 2)] ?? 0;
}

function measure(run: () => string): number {
  const samples: number[] = [];
  for (let attempt = 0; attempt < 5; attempt++) {
    const start = performance.now();
    run();
    samples.push(performance.now() - start);
  }
  return median(samples);
}

const PARAGRAPH =
  "The loss is $L = \\frac{1}{n} \\sum_{i=1}^{n} (y_i - \\hat{y}_i)^2$ and " +
  "the bound is $O(n \\log n)$ for `$code$` and plain prose.\n";

const DOCUMENT = PARAGRAPH.repeat(1600);
const EXPRESSIONS = Array.from(
  { length: 2000 },
  (_, index) => `$${index}^2 + \\alpha_${index % 10}$`,
).join(" ");

describe("latex rendering budget", () => {
  it("renders a 200 KB document within budget", () => {
    expect(DOCUMENT.length).toBeGreaterThan(200_000);
    const rendered = renderLatexInText(DOCUMENT);
    expect(rendered).toContain("\u2211");
    const elapsed = measure(() => renderLatexInText(DOCUMENT));
    process.stdout.write(
      `latex: ${DOCUMENT.length} B document, ${elapsed.toFixed(1)} ms\n`,
    );
    expect(elapsed).toBeLessThan(BUDGET_MS);
  });

  it("renders 2000 expressions within budget", () => {
    const elapsed = measure(() => {
      for (const source of EXPRESSIONS.split(" ")) {
        renderLatex(source.slice(1, -1));
      }
      return "";
    });
    process.stdout.write(`latex: 2000 expressions, ${elapsed.toFixed(1)} ms\n`);
    expect(elapsed).toBeLessThan(BUDGET_MS);
  });
});
