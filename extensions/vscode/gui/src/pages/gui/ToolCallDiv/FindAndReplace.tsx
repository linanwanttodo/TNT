import { ChevronDownIcon } from "@heroicons/react/24/outline";
import { ApplyState } from "core";
import { trimEmptyLines } from "core/edit/searchAndReplace/findAndReplaceUtils";
import { executeFindAndReplace } from "core/edit/searchAndReplace/performReplace";
import { EditOperation } from "core/tools/definitions/multiEdit";
import { getLastNPathParts, getUriPathBasename } from "core/util/uri";
import { diffLines } from "diff";
import { useContext, useMemo, useState } from "react";
import { ApplyActions } from "../../../components/StyledMarkdownPreview/StepContainerPreToolbar/ApplyActions";
import { IdeMessengerContext } from "../../../context/IdeMessenger";
import { useTranslation } from "../../../i18n";
import { useAppSelector } from "../../../redux/hooks";
import { selectApplyStateByToolCallId } from "../../../redux/selectors/selectToolCalls";
import { cn } from "../../../util/cn";

interface FindAndReplaceDisplayProps {
  fileUri?: string; // Added during args preprocessing
  newFileContents?: string; // Added during args preprocessing
  editingFileContents?: string; // Added args preprocessing
  relativeFilePath?: string;
  edits: EditOperation[];
  toolCallId: string;
  historyIndex: number;
}

const MAX_SAME_LINES = 2;

function EllipsisLine() {
  return (
    <div className="agent-diff-ellipsis">
      <span className="agent-diff-lineno">⋯</span>
    </div>
  );
}

function DiffLines({
  lines,
  startLine,
  sign,
  className = "",
  signClass = "text-description-muted",
}: {
  lines: string[];
  startLine: number;
  sign: string;
  className?: string;
  signClass?: string;
}) {
  return (
    <>
      {lines.map((line, lineIndex) => {
        const isLastPartLine = lineIndex === lines.length - 1;
        if (line === "" && isLastPartLine) return null;
        return (
          <div key={lineIndex} className={cn("agent-diff-line", className)}>
            <span className="agent-diff-lineno">{startLine + lineIndex}</span>
            <span className={cn("agent-diff-sign", signClass)}>{sign}</span>
            <span className="agent-diff-code">{line}</span>
          </div>
        );
      })}
    </>
  );
}

function DiffStats({ added, removed }: { added: number; removed: number }) {
  if (added === 0 && removed === 0) {
    return null;
  }

  return (
    <span className="agent-diff-stats">
      {added > 0 && <span className="agent-edited-added">+{added}</span>}
      {removed > 0 && <span className="agent-edited-removed">-{removed}</span>}
    </span>
  );
}

export function FindAndReplaceDisplay({
  fileUri,
  newFileContents,
  relativeFilePath,
  editingFileContents,
  edits,
  toolCallId,
}: FindAndReplaceDisplayProps) {
  const { t } = useTranslation();
  const [isExpanded, setIsExpanded] = useState<boolean | undefined>(undefined);
  const ideMessenger = useContext(IdeMessengerContext);
  const applyState: ApplyState | undefined = useAppSelector((state) =>
    selectApplyStateByToolCallId(state, toolCallId),
  );

  const showContent = isExpanded ?? true;
  const config = useAppSelector((state) => state.config.config);

  const displayName = useMemo(() => {
    if (fileUri) {
      return getUriPathBasename(fileUri);
    }
    if (relativeFilePath) {
      return getLastNPathParts(relativeFilePath, 1);
    }
    return "";
  }, [fileUri, relativeFilePath]);

  // Get file content from tool call state instead of reading file
  const currentFileContent = useMemo(() => {
    if (editingFileContents) {
      return editingFileContents;
    }
    if (Array.isArray(edits)) {
      return edits.map((edit) => edit.old_string ?? "").join("\n");
    }
    return "";
  }, [editingFileContents, edits]);

  const startLine = useMemo(() => {
    const firstOld = edits?.[0]?.old_string;
    if (!firstOld) {
      return 1;
    }
    const index = currentFileContent.indexOf(firstOld);
    if (index < 0) {
      return 1;
    }
    return currentFileContent.slice(0, index).split("\n").length;
  }, [currentFileContent, edits]);

  const diffResult = useMemo(() => {
    try {
      let contentsAfterReplace = newFileContents;
      if (typeof contentsAfterReplace === "undefined") {
        // Apply all edits sequentially
        contentsAfterReplace = currentFileContent;
        for (let i = 0; i < edits.length; i++) {
          const {
            old_string: oldString,
            new_string: newString,
            replace_all: replaceAll,
          } = edits[i];
          contentsAfterReplace = executeFindAndReplace(
            contentsAfterReplace,
            oldString,
            newString,
            !!replaceAll,
            i,
          );
        }
      }

      // Generate diff between original and final content
      const diff = diffLines(currentFileContent, contentsAfterReplace);
      return { diff, error: null };
    } catch (error) {
      return {
        diff: null,
        error: error instanceof Error ? error.message : "Unknown error",
      };
    }
  }, [currentFileContent, newFileContents, edits]);

  const diffStats = useMemo(() => {
    if (!diffResult?.diff) {
      return { added: 0, removed: 0 };
    }

    let added = 0;
    let removed = 0;

    diffResult.diff.forEach((part) => {
      const lines = part.value.split("\n");
      // Exclude empty line at the end (similar to DiffLines component logic)
      const lineCount =
        lines[lines.length - 1] === "" ? lines.length - 1 : lines.length;

      if (part.added) {
        added += lineCount;
      } else if (part.removed) {
        removed += lineCount;
      }
    });

    return { added, removed };
  }, [diffResult?.diff]);

  // Unified container component that always renders the same structure
  const renderContainer = (content: React.ReactNode) => (
    <div className="agent-diff-card" data-open={showContent}>
      <div className="agent-diff-head">
        <button
          type="button"
          data-testid="toggle-find-and-replace-diff"
          className="agent-diff-toggle"
          aria-expanded={showContent}
          aria-label={
            showContent ? t("tool.fileCollapse") : t("tool.fileExpand")
          }
          onClick={() => setIsExpanded(!showContent)}
        >
          <ChevronDownIcon
            className={`agent-diff-chevron ${showContent ? "" : "-rotate-90"}`}
            aria-hidden="true"
          />
          <span
            className={`agent-diff-name ${fileUri ? "cursor-pointer hover:underline" : ""}`}
            onClick={(event) => {
              if (!fileUri) {
                return;
              }
              event.stopPropagation();
              ideMessenger.post("openFile", { path: fileUri });
            }}
          >
            {displayName || "..."}
          </span>
          <DiffStats added={diffStats.added} removed={diffStats.removed} />
        </button>

        {applyState && (
          <ApplyActions
            onClickAccept={() => {
              ideMessenger.post(`acceptDiff`, {
                filepath: fileUri,
                streamId: applyState.streamId,
              });
            }}
            onClickReject={() => {
              ideMessenger.post(`rejectDiff`, {
                filepath: fileUri,
                streamId: applyState.streamId,
              });
            }}
            disableManualApply={true}
            applyState={applyState}
          />
        )}
      </div>
      {showContent ? content : null}
    </div>
  );

  if (diffResult?.error) {
    return (
      <div className="text-description mt-2 px-3">{t("tool.notFound")}</div>
    );
  }

  if (
    !diffResult?.diff ||
    (diffResult.diff.length === 1 &&
      !diffResult.diff[0].added &&
      !diffResult.diff[0].removed)
  ) {
    return renderContainer(
      <div className="agent-diff-empty">{t("tool.noChanges")}</div>,
    );
  }

  let oldLine = startLine;
  let newLine = startLine;

  return renderContainer(
    <div
      className={`${config?.ui?.showChatScrollbar ? "thin-scrollbar" : "no-scrollbar"} agent-diff-body scroll-container overflow-auto`}
    >
      <pre
        className={`agent-diff-pre ${config?.ui?.codeWrap ? "whitespace-pre-wrap" : "whitespace-pre"}`}
      >
        {diffResult.diff?.map((part, index) => {
          if (part.removed) {
            const lines = part.value.split("\n");
            const lineCount =
              lines[lines.length - 1] === "" ? lines.length - 1 : lines.length;
            const start = oldLine;
            oldLine += lineCount;
            return (
              <DiffLines
                key={index}
                lines={lines}
                startLine={start}
                sign="-"
                className="agent-diff-line-removed"
                signClass="text-error"
              />
            );
          } else if (part.added) {
            const lines = part.value.split("\n");
            const lineCount =
              lines[lines.length - 1] === "" ? lines.length - 1 : lines.length;
            const start = newLine;
            newLine += lineCount;
            return (
              <DiffLines
                key={index}
                lines={lines}
                startLine={start}
                sign="+"
                className="agent-diff-line-added"
                signClass="text-success"
              />
            );
          } else {
            const isFirst = index === 0;
            const isLast = index === diffResult.diff.length - 1;
            const lines = part.value.split("\n");
            const showStartEllipsis = isFirst && lines.length > MAX_SAME_LINES;
            const showEndEllipsis = isLast && lines.length > MAX_SAME_LINES;
            const showMiddleEllipses =
              !isFirst && !isLast && lines.length > MAX_SAME_LINES * 2 + 1;

            let startLines = showStartEllipsis
              ? lines.slice(-MAX_SAME_LINES)
              : showMiddleEllipses || showEndEllipsis
                ? lines.slice(0, MAX_SAME_LINES)
                : lines;
            startLines = trimEmptyLines({ lines: startLines, fromEnd: false });
            let endLines = showMiddleEllipses
              ? lines.slice(-MAX_SAME_LINES)
              : [];
            endLines = trimEmptyLines({ lines: endLines, fromEnd: true });

            const skippedStart = lines.length - startLines.length;
            const startLineNo = oldLine;
            const endLineNo =
              newLine + (lines.length - endLines.length - skippedStart);

            oldLine += lines.length;
            newLine += lines.length;

            return (
              <div key={index}>
                {showStartEllipsis && <EllipsisLine />}
                <DiffLines
                  lines={startLines}
                  startLine={startLineNo}
                  sign=" "
                />
                {showMiddleEllipses && <EllipsisLine />}
                <DiffLines lines={endLines} startLine={endLineNo} sign=" " />
                {showEndEllipsis && <EllipsisLine />}
              </div>
            );
          }
        })}
      </pre>
    </div>,
  );
}
