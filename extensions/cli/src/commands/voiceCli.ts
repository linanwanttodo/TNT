import type { Command } from "commander";

/**
 * Local voice model management: list models with download sizes,
 * download one (explicit opt-in), switch the active model, or delete
 * downloaded files. All work happens on demand; nothing is bundled.
 */
export function registerVoiceCommand(program: Command): void {
  program
    .command("voice [action] [model]")
    .description(
      "Manage local speech-to-text models (list, download, use, delete)",
    )
    .action(async (action: string | undefined, model: string | undefined) => {
      const { voiceCommand } = await import("./voice.js");
      await voiceCommand(action ?? "list", model);
    });
}
