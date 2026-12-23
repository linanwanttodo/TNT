import * as child_process from "child_process";
import * as fs from "fs";
import * as util from "util";

import { Tool, ToolRunContext } from "core/tools/types.js";
import { workspaceRoot as currentWorkspaceRoot } from "core/util/workspaceScope.js";

import {
  envOrScaledOutputChars,
  truncateOutputFromEnd,
} from "../utils/truncateOutput.js";

// Output truncation defaults
const DEFAULT_DIFF_MAX_CHARS = 50000;

function getDiffMaxChars(contextWindow?: number): number {
  return envOrScaledOutputChars(
    process.env.TNT_DIFF_MAX_OUTPUT_LENGTH,
    DEFAULT_DIFF_MAX_CHARS,
    contextWindow,
  );
}

// Array form without a shell for both git calls; the command words are
// constants and the repo path goes through the cwd option, never the argv.
const execFilePromise = util.promisify(child_process.execFile);

export const viewDiffTool: Tool = {
  name: "Diff",
  displayName: "Diff",
  description: "View all uncommitted changes in the git repository",
  parameters: {
    type: "object",
    properties: {
      path: {
        type: "string",
        description:
          "The path to the git repository (defaults to current directory)",
      },
    },
  },
  readonly: true,
  isBuiltIn: true,
  interruptible: "never",
  preprocess: async (args) => {
    return {
      args,
      preview: [
        {
          type: "text",
          content: "Will show git diff",
        },
      ],
    };
  },
  run: async (
    args: { path?: string },
    context?: ToolRunContext,
  ): Promise<string> => {
    try {
      const repoPath = args.path || currentWorkspaceRoot();
      if (!fs.existsSync(repoPath)) {
        return `Error: Path does not exist: ${repoPath}`;
      }

      try {
        await execFilePromise("git", ["rev-parse", "--is-inside-work-tree"], {
          cwd: repoPath,
        });
      } catch {
        return `Error: The specified path is not a git repository: ${repoPath}`;
      }

      const { stdout, stderr } = await execFilePromise("git", ["diff"], {
        cwd: repoPath,
      });

      if (stderr) {
        return `Error executing git diff: ${stderr}`;
      }

      if (!stdout.trim()) {
        return "No changes detected in the git repository.";
      }

      const maxChars = getDiffMaxChars(context?.contextWindow);
      const { output: truncatedOutput } = truncateOutputFromEnd(
        stdout,
        maxChars,
        "diff output",
      );

      return `Git diff for repository at ${repoPath}:\n\n${truncatedOutput}`;
    } catch (error) {
      return `Error running git diff: ${
        error instanceof Error ? error.message : String(error)
      }`;
    }
  },
};
