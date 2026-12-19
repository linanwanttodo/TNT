import { ArrowRightIcon } from "@heroicons/react/24/outline";
import { ToolCallState } from "core";
import { BuiltInToolNames } from "core/tools/builtIn";
import { useState } from "react";
import { useAppSelector } from "../../../redux/hooks";
import { RootState } from "../../../redux/store";
import { collectEditedFilesFromStates } from "../../../util/collectEditedFiles";
import { ChildToolCalls } from "./ChildToolCalls";
import FunctionSpecificToolCallDiv from "./FunctionSpecificToolCallDiv";
import { GroupedToolCallHeader } from "./GroupedToolCallHeader";
import { McpAppRenderer } from "./MCPAppRenderer";
import { SimpleToolCallUI } from "./SimpleToolCallUI";
import { ToolCallDisplay } from "./ToolCallDisplay";
import { ToolPermissionActions } from "./ToolPermissionActions";
import { getIconByName, getStatusIcon } from "./utils";

interface ToolCallDivProps {
  toolCallStates: ToolCallState[];
  historyIndex: number;
}

function genericOutput(toolCallState: ToolCallState) {
  const items =
    toolCallState.output?.filter(
      (item) => !item.hidden && item.content?.trim(),
    ) ?? [];
  if (!items.length) {
    return null;
  }
  return (
    <pre className="agent-tool-output">
      {items.map((item) => item.content).join("\n")}
    </pre>
  );
}

export function ToolCallDiv({
  toolCallStates,
  historyIndex,
}: ToolCallDivProps) {
  const [open, setOpen] = useState(false);
  const availableTools = useAppSelector(
    (state: RootState) => state.config.config.tools,
  );

  if (!toolCallStates?.length) return null;

  const isStreamingComplete = toolCallStates.every(
    (toolCall) => toolCall.status !== "generating",
  );

  const shouldShowGroupedUI = toolCallStates.length > 0 && isStreamingComplete;

  const renderToolCall = (toolCallState: ToolCallState) => {
    const tool = availableTools.find(
      (tool) => toolCallState.toolCall.function?.name === tool.function.name,
    );
    const functionName = toolCallState.toolCall.function?.name;
    const icon =
      functionName && tool?.toolCallIcon
        ? getIconByName(tool.toolCallIcon)
        : undefined;

    if (toolCallState.mcpUiState) {
      return (
        <ToolCallDisplay
          icon={getStatusIcon(toolCallState.status)}
          tool={tool}
          toolCallState={toolCallState}
          historyIndex={historyIndex}
        >
          <McpAppRenderer toolCallState={toolCallState} />
        </ToolCallDisplay>
      );
    }

    if (icon) {
      return (
        <SimpleToolCallUI
          tool={tool}
          toolCallState={toolCallState}
          icon={toolCallState.status === "generated" ? ArrowRightIcon : icon}
          historyIndex={historyIndex}
        />
      );
    }

    // Trying this out while it's an experimental feature
    // Obviously missing the truncate and args buttons
    // All the info from args is displayed here
    // But we'd need a nicer place to put the truncate button and the X icon when tool call fails
    if (
      functionName === BuiltInToolNames.SingleFindAndReplace ||
      functionName === BuiltInToolNames.MultiEdit ||
      functionName === BuiltInToolNames.EditExistingFile ||
      functionName === BuiltInToolNames.CreateNewFile
    ) {
      return (
        <div className="flex flex-col">
          <FunctionSpecificToolCallDiv
            toolCallState={toolCallState}
            historyIndex={historyIndex}
          />
        </div>
      );
    }

    return (
      <ToolCallDisplay
        icon={getStatusIcon(toolCallState.status)}
        tool={tool}
        toolCallState={toolCallState}
        historyIndex={historyIndex}
      >
        {functionName !== BuiltInToolNames.RunTerminalCommand && (
          <FunctionSpecificToolCallDiv
            toolCallState={toolCallState}
            historyIndex={historyIndex}
          />
        )}
        {genericOutput(toolCallState)}
      </ToolCallDisplay>
    );
  };

  if (shouldShowGroupedUI) {
    return (
      <div className="agent-tool-group">
        <GroupedToolCallHeader
          toolCallStates={toolCallStates}
          editedFiles={collectEditedFilesFromStates(toolCallStates)}
          open={open}
          onToggle={() => setOpen(!open)}
        />
        <div
          className={`agent-tool-group-body transition-all duration-200 ease-in-out ${
            open
              ? "max-h-[50vh] opacity-100"
              : "max-h-0 overflow-hidden opacity-0"
          }`}
        >
          {toolCallStates.map((toolCallState) => (
            <div key={toolCallState.toolCallId}>
              {renderToolCall(toolCallState)}
              {!!toolCallState.childToolCallStates?.length && (
                <ChildToolCalls
                  childToolCallStates={toolCallState.childToolCallStates}
                />
              )}
              {toolCallState.status === "generated" &&
                toolCallState.policy === "allowedWithPermission" && (
                  <ToolPermissionActions
                    toolCallId={toolCallState.toolCallId}
                  />
                )}
            </div>
          ))}
        </div>
      </div>
    );
  }

  return toolCallStates.map((toolCallState) => (
    <div key={toolCallState.toolCallId}>
      {renderToolCall(toolCallState)}
      {!!toolCallState.childToolCallStates?.length && (
        <ChildToolCalls
          childToolCallStates={toolCallState.childToolCallStates}
        />
      )}
      {toolCallState.status === "generated" &&
        toolCallState.policy === "allowedWithPermission" && (
          <ToolPermissionActions toolCallId={toolCallState.toolCallId} />
        )}
    </div>
  ));
}
