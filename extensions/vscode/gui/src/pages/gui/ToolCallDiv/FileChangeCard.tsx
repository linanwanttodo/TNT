import {
  ChevronRightIcon,
  CodeBracketIcon,
  DocumentPlusIcon,
  XMarkIcon,
} from "@heroicons/react/24/outline";
import { ApplyState } from "core";
import { diffLines } from "diff";
import { useContext, useMemo, useState } from "react";
import { IdeMessengerContext } from "../../../context/IdeMessenger";
import { CopyIconButton } from "../../../components/gui/CopyIconButton";
import { ApplyActions } from "../../../components/StyledMarkdownPreview/StepContainerPreToolbar/ApplyActions";

interface FileChangeCardProps {
  filepath: string;
  changes: string;
  mode: "edit" | "create";
  applyState?: ApplyState;
}

type DiffRow = { type: "added" | "removed" | "same"; line: string };

const PLACEHOLDER =
  /(\.\.\.\s*(existing|rest|unchanged|other)\s+code|^\s*(\/\/|#|<!--)\s*\.\.\.)/i;

function computeRows(
  changes: string,
  applyState: ApplyState | undefined,
): { rows: DiffRow[]; added: number; removed: number } {
  if (applyState?.originalFileContent && applyState.fileContent) {
    const rows: DiffRow[] = [];
    let added = 0;
    let removed = 0;
    for (const part of diffLines(
      applyState.originalFileContent,
      applyState.fileContent,
    )) {
      const lines = part.value.split("\n");
      const count =
        lines[lines.length - 1] === "" ? lines.length - 1 : lines.length;
      for (const line of lines.slice(0, count)) {
        if (part.added) {
          added++;
          rows.push({ type: "added", line });
        } else if (part.removed) {
          removed++;
          rows.push({ type: "removed", line });
        } else {
          rows.push({ type: "same", line });
        }
      }
    }
    return { rows, added, removed };
  }

  const rows: DiffRow[] = [];
  let added = 0;
  for (const line of changes.split("\n")) {
    if (PLACEHOLDER.test(line)) {
      rows.push({ type: "same", line });
      continue;
    }
    if (line.trim() === "") {
      continue;
    }
    added++;
    rows.push({ type: "added", line });
  }
  return { rows, added, removed: 0 };
}

export function FileChangeCard({
  filepath,
  changes,
  mode,
  applyState,
}: FileChangeCardProps) {
  const [open, setOpen] = useState(false);
  const ideMessenger = useContext(IdeMessengerContext);
  const { rows, added, removed } = useMemo(
    () => computeRows(changes, applyState),
    [changes, applyState],
  );

  if (!filepath) {
    return null;
  }

  return (
    <div className="agent-file-card" data-open={open}>
      <div className="agent-file-card-head">
        <button
          type="button"
          className="agent-file-card-toggle"
          aria-expanded={open}
          aria-label={open ? "Collapse file changes" : "Expand file changes"}
          onClick={() => setOpen((value) => !value)}
        >
          <ChevronRightIcon className="agent-tool-chevron h-3.5 w-3.5 flex-shrink-0" />
          {mode === "create" ? (
            <DocumentPlusIcon className="agent-file-card-icon" />
          ) : (
            <CodeBracketIcon className="agent-file-card-icon" />
          )}
          <span className="agent-file-card-path" title={filepath}>
            {filepath}
          </span>
          <span className="agent-edited-stats">
            <span className="agent-edited-added">+{added}</span>
            {removed > 0 && (
              <span className="agent-edited-removed">-{removed}</span>
            )}
          </span>
        </button>
        <div className="agent-tool-actions">
          {changes && (
            <CopyIconButton
              text={changes}
              clipboardIconClassName="h-3.5 w-3.5"
              checkIconClassName="h-3.5 w-3.5 text-green-400"
            />
          )}
          {applyState?.status === "streaming" && (
            <button
              type="button"
              className="agent-tool-action"
              data-testid="apply-cancel-button"
              aria-label="Cancel applying"
              onClick={() =>
                ideMessenger.post("rejectDiff", {
                  filepath: applyState.filepath,
                  streamId: applyState.streamId,
                })
              }
            >
              <XMarkIcon className="h-3.5 w-3.5" />
            </button>
          )}
          {applyState && (
            <ApplyActions
              onClickAccept={() =>
                ideMessenger.post("acceptDiff", {
                  filepath: applyState.filepath,
                  streamId: applyState.streamId,
                })
              }
              onClickReject={() =>
                ideMessenger.post("rejectDiff", {
                  filepath: applyState.filepath,
                  streamId: applyState.streamId,
                })
              }
              applyState={applyState}
            />
          )}
        </div>
      </div>

      {open && (
        <pre className="agent-file-card-body">
          {rows.map((row, index) => (
            <div
              key={index}
              className={`agent-edited-diff-line agent-edited-diff-${row.type}`}
            >
              <span className="agent-edited-diff-sign">
                {row.type === "added"
                  ? "+"
                  : row.type === "removed"
                    ? "-"
                    : " "}
              </span>
              <span>{row.line}</span>
            </div>
          ))}
        </pre>
      )}
    </div>
  );
}
