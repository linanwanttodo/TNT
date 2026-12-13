import { Tool, ToolCallState } from "core";
import { useContext, useMemo } from "react";
import { CopyIconButton } from "../../../components/gui/CopyIconButton";
import { openContextItem } from "../../../components/mainInput/belowMainInput/ContextItemsPeek";
import { IdeMessengerContext } from "../../../context/IdeMessenger";
import { ToolCallStatusMessage } from "./ToolCallStatusMessage";
import { toolCallStateToContextItems } from "./utils";
import { ToolTruncateHistoryIcon } from "./ToolTruncateHistoryIcon";

interface ToolCallDisplayProps {
  children: React.ReactNode;
  icon: React.ReactNode;
  tool: Tool | undefined;
  toolCallState: ToolCallState;
  historyIndex: number;
}

export function ToolCallDisplay({
  tool,
  toolCallState,
  children,
  icon,
  historyIndex,
}: ToolCallDisplayProps) {
  const ideMessenger = useContext(IdeMessengerContext);
  const shownContextItems = useMemo(() => {
    const contextItems = toolCallStateToContextItems(toolCallState);
    return contextItems.filter((item) => !item.hidden);
  }, [toolCallState]);

  const isClickable = shownContextItems.length > 0;
  const command = (toolCallState.parsedArgs as { command?: string })?.command;
  const copyText = [
    command,
    ...(toolCallState.output ?? []).map((item) => item.content),
  ]
    .filter(Boolean)
    .join("\n\n");

  function handleClick() {
    if (shownContextItems.length > 0) {
      openContextItem(shownContextItems[0], ideMessenger);
    }
  }
  return (
    <div className="agent-tool-card my-1 flex flex-col">
      <div className="agent-tool-card-head flex flex-row items-start justify-between gap-1.5">
        <div
          className="flex flex-row items-start justify-between gap-1.5"
          data-status={toolCallState.status}
        >
          <div
            className={`flex min-w-0 flex-row items-center gap-2 transition-colors duration-200 ease-in-out ${
              isClickable ? "hover:text-foreground cursor-pointer" : ""
            }`}
            onClick={isClickable ? handleClick : undefined}
          >
            {command ? (
              <span className="agent-tool-prompt" aria-hidden="true">
                &gt;_
              </span>
            ) : (
              <div className="mt-[1px] h-4 w-4 flex-shrink-0 font-semibold">
                {icon}
              </div>
            )}
            {tool?.faviconUrl && (
              <img src={tool.faviconUrl} className="h-4 w-4 rounded-sm" />
            )}
            <ToolCallStatusMessage tool={tool} toolCallState={toolCallState} />
          </div>
        </div>
        <div className="agent-tool-actions">
          {copyText && (
            <CopyIconButton
              text={copyText}
              clipboardIconClassName="h-3.5 w-3.5"
              checkIconClassName="h-3.5 w-3.5 text-green-400"
            />
          )}
          {!!toolCallState.output?.length && (
            <ToolTruncateHistoryIcon historyIndex={historyIndex} />
          )}
        </div>
      </div>
      <div className="agent-tool-card-body">{children}</div>
    </div>
  );
}
