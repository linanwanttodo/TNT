import { readFileSync } from "fs";
import { describe, expect, it } from "vitest";

function read(relative: string): string {
  return readFileSync(new URL(relative, import.meta.url), "utf-8");
}

describe("agent surface colour contract", () => {
  const tokens = read("./theme-tokens.css");
  const pane = read("./agent-pane.css");
  const markdown = read("../components/StyledMarkdownPreview/index.tsx");

  it("uses the host panel surface, as Cline does", () => {
    const paneRule = tokens.slice(
      tokens.indexOf("--tnt-pane:"),
      tokens.indexOf("--tnt-chrome:"),
    );
    expect(paneRule).toContain("--vscode-sideBar-background");
  });

  it("keeps thinking text on the description colour", () => {
    const start = pane.indexOf(".agent-thinking-content");
    const thinkingRule = pane.slice(start, pane.indexOf("}", start));
    expect(thinkingRule).toContain("var(--tnt-text-description)");
    expect(thinkingRule).toContain("var(--tnt-font-size-base)");
    expect(tokens).toContain("--vscode-descriptionForeground");
  });

  it("paints markdown body text as primary, not muted", () => {
    expect(markdown).toContain("color: var(--tnt-text-primary");
  });

  it("styles the model selector popover from theme tokens in both themes", () => {
    const selectorStart = pane.indexOf(".agent-selector-wrap");
    const selector = pane.slice(
      selectorStart,
      pane.indexOf(".agent-model-effort", selectorStart),
    );
    expect(selector).toContain("var(--tnt-bg-elevated)");
    expect(selector).toContain("var(--tnt-selector-shadow)");
    expect(selector).toContain("color-mix(in srgb, var(--tnt-base)");
    expect(selector).not.toContain("#00000090");
    // The dark and light blocks both define the popover shadow.
    expect(
      tokens.match(/--tnt-selector-shadow/g)?.length ?? 0,
    ).toBeGreaterThanOrEqual(2);
    const light = tokens.slice(tokens.indexOf("body.vscode-light"));
    expect(light).toContain("--tnt-selector-shadow");
    // Narrow panes stack the columns instead of overflowing.
    expect(selector).toContain("@media (max-width: 640px)");
    expect(selector).toContain("flex-wrap: wrap");
  });
});
