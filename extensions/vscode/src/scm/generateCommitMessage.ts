import { ConfigHandler } from "core/config/ConfigHandler";
import { EXTENSION_NAME } from "core/util/constants";
import { renderChatMessage } from "core/util/messageContent";
import * as vscode from "vscode";

import { GitExtension, Repository } from "../otherExtensions/git";
import {
  applyGeneratedMessage,
  buildCommitMessagePrompt,
  cleanGeneratedMessage,
  DEFAULT_MAX_DIFF_CHARS,
  DiffSource,
  ExistingInputStrategy,
  resolveCommitModel,
  truncateDiff,
} from "./commitMessage";

/**
 * Generate a commit message for the Source Control input box from the
 * staged diff (or the working-tree diff when nothing is staged) and fill
 * it in for the user to review and edit. Nothing is committed.
 *
 * The command is contributed to the `scm/title` menu, where VS Code shows
 * it as a button in the Source Control view title. The argument it receives
 * there is not a stable repository handle, so the repository is resolved
 * from the git extension API instead.
 */
export async function generateCommitMessage(
  configHandler: ConfigHandler,
  arg?: unknown,
): Promise<void> {
  const repository = await resolveRepository(arg);
  if (!repository) {
    void vscode.window.showErrorMessage(
      "TNT: no git repository found. Open a folder that is a git repository, then try again.",
    );
    return;
  }

  const settings = vscode.workspace.getConfiguration(EXTENSION_NAME);
  const maxDiffChars =
    settings.get<number>("commitMessage.maxDiffChars") ??
    DEFAULT_MAX_DIFF_CHARS;

  let diff: string;
  let source: DiffSource;
  try {
    diff = await repository.diff(true);
    source = "staged";
    if (!diff.trim()) {
      diff = await repository.diff(false);
      source = "workingTree";
    }
  } catch (e) {
    void vscode.window.showErrorMessage(
      `TNT: could not read the git diff: ${errorText(e)}`,
    );
    return;
  }

  if (!diff.trim()) {
    const untracked = repository.state.workingTreeChanges.length;
    void vscode.window.showInformationMessage(
      untracked > 0
        ? "TNT: the only changes are untracked files, which have no diff yet. Stage them first, then generate a commit message."
        : "TNT: no staged or working-tree changes to describe. Make a change first, then generate a commit message.",
    );
    return;
  }

  const { config } = await configHandler.loadConfig();
  if (!config) {
    void vscode.window.showErrorMessage(
      "TNT: configuration is not loaded yet. Open the TNT panel once, then try again.",
    );
    return;
  }

  const resolved = resolveCommitModel({
    settingValue: settings.get<string>("models.commitMessage"),
    commitMessageModels: config.modelsByRole.commitMessage ?? [],
    selectedCommitMessageModel:
      config.selectedModelByRole.commitMessage ?? null,
    chatModels: config.modelsByRole.chat ?? [],
    selectedChatModel: config.selectedModelByRole.chat ?? null,
  });

  if (!resolved) {
    void vscode.window.showErrorMessage(
      "TNT: no model is configured. Add a chat model in TNT settings first.",
    );
    return;
  }

  const truncated = truncateDiff(diff, maxDiffChars);
  const changedFiles = changedFilePaths(diff);
  const language =
    settings.get<string>("commitMessage.language")?.trim() ||
    vscode.env.language;
  const prompt = buildCommitMessagePrompt({
    diff: truncated.text,
    truncated: truncated.truncated,
    source,
    conventionalCommits:
      settings.get<boolean>("commitMessage.conventionalCommits") ?? true,
    language,
    branch: repository.state.HEAD?.name,
    changedFiles,
  });

  const notes: string[] = [];
  if (resolved.unmatchedSetting) {
    notes.push(
      `the model named in the "tnt.models.commitMessage" setting ("${resolved.unmatchedSetting}") was not found, so "${resolved.model.title}" was used instead`,
    );
  } else if (resolved.source === "chatFallback") {
    notes.push(
      `no commit-message model is configured, so the chat model "${resolved.model.title}" was used (pick one under Settings > Models, or set "tnt.models.commitMessage")`,
    );
  }
  if (source === "workingTree") {
    notes.push("nothing is staged, so the working-tree diff was used");
  }
  if (truncated.truncated) {
    notes.push(
      `the diff was truncated from ${truncated.originalChars} to ${truncated.text.length} characters (${truncated.keptFiles} of ${truncated.totalFiles} files included)`,
    );
  }

  let generated: string;
  try {
    generated = await vscode.window.withProgress(
      {
        location: vscode.ProgressLocation.Notification,
        title: `TNT: generating commit message with ${resolved.model.title}…`,
        cancellable: true,
      },
      async (_progress, token) => {
        const abort = new AbortController();
        const subscription = token.onCancellationRequested(() => abort.abort());
        try {
          const response = await resolved.model.chat(
            [
              { role: "system", content: prompt.system },
              { role: "user", content: prompt.user },
            ],
            abort.signal,
            { maxTokens: 2048 },
          );
          return cleanGeneratedMessage(renderChatMessage(response));
        } finally {
          subscription.dispose();
        }
      },
    );
  } catch (e) {
    if (isAbortError(e)) {
      void vscode.window.showInformationMessage(
        "TNT: commit message generation cancelled.",
      );
    } else {
      void vscode.window.showErrorMessage(
        `TNT: commit message generation failed: ${errorText(e)}`,
      );
    }
    return;
  }

  if (!generated) {
    void vscode.window.showErrorMessage(
      `TNT: the model "${resolved.model.title}" returned an empty commit message. Nothing was filled in.`,
    );
    return;
  }

  const existing = repository.inputBox.value;
  let strategy: ExistingInputStrategy = "replace";
  if (existing.trim().length > 0) {
    const choice = await vscode.window.showWarningMessage(
      "TNT: the commit message box already has text. Replace it with the generated message, or append below it?",
      { modal: true },
      "Replace",
      "Append",
    );
    if (!choice) {
      return;
    }
    strategy = choice === "Append" ? "append" : "replace";
  }

  const next = applyGeneratedMessage(existing, generated, strategy);
  if (next === null) {
    return;
  }
  repository.inputBox.value = next;

  const noteText = notes.length > 0 ? ` Note: ${notes.join("; ")}.` : "";
  void vscode.window.showInformationMessage(
    `TNT: commit message filled in from the ${
      source === "staged" ? "staged" : "working-tree"
    } diff. Review and edit it before committing.${noteText}`,
  );
}

async function resolveRepository(
  arg: unknown,
): Promise<Repository | undefined> {
  const extension = vscode.extensions.getExtension<GitExtension>("vscode.git");
  if (!extension) {
    return undefined;
  }
  if (!extension.isActive) {
    try {
      await extension.activate();
    } catch {
      return undefined;
    }
  }

  let repositories: Repository[];
  try {
    repositories = extension.exports.getAPI(1).repositories;
  } catch {
    return undefined;
  }
  if (repositories.length === 0) {
    return undefined;
  }
  if (repositories.length === 1) {
    return repositories[0];
  }

  // The menu argument may carry a root uri; match it when it does.
  const argRoot = rootUriFromArg(arg);
  if (argRoot) {
    const match = repositories.find(
      (repo) => repo.rootUri.toString() === argRoot,
    );
    if (match) {
      return match;
    }
  }

  const selected = repositories.find((repo) => repo.ui.selected);
  if (selected) {
    return selected;
  }

  const activeUri = vscode.window.activeTextEditor?.document.uri;
  if (activeUri) {
    const containing = repositories
      .filter((repo) => {
        const active = activeUri.toString();
        const root = repo.rootUri.toString().replace(/\/$/, "");
        return active === root || active.startsWith(root + "/");
      })
      .sort(
        (a, b) => b.rootUri.toString().length - a.rootUri.toString().length,
      )[0];
    if (containing) {
      return containing;
    }
  }

  return repositories[0];
}

function rootUriFromArg(arg: unknown): string | undefined {
  if (!arg || typeof arg !== "object") {
    return undefined;
  }
  const candidate = arg as {
    rootUri?: { toString(): string };
    resourceUri?: { toString(): string };
  };
  if (candidate.rootUri) {
    return candidate.rootUri.toString();
  }
  return undefined;
}

/** Paths from the diff headers, so the summary matches the diff sent. */
function changedFilePaths(diff: string): string[] {
  const paths: string[] = [];
  for (const line of diff.split("\n")) {
    const match = line.match(/^diff --git a\/(.*) b\//);
    if (match) {
      paths.push(match[1]);
    }
  }
  return paths;
}

function errorText(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}

function isAbortError(e: unknown): boolean {
  return (
    e instanceof Error && (e.name === "AbortError" || /abort/i.test(e.message))
  );
}
