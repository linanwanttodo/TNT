import type { Command } from "commander";
import { t } from "core/i18n/index.js";

/**
 * Remote TUI subcommand: connect to a running `tnt serve` instance. The URL is
 * validated before the TUI starts, then the existing remote client takes over.
 */
export function registerRemoteCommand(program: Command): void {
  program
    .command("remote <url> [prompt]")
    .description(
      "Connect a terminal UI to a running tnt serve instance (e.g. http://127.0.0.1:8000)",
    )
    .option(
      "--token <token>",
      "Token the server demands (Authorization: Bearer); also read from TNT_SERVE_TOKEN",
    )
    .action(async (url: string, prompt: string | undefined, options) => {
      try {
        const { assertConfiguredHttpUrl } =
          await import("core/util/urlGuard.js");
        await assertConfiguredHttpUrl(url);
      } catch (error) {
        console.error(
          t("cli.invalidRemoteUrl", {
            message: error instanceof Error ? error.message : String(error),
          }),
        );
        process.exit(1);
      }
      const { startRemoteTUIChat } = await import("../ui/index.js");
      await startRemoteTUIChat(
        url.replace(/\/+$/, ""),
        prompt,
        options.token as string | undefined,
      );
    });
}
