import type { Command } from "commander";
import { t } from "core/i18n/index.js";

import { handleValidationErrors } from "../config/flagValidator.js";

export function registerReviewCommand(program: Command): void {
  program
    .command("review")
    .description("Run AI-powered reviews on your changes")
    .option(
      "--base <ref>",
      "Base git ref to diff against (default: auto-detect)",
    )
    .option(
      "--uncommitted",
      "Review only uncommitted changes (staged and unstaged) instead of the branch diff",
    )
    .option(
      "--commit <ref>",
      "Review one commit as it stood, instead of the branch diff",
    )
    .option(
      "--range <spec>",
      "Review an arbitrary git range (e.g. main...HEAD, HEAD~3)",
    )
    .option(
      "--pr <number>",
      "Review a GitHub pull request and post the results back to it (diff read with gh)",
    )
    .option(
      "--check",
      "Post a `tnt review` check run with the verdict (with --pr)",
    )
    .option("--format <format>", "Output format (text, json)")
    .option("--fix", "Automatically apply suggested fixes")
    .option("--patch", "Show patches")
    .option("--fail-fast", "Stop on first failure")
    .option("--review-agents <agents...>", "Specific review agents to run")
    .option(
      "--review-model <name>",
      "Run the review agents on this model instead of the session model",
    )
    .option("--verbose", "Enable verbose logging")
    .action(async (options) => {
      // `--format` is declared by the root command as well, and the subcommand's
      // copy of a colliding value-name is not what commander hands to this action:
      // `tnt review --format json` used to arrive with no format at all, so the
      // JSON review output was unreachable from the command line. Read whichever
      // of the two actually holds a value, and refuse a value no format explains.
      const requestedFormat = options.format ?? program.opts().format;
      const { unsupportedReviewFormat } = await import("./reviewFormat.js");
      if (unsupportedReviewFormat(requestedFormat) !== null) {
        handleValidationErrors([
          {
            code: "INVALID_REVIEW_FORMAT",
            message: t("cli.unsupportedFormat", {
              value: requestedFormat,
              command: "review",
              expected: "text, json",
            }),
          },
        ]);
      }
      const { review } = await import("./review.js");
      await review({ ...options, format: requestedFormat });
    });
}
