/**
 * Pure helpers for generating a commit message from a git diff.
 * No editor imports here so the logic stays unit-testable.
 */

/** Default cap for the diff sent to the model, in characters. */
export const DEFAULT_MAX_DIFF_CHARS = 24000;

export interface TruncatedDiff {
  /** Diff text that will be sent to the model. */
  text: string;
  /** True when part of the diff was dropped to fit the cap. */
  truncated: boolean;
  /** Total characters in the original diff. */
  originalChars: number;
  /** File sections kept / present, when the diff could be split per file. */
  keptFiles: number;
  totalFiles: number;
}

/**
 * Cap a unified diff at `maxChars`. Whole per-file sections are kept in
 * order; a single oversized section is cut at a line boundary. The caller
 * is responsible for telling the user (and the model) when truncation
 * happened, using the returned flags.
 */
export function truncateDiff(diff: string, maxChars: number): TruncatedDiff {
  const cap = Math.max(0, Math.floor(maxChars));
  const sections = splitDiffByFile(diff);
  const totalFiles = sections.length;

  if (diff.length <= cap) {
    return {
      text: diff,
      truncated: false,
      originalChars: diff.length,
      keptFiles: totalFiles,
      totalFiles,
    };
  }

  const kept: string[] = [];
  let used = 0;
  for (const section of sections) {
    if (used + section.length <= cap) {
      kept.push(section);
      used += section.length;
      continue;
    }
    // First section that does not fit whole: keep a line-aligned prefix
    // when there is meaningful room left, then stop.
    const room = cap - used;
    if (room > 200) {
      kept.push(cutAtLineBoundary(section, room));
    }
    break;
  }

  // A diff with no `diff --git` headers is one section; the loop above
  // already handled it, but guard against an empty result.
  const text = kept.length > 0 ? kept.join("") : cutAtLineBoundary(diff, cap);

  return {
    text,
    truncated: true,
    originalChars: diff.length,
    keptFiles: kept.length,
    totalFiles,
  };
}

function splitDiffByFile(diff: string): string[] {
  const sections: string[] = [];
  let start = 0;
  const marker = "\ndiff --git ";
  let idx = diff.indexOf(marker, start);
  while (idx !== -1) {
    sections.push(diff.slice(start, idx + 1));
    start = idx + 1;
    idx = diff.indexOf(marker, start);
  }
  sections.push(diff.slice(start));
  return sections.filter((s) => s.length > 0);
}

function cutAtLineBoundary(text: string, maxChars: number): string {
  if (text.length <= maxChars) {
    return text;
  }
  const cut = text.lastIndexOf("\n", maxChars);
  return cut > 0 ? text.slice(0, cut + 1) : text.slice(0, maxChars);
}

export type DiffSource = "staged" | "workingTree";

export interface CommitMessagePromptOptions {
  /** Diff text, already truncated if needed. */
  diff: string;
  /** Whether the diff was truncated before being passed in. */
  truncated: boolean;
  /** Where the diff came from. */
  source: DiffSource;
  /** Follow the Conventional Commits format. */
  conventionalCommits: boolean;
  /**
   * Language for the message, as a human-readable name or locale tag
   * (for example "zh-cn" or "English"). Empty means English.
   */
  language: string;
  /** Current branch name, when known. */
  branch?: string;
  /** Paths changed, used as a compact summary alongside the diff. */
  changedFiles?: string[];
}

export interface CommitMessagePrompt {
  system: string;
  user: string;
}

export function buildCommitMessagePrompt(
  options: CommitMessagePromptOptions,
): CommitMessagePrompt {
  const language = options.language.trim() || "English";
  const style = options.conventionalCommits
    ? [
        "Use the Conventional Commits format: <type>(<optional scope>): <description>.",
        "Pick the type from feat, fix, docs, style, refactor, perf, test, build, ci, chore, revert.",
        "Keep the subject line at most 72 characters, in the imperative mood, with no trailing period.",
        'Add a body only when the change needs explanation: a blank line after the subject, then short bullet lines starting with "- ".',
      ]
    : [
        "Write a short subject line of at most 72 characters, in the imperative mood, with no trailing period.",
        'Add a body only when the change needs explanation: a blank line after the subject, then short bullet lines starting with "- ".',
      ];

  const system = [
    "You write git commit messages from a diff.",
    `Write the commit message in ${language}.`,
    ...style,
    "Base the message only on what the diff shows. Do not invent changes, files, or issue numbers.",
    "Reply with the commit message itself and nothing else: no preamble, no explanation, no code fences, no quotes around it.",
  ].join("\n");

  const userParts: string[] = [];
  userParts.push(
    options.source === "staged"
      ? "Diff of the staged changes:"
      : "Diff of the working tree changes (nothing is staged yet):",
  );
  if (options.branch) {
    userParts.push(`Branch: ${options.branch}`);
  }
  if (options.changedFiles && options.changedFiles.length > 0) {
    userParts.push(
      `Changed files (${
        options.changedFiles.length
      }):\n${options.changedFiles.join("\n")}`,
    );
  }
  if (options.truncated) {
    userParts.push(
      "Note: the diff below was truncated because it is large. Summarize the visible changes and do not claim details that are not shown.",
    );
  }
  userParts.push("```diff\n" + options.diff + "\n```");

  return { system, user: userParts.join("\n\n") };
}

/** Minimal model shape needed for resolution; the real type is richer. */
export interface CommitModelCandidate {
  title?: string;
  model?: string;
}

export type CommitModelSource =
  /** Named explicitly in the `models.commitMessage` setting. */
  | "setting"
  /** Picked for the commit-message role in the model settings page. */
  | "role"
  /** Nothing configured: the selected chat model is used instead. */
  | "chatFallback";

export interface ResolvedCommitModel<T extends CommitModelCandidate> {
  model: T;
  source: CommitModelSource;
  /**
   * Set when the setting named a model that could not be found; the
   * resolved model is then the role/chat fallback and the caller should
   * surface this instead of silently using a different model.
   */
  unmatchedSetting?: string;
}

/**
 * Resolution order: the model named in the `models.commitMessage`
 * setting (matched by title, then by model id, across the commit-message
 * and chat model lists), then the model selected for the commit-message
 * role, then the selected chat model.
 */
export function resolveCommitModel<T extends CommitModelCandidate>(args: {
  settingValue: string | undefined | null;
  commitMessageModels: readonly T[];
  selectedCommitMessageModel: T | null | undefined;
  chatModels: readonly T[];
  selectedChatModel: T | null | undefined;
}): ResolvedCommitModel<T> | null {
  const wanted = args.settingValue?.trim();
  let unmatchedSetting: string | undefined;

  if (wanted) {
    const pool = [...args.commitMessageModels, ...args.chatModels];
    const match =
      pool.find((m) => m.title === wanted) ??
      pool.find((m) => m.model === wanted);
    if (match) {
      return { model: match, source: "setting" };
    }
    unmatchedSetting = wanted;
  }

  if (args.selectedCommitMessageModel) {
    return {
      model: args.selectedCommitMessageModel,
      source: "role",
      unmatchedSetting,
    };
  }

  if (args.selectedChatModel) {
    return {
      model: args.selectedChatModel,
      source: "chatFallback",
      unmatchedSetting,
    };
  }

  return null;
}

export type ExistingInputStrategy = "replace" | "append" | "cancel";

/**
 * Combine the generated message with whatever is already in the input
 * box. Returns null when the user chose to cancel.
 */
export function applyGeneratedMessage(
  existing: string,
  generated: string,
  strategy: ExistingInputStrategy,
): string | null {
  const next = generated.trim();
  if (strategy === "cancel") {
    return null;
  }
  if (strategy === "append" && existing.trim().length > 0) {
    return `${existing.replace(/\s+$/, "")}\n\n${next}`;
  }
  return next;
}

/**
 * Strip wrappers a model may add despite instructions: code fences,
 * a leading "Commit message:" label, and surrounding quotes.
 */
export function cleanGeneratedMessage(raw: string): string {
  let text = raw.trim();

  const fence = text.match(/^```[^\n]*\n([\s\S]*?)\n?```$/);
  if (fence) {
    text = fence[1].trim();
  }

  text = text.replace(/^commit message\s*:\s*/i, "").trim();

  if (
    text.length >= 2 &&
    ((text.startsWith('"') && text.endsWith('"')) ||
      (text.startsWith("'") && text.endsWith("'")))
  ) {
    const inner = text.slice(1, -1).trim();
    // Only unwrap when the quotes wrap the whole message, not when the
    // subject itself legitimately starts/ends with a quoted fragment.
    if (!inner.includes("\n")) {
      text = inner;
    }
  }

  return text.trim();
}
