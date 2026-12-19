import { ArrowRightIcon } from "@heroicons/react/24/outline";
import { ToolCallState } from "core";
import { BuiltInToolNames } from "core/tools/builtIn";
import { useState } from "react";
import { useAppSelector } from "../../../redux/hooks";
import { RootState } from "../../../redux/store";
import { collectEditedFilesFromStates } from "../../../util/collectEditedFiles";
import { AskQuestionHistoryCard } from "./AskQuestionCard";
import FunctionSpecificToolCallDiv from "./FunctionSpecificToolCallDiv";
import { GroupedToolCallHeader } from "./GroupedToolCallHeader";
import { McpAppRenderer } from "./MCPAppRenderer";
import { SimpleToolCallUI } from "./SimpleToolCallUI";
import { isSubagentToolName, SubagentToolRow } from "./SubagentToolRow";
import { TodoToolCard } from "./TodoToolCard";
import { stripTodoPayload } from "./todoPayload";
import { ToolCallDisplay } from "./ToolCallDisplay";
import { ToolPermissionActions } from "./ToolPermissionActions";
import { getIconByName, getStatusIcon } from "./utils";

/**
 * Tools whose card is the point of the call — a todo list the user tracks
 * progress against, a question awaiting an answer. They render outside
 * the collapsed tool group so they stay visible.
 */
const PINNED_TOOL_NAMES = new Set(["Todo", "AskQuestion"]);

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
      {items.map((item) => stripTodoPayload(item.content)).join("\n")}
    </pre>
  );
}

function GroupedToolCalls({
  toolCallStates,
  renderToolCall,
}: {
  toolCallStates: ToolCallState[];
  renderToolCall: (toolCallState: ToolCallState) => React.ReactNode;
}) {
  const [open, setOpen] = useState(false);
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
                <ToolPermissionActions toolCallId={toolCallState.toolCallId} />
              )}
          </div>
        ))}
      </div>
    </div>
  );
}

export function ToolCallDiv({
  toolCallStates,
  historyIndex,
}: ToolCallDivProps) {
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

  const renderWithPermission = (toolCallState: ToolCallState) => (
    <div key={toolCallState.toolCallId}>
      {renderToolCall(toolCallState)}
      {toolCallState.status === "generated" &&
        toolCallState.policy === "allowedWithPermission" && (
          <ToolPermissionActions toolCallId={toolCallState.toolCallId} />
        )}
    </div>
  );

  if (!shouldShowGroupedUI) {
    return toolCallStates.map(renderWithPermission);
  }

  // Pinned cards (Todo, AskQuestion) stay visible in place; the runs of
  // ordinary calls between them collapse into groups as before.
  const segments: Array<
    | { kind: "pinned"; state: ToolCallState }
    | { kind: "group"; states: ToolCallState[] }
  > = [];
  for (const toolCallState of toolCallStates) {
    const name = toolCallState.toolCall.function?.name;
    if (name !== undefined && PINNED_TOOL_NAMES.has(name)) {
      segments.push({ kind: "pinned", state: toolCallState });
    } else {
      const last = segments[segments.length - 1];
      if (last?.kind === "group") {
        last.states.push(toolCallState);
      } else {
        segments.push({ kind: "group", states: [toolCallState] });
      }
    }
  }

  return segments.map((segment, index) =>
    segment.kind === "pinned" ? (
      renderWithPermission(segment.state)
    ) : (
      <GroupedToolCalls
        key={`group-${index}`}
        toolCallStates={segment.states}
        renderToolCall={renderToolCall}
      />
    ),
  );
}
