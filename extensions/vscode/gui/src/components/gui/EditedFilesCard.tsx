import { CodeBracketIcon } from "@heroicons/react/24/outline";
import { useContext, useState } from "react";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { useTranslation } from "../../i18n";
import { EditedFile, editedFileTotals } from "../../util/collectEditedFiles";

interface EditedFilesCardProps {
  files: EditedFile[];
}

function basename(path: string): string {
  const parts = path.split(/[\\/]/).filter(Boolean);
  return parts[parts.length - 1] ?? path;
}

export function EditedFilesCard({ files }: EditedFilesCardProps) {
  const { t } = useTranslation();
  const [expanded, setExpanded] = useState(false);
  const ideMessenger = useContext(IdeMessengerContext);

  if (!files.length) {
    return null;
  }

  const totals = editedFileTotals(files);

  return (
    <div className="agent-edited-card">
      <div className="agent-edited-head">
        {files.length === 1
          ? t("edited.file")
          : t("edited.files", { count: files.length })}
      </div>

      <ul className="agent-edited-list">
        {files.map((file) => (
          <li key={file.path} className="agent-edited-row">
            <button
              type="button"
              className="agent-edited-file"
              title={file.path}
              onClick={() => ideMessenger.post("openFile", { path: file.path })}
            >
              <CodeBracketIcon
                className="agent-edited-icon"
                aria-hidden="true"
              />
              <span className="agent-edited-name">{basename(file.path)}</span>
            </button>
            <span className="agent-edited-stats">
              {file.added > 0 && (
                <span className="agent-edited-added">+{file.added}</span>
              )}
              {file.removed > 0 && (
                <span className="agent-edited-removed">-{file.removed}</span>
              )}
            </span>
          </li>
        ))}
      </ul>

      <button
        type="button"
        className="agent-edited-footer"
        aria-expanded={expanded}
        onClick={() => setExpanded(!expanded)}
      >
        <span>{t("edited.viewChanges")}</span>
        <span className="agent-edited-stats">
          <span className="agent-edited-added">+{totals.added}</span>
          <span className="agent-edited-removed">-{totals.removed}</span>
        </span>
      </button>

      {expanded && (
        <div className="agent-edited-diffs">
          {files.map((file) => (
            <div key={file.path} className="agent-edited-diff">
              <div className="agent-edited-diff-path">{file.path}</div>
              <pre className="agent-edited-diff-body">
                {file.diff.map((line, index) => (
                  <div
                    key={index}
                    className={`agent-edited-diff-line agent-edited-diff-${line.type}`}
                  >
                    <span className="agent-edited-diff-sign">
                      {line.type === "added"
                        ? "+"
                        : line.type === "removed"
                          ? "-"
                          : " "}
                    </span>
                    <span>{line.line}</span>
                  </div>
                ))}
              </pre>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
