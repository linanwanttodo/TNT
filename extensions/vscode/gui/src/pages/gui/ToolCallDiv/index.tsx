import { ArrowRightIcon } from "@heroicons/react/24/outline";
import { ToolCallState } from "core";
import { BuiltInToolNames } from "core/tools/builtIn";
import { useState } from "react";
import { WorkflowIcon } from "../../../components/icons/AgentAvatar";
import { useAppSelector } from "../../../redux/hooks";
import { RootState } from "../../../redux/store";
import { collectEditedFilesFromStates } from "../../../util/collectEditedFiles";
import { AskQuestionHistoryCard } from "./AskQuestionCard";
import { ChildToolCalls } from "./ChildToolCalls";
import FunctionSpecificToolCallDiv from "./FunctionSpecificToolCallDiv";
import { FsApprovalPreview } from "./FsApprovalPreview";
import { GroupedToolCallHeader } from "./GroupedToolCallHeader";
import { McpAppRenderer } from "./MCPAppRenderer";
import { SimpleToolCallUI } from "./SimpleToolCallUI";
import { isSubagentToolName, SubagentToolRow } from "./SubagentToolRow";
import { TodoToolCard } from "./TodoToolCard";
import { stripTodoPayload } from "./todoPayload";
import { ToolCallDisplay } from "./ToolCallDisplay";
import { ToolPermissionActions } from "./ToolPermissionActions";
import { getIconByName, getStatusIcon, type ToolGroupThinking } from "./utils";

/**
 * Tools whose card is the point of the call — a todo list the user tracks
 * progress against, a question awaiting an answer. They render outside
 * the collapsed tool group so they stay visible.
 */
const PINNED_TOOL_NAMES = new Set(["Todo", "AskQuestion"]);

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
      {items.map((item) => stripTodoPayload(item.content)).join("\n")}
    </pre>
  );
}

function GroupedToolCalls({
  toolCallStates,
  renderToolCall,
  thinking,
}: {
  toolCallStates: Array<{ state: ToolCallState; index: number }>;
  renderToolCall: (
    toolCallState: ToolCallState,
    index: number,
  ) => React.ReactNode;
  thinking?: ToolGroupThinking;
}) {
  const [open, setOpen] = useState(false);
  // Permission prompts stay outside the fold; a call waiting on the user
  // must never hide behind a collapsed summary.
  const pendingPermission = toolCallStates.filter(
    ({ state }) =>
      state.status === "generated" && state.policy === "allowedWithPermission",
  );
  const states = toolCallStates.map(({ state }) => state);
  // A Code script's inner call can also be waiting on the user; keep the
  // group body visible while a child prompt is open so it cannot hide
  // behind the collapsed aggregate row.
  const pendingChildPermission = states.some((state) =>
    state.childToolCallStates?.some(
      (child) =>
        child.status === "generated" &&
        child.policy === "allowedWithPermission" &&
        !!child.permissionRequestId,
    ),
  );
  const bodyOpen = open || pendingChildPermission;
  return (
    <div className="agent-tool-group">
      <GroupedToolCallHeader
        toolCallStates={states}
        editedFiles={collectEditedFilesFromStates(states)}
        thinking={thinking}
        open={bodyOpen}
        onToggle={() => setOpen(!open)}
      />
      <div
        className={`agent-tool-group-body transition-all duration-200 ease-in-out ${
          bodyOpen
            ? "max-h-[50vh] opacity-100"
            : "max-h-0 overflow-hidden opacity-0"
        }`}
      >
        {thinking?.text?.trim() && (
          <div className="agent-thinking-content agent-group-thinking">
            {thinking.text}
          </div>
        )}
        {toolCallStates.map(({ state, index }) => (
          <div key={state.toolCallId}>
            {renderToolCall(state, index)}
            {!!state.childToolCallStates?.length && (
              <ChildToolCalls childToolCallStates={state.childToolCallStates} />
            )}
          </div>
        ))}
      </div>
      {pendingPermission.map(({ state }) => (
        <div key={state.toolCallId}>
          {/* Outside the collapsed card body, next to the approve/reject
              buttons: no blind fs approval. */}
          <FsApprovalPreview toolCallState={state} />
          <ToolPermissionActions toolCallId={state.toolCallId} />
        </div>
      ))}
    </div>
  );
}

export function ToolCallDiv({
  toolCallStates,
  historyIndex,
  historyIndexes,
  thinking,
}: ToolCallDivProps) {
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

    if (functionName?.toLowerCase() === "workflow") {
      return (
        <ToolCallDisplay
          avatar={<WorkflowIcon size={20} />}
          tool={tool}
          toolCallState={toolCallState}
          historyIndex={stateHistoryIndex}
        >
          {genericOutput(toolCallState)}
        </ToolCallDisplay>
      );
    }

    if (functionName === "Todo") {
      return <TodoToolCard toolCallState={toolCallState} />;
    }

    if (functionName === "AskQuestion") {
      return <AskQuestionHistoryCard toolCallState={toolCallState} />;
    }

    if (isSubagentToolName(functionName)) {
      return <SubagentToolRow toolCallState={toolCallState} />;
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

  const renderWithPermission = (
    toolCallState: ToolCallState,
    index: number,
  ) => (
    <div key={toolCallState.toolCallId}>
      {renderToolCall(toolCallState, index)}
      {!!toolCallState.childToolCallStates?.length && (
        <ChildToolCalls
          childToolCallStates={toolCallState.childToolCallStates}
        />
      )}
      {toolCallState.status === "generated" &&
        toolCallState.policy === "allowedWithPermission" && (
          <>
            <FsApprovalPreview toolCallState={toolCallState} />
            <ToolPermissionActions toolCallId={toolCallState.toolCallId} />
          </>
        )}
    </div>
  );

  // The run always collapses to one aggregate line, including while calls
  // are still generating or running: the counts in the header are the live
  // ones, and the per-call rows (path, command, result) sit behind it.
  // Pinned cards (Todo, AskQuestion) stay visible in place; the runs of
  // ordinary calls between them collapse into groups as before.
  const segments: Array<
    | { kind: "pinned"; state: ToolCallState; index: number }
    | { kind: "group"; items: Array<{ state: ToolCallState; index: number }> }
  > = [];
  for (const [index, toolCallState] of toolCallStates.entries()) {
    const name = toolCallState.toolCall.function?.name;
    if (name !== undefined && PINNED_TOOL_NAMES.has(name)) {
      segments.push({ kind: "pinned", state: toolCallState, index });
    } else {
      const last = segments[segments.length - 1];
      if (last?.kind === "group") {
        last.items.push({ state: toolCallState, index });
      } else {
        segments.push({
          kind: "group",
          items: [{ state: toolCallState, index }],
        });
      }
    }
  }

  const thinkingGroup = segments.findIndex(
    (segment) => segment.kind === "group",
  );
  return segments.map((segment, index) =>
    segment.kind === "pinned" ? (
      renderWithPermission(segment.state, segment.index)
    ) : (
      <GroupedToolCalls
        key={`group-${index}`}
        toolCallStates={segment.items}
        renderToolCall={renderToolCall}
        thinking={index === thinkingGroup ? thinking : undefined}
      />
    ),
  );
}
