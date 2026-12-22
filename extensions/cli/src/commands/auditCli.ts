import type { Command } from "commander";

/**
 * Audit subcommand: read the permission decision trail. The implementation is
 * dynamically imported so the session and audit modules stay out of the
 * eager startup graph until `tnt audit` runs.
 */
export function registerAuditCommand(program: Command): void {
  program
    .command("audit")
    .description("Show the permission decision trail")
    .option(
      "--session [id]",
      "Only this session (the running one, or the newest saved session, when no id is given)",
    )
    .option("--json", "Output in JSON format")
    .option("--limit <count>", "Show only the newest count entries")
    .option("--since <time>", "Only entries at or after this time")
    .option("--until <time>", "Only entries at or before this time")
    .action(
      async (options: {
        session?: boolean | string;
        json?: boolean;
        limit?: string;
        since?: string;
        until?: string;
      }) => {
        const { auditCommand } = await import("./audit.js");
        await auditCommand(options);
      },
    );
}
