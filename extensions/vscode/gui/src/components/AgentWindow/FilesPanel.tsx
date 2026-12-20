import { useCallback, useContext, useEffect, useState } from "react";
import { IdeMessengerContext } from "../../context/IdeMessenger";

interface Entry {
  name: string;
  path: string;
  isDirectory: boolean;
}

/**
 * Right-rail Files tab: a lightweight workspace browser (one directory
 * level at a time, real fs listing from the host). Clicking a file opens
 * it in the VS Code editor; it is not an in-panel editor.
 */
export default function FilesPanel({
  workspaceDirectory,
}: {
  workspaceDirectory?: string;
}) {
  const ideMessenger = useContext(IdeMessengerContext);
  const [dir, setDir] = useState("");
  const [root, setRoot] = useState<string | null>(null);
  const [entries, setEntries] = useState<Entry[]>([]);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(
    async (nextDir: string) => {
      const response = await ideMessenger.request("workspace/listFiles", {
        workspaceDirectory,
        dir: nextDir,
      });
      if (response.status === "error") {
        setError(response.error);
        return;
      }
      setError(response.content.error ?? null);
      setRoot(response.content.root);
      setEntries(response.content.entries);
      setDir(nextDir);
    },
    [ideMessenger, workspaceDirectory],
  );

  useEffect(() => {
    void load("");
  }, [load]);

  const parent = dir.includes("/") ? dir.slice(0, dir.lastIndexOf("/")) : "";

  return (
    <div className="agent-window-files">
      <div className="agent-window-files-path">
        {dir ? (
          <button type="button" onClick={() => void load(parent)}>
            ← {dir}
          </button>
        ) : (
          <span>
            {root ? root.split(/[/\\]/).filter(Boolean).pop() : "Files"}
          </span>
        )}
      </div>
      {error && <div className="agent-window-error">{error}</div>}
      <div className="agent-window-file-list">
        {entries.map((entry) => (
          <button
            key={entry.path}
            type="button"
            className="agent-window-file-main agent-window-files-entry"
            title={entry.path}
            onClick={() => {
              if (entry.isDirectory) {
                void load(entry.path);
              } else if (root) {
                void ideMessenger.post("showFile", {
                  filepath: `${root}/${entry.path}`,
                });
              }
            }}
          >
            <span className="agent-window-file-status">
              {entry.isDirectory ? "▸" : "·"}
            </span>
            <span className="agent-window-file-path">{entry.name}</span>
          </button>
        ))}
        {entries.length === 0 && !error && (
          <div className="agent-window-empty">Empty directory</div>
        )}
      </div>
    </div>
  );
}
