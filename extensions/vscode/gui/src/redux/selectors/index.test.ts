import { describe, expect, it } from "vitest";
import { getEmptyRootState } from "../../util/test/mockStore";
import { selectSlashCommandComboBoxInputs } from "./index";

describe("selectSlashCommandComboBoxInputs", () => {
  it("merges system commands ahead of config prompts and carries slashCommandSource", () => {
    const state = getEmptyRootState();
    state.commands.descriptors = [
      {
        name: "help",
        descriptionKey: "cmd.help",
        kind: "system",
        source: "builtin",
      },
    ];
    state.config.config.slashCommands = [
      {
        name: "help",
        description: "config help prompt",
        prompt: "help me",
        source: "prompt-file-v2",
      },
      {
        name: "review",
        description: "review prompt",
        prompt: "review this",
        source: "invokable-rule",
      },
    ] as any;

    const items = selectSlashCommandComboBoxInputs(state as any);

    expect(items.map((item) => item.title)).toEqual(["help", "review"]);
    expect(items[0].systemCommand?.name).toBe("help");
    // Regression: the selector used to write `source` while the edit-mode
    // whitelist reads `slashCommandSource`, filtering out every command.
    expect(items[1].slashCommandSource).toBe("invokable-rule");
  });
});
