import { getLocale, t } from "core/i18n/index.js";
import { formatToolArgument } from "core/tools/formatters.js";
import { spillToolOutput } from "core/tools/toolOutput.js";
import {
  aggregateToolCalls,
  formatToolAggregateParts,
} from "core/util/toolAggregation.js";
import { Box, Text, type DOMElement } from "ink";
import React, {
  memo,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from "react";

import type { ToolCallState } from "../../../../../core/index.js";
import { getToolDisplayName } from "../../tools/registry.js";
import { markLayoutDirty } from "../hooks/layoutDirty.js";
import { useBlink } from "../hooks/useBlink.js";
import { useClickRegion } from "../hooks/useClickRegion.js";
import { claudeGlyphs } from "../symbols.js";
import { useTheme, type Theme } from "../theme/tokens.js";
import { useToolOutputExpanded } from "../toolOutputFold.js";
import { sanitizeTerminalText } from "../utils/terminalTextSafety.js";

import { DESCRIPTION_KEYS, describeFullInput } from "./toolCallInput.js";
import {
  getDiffSummary,
  isDiffContent,
  parseDiffLines,
  separateDiffAndNotes,
  ToolDiffView,
} from "./ToolDiffView.js";
import {
  omittedOutputHint,
  planOutput,
  savedToolOutputPath,
} from "./toolOutputPreview.js";
import { ToolResultBlock } from "./ToolResultBlock.js";

/** Shell tools read as `$ command`. */
const SHELL_TOOLS = new Set([
  "bash",
  "shell",
  "terminal",
  "exec",
  "powershell",
]);

export function isShellTool(displayName: string): boolean {
  return SHELL_TOOLS.has(displayName.toLowerCase());
}

export interface ToolItemDisplayProps {
  toolState: ToolCallState;
  isFirst?: boolean;
  defaultExpanded?: boolean;
}

export interface ToolDotStyle {
  glyph: string;
  color: string;
  dim: boolean;
}

/**
 * The dot and colour that report a tool call's state. A queued call waits as
 * a dim dot, a running one wears the assistant colour and blinks, a clean exit
 * turns green, a failure red, and a cancellation fades back to the dim spine.
 */
export function toolDotStyle(
  status: ToolCallState["status"],
  activeTheme: Theme,
): ToolDotStyle {
  const { filledDot } = claudeGlyphs();
  switch (status) {
    case "done":
      return {
        glyph: filledDot,
        color: activeTheme.status.success,
        dim: false,
      };
    case "errored":
      return {
        glyph: filledDot,
        color: activeTheme.status.error,
        dim: false,
      };
    case "canceled":
      return {
        glyph: filledDot,
        color: activeTheme.text.subtle,
        dim: true,
      };
    case "calling":
      // A running call blinks gray and white; the base colour is the off half.
      return {
        glyph: filledDot,
        color: activeTheme.text.subtle,
        dim: false,
      };
    case "generated":
    case "generating":
    default:
      return {
        glyph: filledDot,
        color: activeTheme.text.subtle,
        dim: true,
      };
  }
}

/** Only an executing call animates; a queued or finished dot stays still. */
export function toolDotIsLive(status: ToolCallState["status"]): boolean {
  return status === "calling";
}

/** The dot colour for this frame: the live blink alternates owner colours. */
function toolDotColor(
  dot: ToolDotStyle,
  live: boolean,
  blinkVisible: boolean,
  activeTheme: Theme,
): string {
  if (!live) {
    return dot.color;
  }
  return blinkVisible ? activeTheme.text.primary : activeTheme.text.subtle;
}

/**
 * The dot glyph. The blink no longer removes it: a running call alternates
 * gray and white so the line keeps its shape instead of the dot blinking out.
 */
export function toolDotGlyph(style: ToolDotStyle, _visible: boolean): string {
  return style.glyph;
}

function isTerminalStatus(status: ToolCallState["status"]): boolean {
  return status === "done" || status === "errored" || status === "canceled";
}

/** One short, single-line description of a tool call's subject. */
function describeCall(toolName: string, args: any): string {
  if (!args || typeof args !== "object") {
    return "";
  }

  let value: unknown;
  for (const key of DESCRIPTION_KEYS) {
    if (key in args) {
      value = (args as Record<string, unknown>)[key];
      break;
    }
  }
  if (value === undefined) {
    const first = Object.values(args)[0];
    value = first;
  }
  if (value === undefined || value === null) {
    return "";
  }

  const text = typeof value === "string" ? value : String(value);
  const firstLine = text.split("\n")[0].trim();
  const formatted = formatToolArgument(firstLine);
  return formatted.length > 100 ? `${formatted.slice(0, 100)}...` : formatted;
}

/**
 * The amount of work a finished call produced, in the few words the reference
 * CLI puts after the arrow. A tool that has nothing worth saying gets no
 * summary rather than a generic "done".
 */
function summarizeResult(
  toolName: string,
  status: ToolCallState["status"],
  output: string,
): string | undefined {
  if (status !== "done" || !output) {
    return undefined;
  }

  const name = toolName.toLowerCase();
  const lines = output.length === 0 ? 0 : output.split("\n").length;

  if (name === "read" || name === "read_file" || name === "readfile") {
    return `${lines} ${lines === 1 ? "line" : "lines"}`;
  }
  if (name === "glob" || name === "list" || name === "listfiles") {
    const entries = output.split("\n").filter((line) => line.trim()).length;
    return `${entries} ${entries === 1 ? "entry" : "entries"}`;
  }
  if (["search", "grep", "searchcode", "ripgrep"].includes(name)) {
    const matches = output.split("\n").filter((line) => line.trim()).length;
    return `${matches} ${matches === 1 ? "match" : "matches"}`;
  }
  if (["edit", "write", "multiedit", "applypatch", "patch"].includes(name)) {
    if (isDiffContent(output)) {
      const summary = getDiffSummary(parseDiffLines(output));
      if (summary.additions > 0 || summary.deletions > 0) {
        return `+${summary.additions} -${summary.deletions}`;
      }
    }
    return "updated";
  }

  return undefined;
}

/** `0.1s` below a minute, then `1m 30s`, then `1h 2m 3s`. */
function formatDuration(ms: number): string {
  const seconds = Math.max(0, ms) / 1000;
  if (seconds < 60) {
    return `${seconds.toFixed(1)}s`;
  }

  const totalSeconds = Math.floor(seconds);
  const minutes = Math.floor(totalSeconds / 60);
  const remainder = totalSeconds % 60;
  if (minutes < 60) {
    return `${minutes}m ${remainder}s`;
  }

  return `${Math.floor(minutes / 60)}h ${minutes % 60}m ${remainder}s`;
}

/**
 * One tool call: a two-column dot gutter, then the name and its subject, with
 * the output indented underneath. Clicking the call folds or unfolds the
 * output; a finished call folds itself so the transcript settles on its own.
 */
export const ToolItemDisplay = memo<ToolItemDisplayProps>(
  ({ toolState, defaultExpanded = false }) => {
    const activeTheme = useTheme();
    const toolName = toolState.toolCall.function.name;
    const args = toolState.parsedArgs;
    const dot = toolDotStyle(toolState.status, activeTheme);
    const live = toolDotIsLive(toolState.status);
    const blinkVisible = useBlink(live);
    const dotGlyph = toolDotGlyph(dot, blinkVisible);
    // Gray on the off half, white on the on half, so a running call reads as
    // alive without the dot disappearing from the line.
    const dotColor = toolDotColor(dot, live, blinkVisible, activeTheme);
    const displayName = getToolDisplayName(toolName);
    const description = sanitizeTerminalText(describeCall(toolName, args));
    const rawOutput = useMemo(
      () =>
        sanitizeTerminalText(
          toolState.output?.length
            ? toolState.output.map((item) => item.content).join("\n")
            : "",
        ),
      [toolState.output],
    );
    // A failed call with no captured output still has to say what happened.
    const output =
      rawOutput ||
      (toolState.status === "errored" ? t("tool.executionFailed") : "");
    const summary = summarizeResult(toolName, toolState.status, output);
    const shell = isShellTool(displayName);
    const fullInput = sanitizeTerminalText(describeFullInput(shell, args));

    const terminal = isTerminalStatus(toolState.status);
    const panelRef = useRef<DOMElement>(null);
    // The reference CLI owns the fold on ctrl+o; a click keeps its per-block
    // override and the global sets the default.
    const globalExpanded = useToolOutputExpanded();
    const [override, setOverride] = useState<boolean | null>(
      defaultExpanded ? true : null,
    );
    const expanded = override ?? (globalExpanded || !terminal);
    const [durationMs, setDurationMs] = useState<number | null>(null);
    const [spilledPath, setSpilledPath] = useState<string | null>(null);
    const spilledOutput = useRef<string | null>(null);
    const wasTerminal = useRef(terminal);
    const startedAt = useRef<number | null>(null);
    const endedAt = useRef<number | null>(null);

    // A finished call folds its output without a second click. A call opened
    // later in a resumed session starts folded, since no clock was observed.
    useEffect(() => {
      if (terminal && !wasTerminal.current) {
        setOverride(false);
      }
      wasTerminal.current = terminal;
    }, [terminal]);

    useEffect(() => {
      if (!terminal && startedAt.current === null) {
        startedAt.current = Date.now();
      }
      if (
        terminal &&
        startedAt.current !== null &&
        endedAt.current === null &&
        durationMs === null
      ) {
        endedAt.current = Date.now();
        setDurationMs(endedAt.current - startedAt.current);
      }
    }, [terminal, durationMs]);

    useClickRegion(panelRef, () => {
      setOverride(!(override ?? (globalExpanded || !terminal)));
    });

    // Folding, unfolding and adding the duration row change this panel's height
    // without rendering the ScrollView that clips it. Tell the viewport so the
    // new height is measured and the live tail stays pinned to the bottom.
    useLayoutEffect(() => {
      markLayoutDirty();
    }, [expanded, durationMs]);

    const hasDiff = isDiffContent(output);
    const { notes, diff } = hasDiff
      ? separateDiffAndNotes(output)
      : { notes: "", diff: "" };

    const preview = useMemo(
      () =>
        planOutput(output, {
          expanded,
          keepTail: toolState.status === "errored",
        }),
      [output, expanded, toolState.status],
    );
    const existingSavedPath = savedToolOutputPath(rawOutput);
    const savedPath = existingSavedPath ?? spilledPath;

    // A finished output past the ceiling keeps its whole text in a file, so
    // the omitted-lines notice can name a path the reader can open with Read.
    useEffect(() => {
      if (!expanded || !terminal || preview.hiddenBelow <= 0 || !rawOutput) {
        return;
      }
      if (existingSavedPath || spilledOutput.current === rawOutput) {
        return;
      }
      spilledOutput.current = rawOutput;
      setSpilledPath(spillToolOutput(toolName, rawOutput) ?? null);
    }, [
      expanded,
      terminal,
      preview.hiddenBelow,
      rawOutput,
      existingSavedPath,
      toolName,
    ]);

    const duration =
      durationMs === null ? undefined : formatDuration(durationMs);
    const toggleHint =
      preview.hiddenAbove > 0
        ? t("diff.earlierLines", {
            count: preview.hiddenAbove,
            line: preview.hiddenAbove === 1 ? t("diff.line") : t("diff.lines"),
          })
        : expanded && output
          ? t("diff.clickToCollapse")
          : "";

    const titleRow = (
      <Text wrap="truncate-end">
        {shell && description ? (
          <>
            <Text color={activeTheme.text.secondary}>$ </Text>
            <Text color={activeTheme.text.primary}>{description}</Text>
          </>
        ) : (
          <>
            <Text bold color={activeTheme.accent}>
              {displayName}
            </Text>
            {description ? (
              <Text color={activeTheme.text.secondary}>: {description}</Text>
            ) : null}
          </>
        )}
        {summary ? (
          <Text color={activeTheme.text.subtle}> · {summary}</Text>
        ) : null}
        {duration ? (
          <Text color={activeTheme.tool.hint}> · ({duration})</Text>
        ) : null}
      </Text>
    );

    return (
      <Box ref={panelRef} flexDirection="column" width="100%">
        <Box flexDirection="row" width="100%">
          <Box minWidth={2} flexShrink={0}>
            <Text color={dotColor} dimColor={dot.dim}>
              {dotGlyph}
            </Text>
          </Box>
          <Box flexGrow={1} flexShrink={1} flexBasis={0} minWidth={0}>
            {titleRow}
          </Box>
        </Box>

        {expanded && fullInput ? (
          <ToolResultBlock>
            <Text color={activeTheme.tool.hint}>{fullInput}</Text>
          </ToolResultBlock>
        ) : null}

        {hasDiff ? (
          <ToolResultBlock>
            <Box flexDirection="column">
              {notes ? (
                <Box marginBottom={1}>
                  <Text color={activeTheme.text.secondary}>{notes}</Text>
                </Box>
              ) : null}
              <ToolDiffView
                diffContent={diff}
                expanded={expanded}
                customTheme={activeTheme}
              />
            </Box>
          </ToolResultBlock>
        ) : output ? (
          <ToolResultBlock>
            <Box flexDirection="column">
              {preview.hiddenAbove > 0 ? (
                <Text color={activeTheme.tool.hint}>{toggleHint}</Text>
              ) : null}
              <Text color={activeTheme.tool.output}>
                {preview.lines.join("\n")}
              </Text>
              {preview.hiddenBelow > 0 ? (
                <Text color={activeTheme.tool.hint}>
                  {omittedOutputHint(preview.hiddenBelow, savedPath, terminal)}
                </Text>
              ) : null}
              {preview.hiddenAbove === 0 && expanded ? (
                <Text color={activeTheme.tool.hint}>{toggleHint}</Text>
              ) : null}
            </Box>
          </ToolResultBlock>
        ) : null}
      </Box>
    );
  },
);

ToolItemDisplay.displayName = "ToolItemDisplay";

/** Thinking that leads a tool run, merged into its aggregate line. */
export interface ToolGroupThinking {
  /** Reasoning text, shown when the group is expanded. */
  text?: string;
  hasThinking?: boolean;
  thinkingMs?: number | null;
  /** Start of a still-streaming thought; the line ticks its duration. */
  thinkingStartAt?: number | null;
  thinkingActive?: boolean;
}

export interface ToolGroupDisplayProps {
  toolStates: ToolCallState[];
  thinking?: ToolGroupThinking;
}

const ACTIVE_STATUSES = new Set(["generating", "generated", "calling"]);

/**
 * A run of tool calls as one aggregate line, the reference shape:
 * `Thought for 3m 36s, read 1 file, listed 1 directory, ran 20 shell
 * commands · 1 failed`, with the failure count in red. Counting and
 * phrasing live in core so the GUI line reads identically.
 *
 * While calls run, the line stays present-tense with live counts and the
 * active (and failed) calls keep their own rows underneath, so what is
 * executing — and what just broke — is never hidden by the fold. Finished
 * calls wait behind a click (or ctrl+o), which reveals every row with its
 * path/command and result summary, plus the thinking text.
 *
 * A single call with no thinking keeps its plain row; there is nothing to
 * aggregate and the command itself is the information.
 */
export const ToolGroupDisplay = memo<ToolGroupDisplayProps>(
  ({ toolStates, thinking }) => {
    const activeTheme = useTheme();
    const globalExpanded = useToolOutputExpanded();
    const [override, setOverride] = useState<boolean | null>(null);
    const expanded = override ?? globalExpanded;
    const panelRef = useRef<DOMElement>(null);
    const [now, setNow] = useState(() => Date.now());
    const thinkingStartAt = thinking?.thinkingStartAt ?? null;
    const ticking = !!thinking?.thinkingActive && thinkingStartAt !== null;

    useEffect(() => {
      if (!ticking) {
        return;
      }
      const timer = setInterval(() => setNow(Date.now()), 1000);
      return () => clearInterval(timer);
    }, [ticking]);

    useClickRegion(panelRef, () => {
      setOverride(!expanded);
      markLayoutDirty();
    });

    useLayoutEffect(() => {
      markLayoutDirty();
    }, [expanded]);

    if (!toolStates || toolStates.length === 0) {
      return null;
    }

    const hasThinking =
      !!thinking?.hasThinking || !!thinking?.text?.trim() || ticking;
    if (toolStates.length === 1 && !hasThinking) {
      return <ToolItemDisplay toolState={toolStates[0]} />;
    }

    const zh = getLocale() === "zh-CN";
    const parts = formatToolAggregateParts(aggregateToolCalls(toolStates), {
      locale: zh ? "zh" : "en",
      hasThinking,
      thinkingActive: !!thinking?.thinkingActive,
      thinkingMs:
        ticking && thinkingStartAt !== null
          ? Math.max(0, now - thinkingStartAt)
          : (thinking?.thinkingMs ?? null),
    });
    const main = parts.filter(
      (part) => part.kind === "thinking" || part.kind === "category",
    );
    const tail = parts.filter(
      (part) => part.kind === "failed" || part.kind === "canceled",
    );
    const joiner = zh ? "，" : ", ";

    const visibleStates = expanded
      ? toolStates
      : toolStates.filter(
          (state) =>
            ACTIVE_STATUSES.has(state.status) || state.status === "errored",
        );

    return (
      <Box ref={panelRef} flexDirection="column" width="100%">
        <Box paddingLeft={2}>
          <Text color={activeTheme.text.secondary} italic>
            {main.map((part) => part.text).join(joiner)}
            {tail.map((part) => (
              <Text
                key={part.kind}
                color={
                  part.kind === "failed"
                    ? activeTheme.status.error
                    : activeTheme.status.warning
                }
              >
                {` · ${part.text}`}
              </Text>
            ))}
            {expanded ? null : (
              <Text color={activeTheme.tool.hint}>
                {zh ? " · 点击展开" : " · click to expand"}
              </Text>
            )}
          </Text>
        </Box>
        {expanded && thinking?.text?.trim() ? (
          <Box paddingLeft={2} flexDirection="column">
            {sanitizeTerminalText(thinking.text)
              .split("\n")
              .map((line, index) => (
                <Text
                  key={`thought-${index}`}
                  color={activeTheme.text.secondary}
                  italic
                >
                  {line === "" ? " " : line}
                </Text>
              ))}
          </Box>
        ) : null}
        {visibleStates.map((state, index) => (
          <ToolItemDisplay
            key={state.toolCallId || `tool-${index}`}
            toolState={state}
            defaultExpanded={expanded}
          />
        ))}
      </Box>
    );
  },
);

ToolGroupDisplay.displayName = "ToolGroupDisplay";
