import { XMarkIcon } from "@heroicons/react/24/outline";
import { NodeViewProps } from "@tiptap/react";
import { ContextItemWithId } from "core";
import { ctxItemToRifWithContents } from "core/commands/util";
import { useContext } from "react";
import { IdeMessengerContext } from "../../../../../context/IdeMessenger";
import FileIcon from "../../../../FileIcon";
import { NodeViewWrapper } from "../../components/NodeViewWrapper";

/**
 * A highlighted selection added to the composer renders as a compact chip
 * ("pom.xml (19-22)"), like Cursor, instead of the full selected code.
 */
export const CodeBlockPreview = ({
  node,
  deleteNode,
  selected,
}: NodeViewProps) => {
  const item: ContextItemWithId = node.attrs.item;
  const ideMessenger = useContext(IdeMessengerContext);

  const handleTitleClick = (e: React.MouseEvent) => {
    e.stopPropagation();

    if (item.id.providerTitle === "file" && item.uri?.value) {
      ideMessenger.post("showFile", {
        filepath: item.uri.value,
      });
    } else if (item.id.providerTitle === "code") {
      const rif = ctxItemToRifWithContents(item, true);
      void ideMessenger.ide.showLines(
        rif.filepath,
        rif.range.start.line,
        rif.range.end.line,
      );
    } else {
      ideMessenger.post("showVirtualFile", {
        content: item.content,
        name: item.name,
      });
    }
  };

  return (
    <NodeViewWrapper>
      <div
        className={`agent-context-chip ${selected ? "agent-context-chip-selected" : ""}`}
        onClick={handleTitleClick}
        title={item.description || item.name}
      >
        <span className="agent-context-chip-icon" aria-hidden="true">
          <FileIcon filename={item.name} height="14px" width="14px" />
        </span>
        <span className="agent-context-chip-label">{item.name}</span>
        <button
          type="button"
          className="agent-context-chip-remove"
          aria-label={`Remove ${item.name}`}
          onClick={(e) => {
            e.stopPropagation();
            deleteNode();
          }}
        >
          <XMarkIcon className="h-3 w-3" />
        </button>
      </div>
    </NodeViewWrapper>
  );
};
