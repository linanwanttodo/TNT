import { SlashCommandDescWithSource } from "core";
import { describe, expect, it } from "vitest";
import { renderSlashCommandPrompt } from "./renderSlashCommand";

const command = {
  name: "feature-dev:feature-dev",
  description: "Feature workflow",
  prompt: "Explore the codebase for $ARGUMENTS, then plan.",
  source: "plugin-command",
} as SlashCommandDescWithSource;

const messenger = { request: async () => ({}) } as any;

describe("plugin slash commands", () => {
  it("substitutes the user's argument into the plugin prompt", async () => {
    const result = await renderSlashCommandPrompt(
      messenger,
      command.name,
      [{ type: "text", text: "auth flow" }],
      [command],
      [],
    );

    expect(result.slashedParts).toEqual([
      {
        type: "text",
        text: "Explore the codebase for auth flow, then plan.",
      },
    ]);
  });

  it("appends the input when the plugin prompt has no placeholder", async () => {
    const withoutPlaceholder = { ...command, prompt: "Review the diff." };

    const result = await renderSlashCommandPrompt(
      messenger,
      command.name,
      [{ type: "text", text: "focus on tests" }],
      [withoutPlaceholder],
      [],
    );

    expect(result.slashedParts).toEqual([
      { type: "text", text: "Review the diff.\n\nfocus on tests" },
    ]);
  });
});
