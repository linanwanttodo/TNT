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
import { getIconByName, getStatusIcon, type ToolGroupThinking } from "./utils";

interface ToolCallDivProps {
  toolCallStates: ToolCallState[];
  historyIndex: number;
  /**
   * Per-state history indexes when the group aggregates several history
   * entries; defaults to `historyIndex` for every call.
   */
  historyIndexes?: number[];
  /** Thinking that leads this run, merged into the summary line. */
  thinking?: ToolGroupThinking;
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
  historyIndexes,
  thinking,
}: ToolCallDivProps) {
  const [open, setOpen] = useState(false);
  const availableTools = useAppSelector(
    (state: RootState) => state.config.config.tools,
  );

  if (!toolCallStates?.length) return null;

  const renderToolCall = (toolCallState: ToolCallState, index: number) => {
    const stateHistoryIndex = historyIndexes?.[index] ?? historyIndex;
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
          historyIndex={stateHistoryIndex}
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
          historyIndex={stateHistoryIndex}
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
          historyIndex={stateHistoryIndex}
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
            historyIndex={stateHistoryIndex}
          />
        </div>
      );
    }

    return (
      <ToolCallDisplay
        icon={getStatusIcon(toolCallState.status)}
        tool={tool}
        toolCallState={toolCallState}
        historyIndex={stateHistoryIndex}
      >
        {functionName !== BuiltInToolNames.RunTerminalCommand && (
          <FunctionSpecificToolCallDiv
            toolCallState={toolCallState}
            historyIndex={stateHistoryIndex}
          />
        )}
        {genericOutput(toolCallState)}
      </ToolCallDisplay>
    );
  };

  // The run always collapses to one aggregate line, including while calls
  // are still generating or running: the counts in the header are the live
  // ones, and the per-call rows (path, command, result) sit behind it.
  // Permission prompts stay outside the fold; a call waiting on the user
  // must never hide behind a collapsed summary.
  const pendingPermission = toolCallStates.filter(
    (toolCallState) =>
      toolCallState.status === "generated" &&
      toolCallState.policy === "allowedWithPermission",
  );

  return (
    <div className="agent-tool-group">
      <GroupedToolCallHeader
        toolCallStates={toolCallStates}
        editedFiles={collectEditedFilesFromStates(toolCallStates)}
        thinking={thinking}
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
        {thinking?.text?.trim() && (
          <div className="agent-thinking-content agent-group-thinking">
            {thinking.text}
          </div>
        )}
        {toolCallStates.map((toolCallState, index) => (
          <div key={toolCallState.toolCallId}>
            {renderToolCall(toolCallState, index)}
          </div>
        ))}
      </div>
      {pendingPermission.map((toolCallState) => (
        <div key={toolCallState.toolCallId}>
          {/* Outside the collapsed card body, next to the approve/reject
              buttons: no blind fs approval. */}
          <FsApprovalPreview toolCallState={toolCallState} />
          <ToolPermissionActions toolCallId={toolCallState.toolCallId} />
        </div>
      ))}
    </div>
  );
}
