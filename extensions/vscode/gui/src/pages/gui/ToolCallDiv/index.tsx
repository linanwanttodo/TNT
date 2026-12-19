import { ArrowRightIcon } from "@heroicons/react/24/outline";
import { ToolCallState } from "core";
import { BuiltInToolNames } from "core/tools/builtIn";
import { useState } from "react";
import {
  AgentAvatar,
  WorkflowIcon,
  isSubagentToolName,
} from "../../../components/icons/AgentAvatar";
import { useAppSelector } from "../../../redux/hooks";
import { RootState } from "../../../redux/store";
import { collectEditedFilesFromStates } from "../../../util/collectEditedFiles";
import FunctionSpecificToolCallDiv from "./FunctionSpecificToolCallDiv";
import { FsApprovalPreview } from "./FsApprovalPreview";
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

    // Subagent-spawning tools carry the agent's avatar (role hashed from
    // its type/name); the workflow tool carries the fork icon. The future
    // workflow panel reuses the same components for its chips/rows.
    if (isSubagentToolName(functionName)) {
      const args = (toolCallState.parsedArgs ?? {}) as Record<string, unknown>;
      const agentName =
        [args.subagent_type, args.agent, args.name, args.description].find(
          (value): value is string =>
            typeof value === "string" && value.length > 0,
        ) ?? functionName;
      return (
        <ToolCallDisplay
          avatar={
            functionName?.toLowerCase() === "workflow" ? (
              <WorkflowIcon size={20} />
            ) : (
              <AgentAvatar name={agentName} size={22} />
            )
          }
          tool={tool}
          toolCallState={toolCallState}
          historyIndex={historyIndex}
        >
          {genericOutput(toolCallState)}
        </ToolCallDisplay>
      );
    }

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
              {toolCallState.status === "generated" &&
                toolCallState.policy === "allowedWithPermission" && (
                  <>
                    {/* Outside the collapsed card body, next to the
                        approve/reject buttons: no blind fs approval. */}
                    <FsApprovalPreview toolCallState={toolCallState} />
                    <ToolPermissionActions
                      toolCallId={toolCallState.toolCallId}
                    />
                  </>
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
      {toolCallState.status === "generated" &&
        toolCallState.policy === "allowedWithPermission" && (
          <>
            <FsApprovalPreview toolCallState={toolCallState} />
            <ToolPermissionActions toolCallId={toolCallState.toolCallId} />
          </>
        )}
    </div>
  ));
}
