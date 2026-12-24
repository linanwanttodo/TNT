import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { KernelIcon, kernelMarkFor } from "./kernelIcons";
import type { KernelMark } from "./kernelIcons";

const ALL_MARKS: KernelMark[] = [
  "tnt",
  "claude",
  "codex",
  "gemini",
  "copilot",
  "cursor",
  "cline",
  "opencode",
  "qwen",
  "deepseek",
  "kimi",
  "glm",
  "grok",
  "mistral",
  "amp",
  "goose",
  "aider",
  "kiro",
  "qoder",
  "trae",
  "antigravity",
  "pi",
  "minimax",
  "openclaw",
  "hermes",
  "zed",
  "windsurf",
  "kilo",
  "codebuddy",
  "factory",
  "augment",
  "junie",
  "devin",
  "acp",
];

describe("kernelMarkFor", () => {
  it("maps the common ACP backends from ids and aliases", () => {
    expect(kernelMarkFor("tnt")).toBe("tnt");
    for (const id of ["claude-code", "claude-code-acp", "anthropic"]) {
      expect(kernelMarkFor(id)).toBe("claude");
    }
    for (const id of ["codex", "codex-acp", "openai", "gpt-5"]) {
      expect(kernelMarkFor(id)).toBe("codex");
    }
    for (const id of ["gemini", "gemini-cli", "google-gemini"]) {
      expect(kernelMarkFor(id)).toBe("gemini");
    }
    expect(kernelMarkFor("github-copilot")).toBe("copilot");
    expect(kernelMarkFor("cursor-agent")).toBe("cursor");
    expect(kernelMarkFor("cline")).toBe("cline");
    expect(kernelMarkFor("opencode")).toBe("opencode");
    expect(kernelMarkFor("qwen-code")).toBe("qwen");
    expect(kernelMarkFor("deepseek-harness")).toBe("deepseek");
    expect(kernelMarkFor("kimi-code")).toBe("kimi");
    expect(kernelMarkFor("glm-acp-agent")).toBe("glm");
    expect(kernelMarkFor("zhipu")).toBe("glm");
  });

  it("matches name, command, args and provider keywords", () => {
    expect(kernelMarkFor("custom", "Claude Code")).toBe("claude");
    expect(
      kernelMarkFor("custom", "Mine", {
        command: "npx",
        args: ["-y", "@zed-industries/claude-code-acp"],
      }),
    ).toBe("claude");
    expect(
      kernelMarkFor("custom", "Mine", {
        command: "npx",
        args: ["-y", "@zed-industries/codex-acp"],
      }),
    ).toBe("codex");
    expect(kernelMarkFor({ id: "custom", provider: "deepseek" })).toBe(
      "deepseek",
    );
    expect(
      kernelMarkFor({ id: "my-agent", command: "npx", args: ["qwen-code"] }),
    ).toBe("qwen");
    expect(kernelMarkFor({ id: "custom", name: "Moonshot AI" })).toBe("kimi");
    expect(kernelMarkFor({ id: "my-trae", provider: "trae" })).toBe("trae");
  });

  it("ignores case and separators", () => {
    expect(kernelMarkFor("ClaudeCode")).toBe("claude");
    expect(kernelMarkFor("OPEN_CODE")).toBe("opencode");
    expect(kernelMarkFor("GitHub-Copilot")).toBe("copilot");
    expect(kernelMarkFor("  deepSeek  ")).toBe("deepseek");
    expect(kernelMarkFor("MiniMax-Code")).toBe("minimax");
  });

  it("falls back to the plug mark for unknown or empty identities", () => {
    for (const input of ["whatever", "my-agent", "", "acp"]) {
      expect(kernelMarkFor(input)).toBe("acp");
    }
    expect(kernelMarkFor({ id: "custom", name: "Mine" })).toBe("acp");
    expect(kernelMarkFor({})).toBe("acp");
  });
});

describe("KernelIcon", () => {
  it("renders a real glyph for every mark, never an initial letter", () => {
    const { container } = render(
      <div>
        {ALL_MARKS.map((mark) => (
          <KernelIcon key={mark} kernelId={mark} name={mark} size={22} />
        ))}
      </div>,
    );
    for (const mark of ALL_MARKS) {
      const svg = container.querySelector(`[data-kernel-mark="${mark}"]`);
      expect(svg).not.toBeNull();
      expect(svg?.querySelector("text")).toBeNull();
      expect(svg?.querySelectorAll("path, circle, ellipse").length).toBeGreaterThan(
        0,
      );
    }
  });

  it("uses currentColor glyphs on a fixed readable tile", () => {
    const { container } = render(
      <div>
        <KernelIcon kernelId="claude-code" name="Claude Code" />
        <KernelIcon kernelId="deepseek" name="DeepSeek" />
        <KernelIcon kernelId="unknown-agent" name="Unknown" />
      </div>,
    );
    const labels = [
      "Claude Code kernel",
      "DeepSeek kernel",
      "Unknown kernel",
    ];
    for (const label of labels) {
      expect(screen.getByLabelText(label)).toBeInTheDocument();
    }
    for (const svg of container.querySelectorAll("svg")) {
      const rect = svg.querySelector("rect");
      expect(rect?.getAttribute("fill")).not.toBeNull();
      for (const glyph of svg.querySelectorAll("path, circle, ellipse")) {
        const fill = glyph.getAttribute("fill");
        const stroke = glyph.getAttribute("stroke");
        if (fill !== null) {
          expect(fill).toBe("currentColor");
        }
        if (stroke !== null) {
          expect(stroke).toBe("currentColor");
        }
      }
    }
  });
});
