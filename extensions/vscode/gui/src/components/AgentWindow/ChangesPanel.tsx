import type {
  GitChangesResult,
  GitFileChange,
  GitScope,
} from "core/git/changesShared";
import { filterByScope, summarizeChanges } from "core/git/changesShared";
import { useCallback, useContext, useEffect, useMemo, useState } from "react";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { useAppSelector } from "../../redux/hooks";

const SCOPES: { id: GitScope; label: string }[] = [
  { id: "uncommitted", label: "Uncommitted" },
  { id: "staged", label: "Staged" },
  { id: "unstaged", label: "Unstaged" },
];

function statusLabel(file: GitFileChange): string {
  if (file.indexStatus === "?") {
    return "U";
  }
  const code =
    file.worktreeStatus !== " " ? file.worktreeStatus : file.indexStatus;
  return code === " " ? "M" : code;
}

function isStaged(file: GitFileChange): boolean {
  return file.indexStatus !== " " && file.indexStatus !== "?";
}

function hasUnstaged(file: GitFileChange): boolean {
  return file.worktreeStatus !== " " || file.indexStatus === "?";
}

/**
 * Right-rail Changes tab: real `git status` from the host, scope filter,
 * click-to-diff in VS Code, and stage/unstage/revert executed by git.
 * Revert asks for inline confirmation first.
 */
export default function ChangesPanel({
  workspaceDirectory,
}: {
  workspaceDirectory?: string;
}) {
  const ideMessenger = useContext(IdeMessengerContext);
  const isStreaming = useAppSelector((state) => state.session.isStreaming);
  const [result, setResult] = useState<GitChangesResult | null>(null);
  const [scope, setScope] = useState<GitScope>("uncommitted");
  const [error, setError] = useState<string | null>(null);
  const [busyPath, setBusyPath] = useState<string | null>(null);
  const [confirmRevert, setConfirmRevert] = useState<string | null>(null);

  const refresh = useCallback(async () => {
    const response = await ideMessenger.request("git/changes", {
      workspaceDirectory,
    });
    if (response.status === "error") {
      setError(response.error);
      return;
    }
    setError(null);
    setResult(response.content);
  }, [ideMessenger, workspaceDirectory]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  // A finished turn may have edited files; refresh when streaming stops.
  useEffect(() => {
    if (!isStreaming) {
      void refresh();
    }
  }, [isStreaming, refresh]);

  const visible = useMemo(
    () => (result ? filterByScope(result.files, scope) : []),
    [result, scope],
  );
  const summary = useMemo(() => summarizeChanges(visible), [visible]);

  const act = async (
    message: "git/stage" | "git/unstage" | "git/revert",
    filePath: string,
  ) => {
    setBusyPath(filePath);
    try {
      const response = await ideMessenger.request(message, {
        workspaceDirectory,
        path: filePath,
      });
      if (response.status === "error") {
        setError(response.error);
      } else {
        setError(null);
        setConfirmRevert(null);
        await refresh();
      }
    } finally {
      setBusyPath(null);
    }
  };

  const openDiff = (file: GitFileChange) => {
    if (!result?.root) {
      return;
    }
    void ideMessenger.request("vscode/openGitDiff", {
      root: result.root,
      path: file.path,
      staged:
        scope === "staged" || (scope === "uncommitted" && !hasUnstaged(file)),
      untracked: file.indexStatus === "?",
    });
  };

  if (!result) {
    return <div className="agent-window-empty">Loading changes…</div>;
  }
  if (!result.root) {
    return (
      <div className="agent-window-empty">
        {result.error ?? "Not a git repository."}
      </div>
    );
  }

  return (
    <div className="agent-window-changes">
      <div
        className="agent-window-scope-row"
        role="tablist"
        aria-label="Change scope"
      >
        {SCOPES.map((s) => (
          <button
            key={s.id}
            type="button"
            role="tab"
            aria-selected={scope === s.id}
            className={
              "agent-window-scope-btn" + (scope === s.id ? " is-active" : "")
            }
            onClick={() => setScope(s.id)}
          >
            {s.label}
          </button>
        ))}
        <button
          type="button"
          className="agent-window-scope-btn agent-window-refresh-btn"
          title="Refresh git status"
          onClick={() => void refresh()}
        >
          Refresh
        </button>
      </div>
      <div className="agent-window-changes-summary">
        {summary.fileCount} file{summary.fileCount === 1 ? "" : "s"}
        {summary.additions > 0 && (
          <span className="agent-window-add"> +{summary.additions}</span>
        )}
        {summary.deletions > 0 && (
          <span className="agent-window-del"> −{summary.deletions}</span>
        )}
        {result.branch && <span> · {result.branch}</span>}
      </div>
      {error && <div className="agent-window-error">{error}</div>}
      {visible.length === 0 && (
        <div className="agent-window-empty">No {scope} changes</div>
      )}
      <div className="agent-window-file-list">
        {visible.map((file) => (
          <div key={file.path} className="agent-window-file-row">
            <button
              type="button"
              className="agent-window-file-main"
              title={`${file.path} — open diff`}
              onClick={() => openDiff(file)}
            >
              <span className="agent-window-file-status">
                {statusLabel(file)}
              </span>
              <span className="agent-window-file-path">{file.path}</span>
              <span className="agent-window-file-counts">
                {file.binary ? (
                  "binary"
                ) : (
                  <>
                    {file.stagedAdditions + file.unstagedAdditions > 0 && (
                      <span className="agent-window-add">
                        +{file.stagedAdditions + file.unstagedAdditions}
                      </span>
                    )}{" "}
                    {file.stagedDeletions + file.unstagedDeletions > 0 && (
                      <span className="agent-window-del">
                        −{file.stagedDeletions + file.unstagedDeletions}
                      </span>
                    )}
                  </>
                )}
              </span>
            </button>
            <span className="agent-window-file-actions">
              {hasUnstaged(file) && (
                <button
                  type="button"
                  disabled={busyPath === file.path}
                  title="Stage file (git add)"
                  onClick={() => void act("git/stage", file.path)}
                >
                  Stage
                </button>
              )}
              {isStaged(file) && (
                <button
                  type="button"
                  disabled={busyPath === file.path}
                  title="Unstage file (git restore --staged)"
                  onClick={() => void act("git/unstage", file.path)}
                >
                  Unstage
                </button>
              )}
              {confirmRevert === file.path ? (
                <>
                  <button
                    type="button"
                    className="is-danger"
                    disabled={busyPath === file.path}
                    title={
                      file.indexStatus === "?"
                        ? "Delete this untracked file"
                        : "Discard staged and unstaged changes"
                    }
                    onClick={() => void act("git/revert", file.path)}
                  >
                    Confirm revert
                  </button>
                  <button type="button" onClick={() => setConfirmRevert(null)}>
                    Cancel
                  </button>
                </>
              ) : (
                <button
                  type="button"
                  disabled={busyPath === file.path}
                  title="Revert file changes"
                  onClick={() => setConfirmRevert(file.path)}
                >
                  Revert
                </button>
              )}
            </span>
          </div>
        ))}
      </div>
    </div>
  );
}
