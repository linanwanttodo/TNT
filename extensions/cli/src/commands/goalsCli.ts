import type { Command } from "commander";

export function registerGoalsCommand(program: Command): void {
  program
    .command("goals [action] [args...]")
    .description(
      "Autonomous goals (list|show|add|pause|resume|approve|drop|stop-all). " +
        "Goals run only while a host runs: `tnt serve` or `tnt schedule daemon`.",
    )
    .option("--title <title>", "Goal title (add)")
    .option("--detail <detail>", "Goal detail (add)")
    .option("--workspace <dir>", "Workspace directory (add, default: cwd)")
    .option("--max-runs <n>", "Maximum heartbeat runs (add)")
    .option("--max-tokens <n>", "Maximum tokens across runs (add)")
    .option("--max-cost <usd>", "Maximum cost in USD across runs (add)")
    .option("--max-wall-minutes <n>", "Maximum wall-clock minutes (add)")
    .option("--priority <n>", "Priority, higher runs first (add)")
    .option("--queued", "Create the goal queued instead of active (add)")
    .option("--json", "Output JSON (list/show)")
    .action(async (action: string | undefined, args: string[], options) => {
      const { goalsCommand } = await import("./goals.js");
      await goalsCommand(action ?? "list", args ?? [], options);
    });
}
