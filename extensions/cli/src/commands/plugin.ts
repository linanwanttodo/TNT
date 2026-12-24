import { question } from "core/utils/prompt.js";

/**
 * `tnt plugin <action> …`: the argv form of `/plugins`. It runs the exact
 * same executor as the slash handler (`runPluginCommand`), so install
 * resolution, the trust gate and the output text cannot drift between the
 * two surfaces. The only difference is confirmation: on a TTY the source
 * disclosure is put to the operator as a question; without a TTY (or with
 * `--yes` already given) the executor's own rules apply.
 *
 * Returns the process exit code: 0 only when the command did what it said.
 */
export async function pluginCommand(
  args: string[],
  io: {
    confirm?: (disclosure: string) => Promise<boolean>;
    print?: (text: string) => void;
  } = {},
): Promise<number> {
  const { runPluginCommand } =
    await import("../ui/commands/handlers/plugins.js");
  const interactive =
    process.stdin.isTTY === true && process.stdout.isTTY === true;
  const outcome = await runPluginCommand(args, {
    confirm:
      io.confirm ??
      (interactive
        ? async (disclosure: string) => {
            const answer = await question(
              `${disclosure}\nInstall this plugin? [y/N] `,
            );
            return /^y(es)?$/i.test(answer.trim());
          }
        : undefined),
  });
  (io.print ?? console.log)(outcome.output);
  return outcome.ok ? 0 : 1;
}
