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
});
