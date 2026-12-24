import type { Command } from "commander";

export { registerVoiceCommand } from "./voiceCli.js";
export { registerStorageCommands } from "./storageCli.js";

/**
 * Doctor subcommand: read-only state-directory health report, with `--clean`
 * to apply the retention policy. The implementation is dynamically imported
 * so the doctor/retention code stays out of the eager startup graph.
 */
export function registerDoctorCommand(program: Command): void {
  program
    .command("doctor")
    .description(
      "Report state directory (~/.tnt) disk usage and retention status",
    )
    .option(
      "--clean",
      "Apply the retention policy: move expired sessions to the trash and prune the trash",
    )
    .option("--yes", "Skip the --clean confirmation prompt")
    .option("--json", "Output in JSON format")
    .action(
      async (
        options: { clean?: boolean; yes?: boolean; json?: boolean },
        command: { parent?: { opts(): { format?: string } } },
      ) => {
        // Same trap as `ls`: `--format` is a root option, so honour
        // `tnt doctor --format json` instead of silently printing text.
        const rootFormat = command.parent?.opts().format;
        const { doctorCommand } = await import("./doctor.js");
        await doctorCommand({
          clean: options.clean,
          yes: options.yes,
          json: options.json || rootFormat === "json",
        });
      },
    );
}
