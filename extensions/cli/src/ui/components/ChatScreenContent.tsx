import type { AssistantConfig } from "@tnt/sdk";
import type { QuizItemAnswer } from "core/services/QuizService.js";
import React from "react";

import type {
  ActiveCommandInput,
  ActivePermissionRequest,
  ActiveQuizQuestion,
} from "../hooks/useChat.types.js";
import { UserInput } from "../UserInput.js";

import { CommandInputPrompt } from "./CommandInputPrompt.js";
import { QuizPrompt } from "./QuizPrompt.js";
import { SubagentBreadcrumb } from "./SubagentBreadcrumb.js";
import { SubagentBarProvider } from "../contexts/SubagentBarContext.js";
import { SubagentTreeIndicator } from "./SubagentTreeIndicator.js";
import { ToolPermissionSelector } from "./ToolPermissionSelector.js";

interface ChatScreenContentProps {
  /** Context share and session cost, shown centred under the input box. */
  contextReadout?: string;
  activePermissionRequest: ActivePermissionRequest | null;
  activeQuizQuestion: ActiveQuizQuestion | null;
  activeCommandInput: ActiveCommandInput | null;
  handleToolPermissionResponse: (
    requestId: string,
    approved: boolean,
    createPolicy?: boolean,
    stopStream?: boolean,
    forSession?: boolean,
  ) => void;
  handleQuizAnswer: (
    requestId: string,
    answer: string,
    isCustomAnswer?: boolean,
    answers?: QuizItemAnswer[],
  ) => void;
  handleCommandInputAnswer: (requestId: string, value: string) => void;
  handleCommandInputCancel: (requestId: string) => void;
  handleUserMessage: (message: string, imageMap?: Map<string, Buffer>) => void;
  isWaitingForResponse: boolean;
  isCompacting: boolean;
  inputMode: boolean;
  handleInterrupt: () => void;
  assistant?: AssistantConfig;
  wasInterrupted: boolean;
  handleFileAttached: (filePath: string, content: string) => void;
  isInputDisabled: boolean;
  isRemoteMode: boolean;
  onShowEditSelector?: () => void;
  onOpenPalette?: () => void;
  onShowSubagents?: () => void;
  onShowStatusMessage?: (message: string) => void;
  /** Set while a delegated transcript is open. */
  subagentView?: { parentSessionId: string; subagentType: string } | null;
}

export const ChatScreenContent: React.FC<ChatScreenContentProps> = ({
  contextReadout,
  activePermissionRequest,
  activeQuizQuestion,
  activeCommandInput,
  handleToolPermissionResponse,
  handleQuizAnswer,
  handleCommandInputAnswer,
  handleCommandInputCancel,
  handleUserMessage,
  isWaitingForResponse,
  isCompacting,
  inputMode,
  handleInterrupt,
  assistant,
  wasInterrupted,
  handleFileAttached,
  isInputDisabled,
  isRemoteMode,
  onShowEditSelector,
  onOpenPalette,
  onShowSubagents,
  onShowStatusMessage,
  subagentView,
}) => {
  if (activeQuizQuestion) {
    return (
      <QuizPrompt
        questions={activeQuizQuestion.questions}
        requestId={activeQuizQuestion.requestId}
        onAnswer={handleQuizAnswer}
      />
    );
  }

  if (activeCommandInput) {
    return (
      <CommandInputPrompt
        request={activeCommandInput}
        onAnswer={handleCommandInputAnswer}
        onCancel={handleCommandInputCancel}
      />
    );
  }

  if (activePermissionRequest) {
    return (
      <ToolPermissionSelector
        toolName={activePermissionRequest.toolName}
        toolArgs={activePermissionRequest.toolArgs}
        requestId={activePermissionRequest.requestId}
        toolCallPreview={activePermissionRequest.toolCallPreview}
        hasDynamicEvaluation={activePermissionRequest.hasDynamicEvaluation}
        onResponse={handleToolPermissionResponse}
      />
    );
  }

  return (
    <>
      {subagentView && (
        <SubagentBreadcrumb
          subagentType={subagentView.subagentType}
          parentSessionId={subagentView.parentSessionId}
        />
      )}
      <SubagentBarProvider>
        <SubagentTreeIndicator
          active={isWaitingForResponse}
          onOpen={() => onShowSubagents?.()}
        />
        <UserInput
          contextReadout={contextReadout}
          onSubmit={handleUserMessage}
          isWaitingForResponse={isWaitingForResponse}
          isCompacting={isCompacting}
          inputMode={inputMode}
          onInterrupt={handleInterrupt}
          assistant={assistant}
          wasInterrupted={wasInterrupted}
          onFileAttached={handleFileAttached}
          disabled={isInputDisabled}
          isRemoteMode={isRemoteMode}
          onShowEditSelector={onShowEditSelector}
          onOpenPalette={onOpenPalette}
          onStatusMessage={onShowStatusMessage}
        />
      </SubagentBarProvider>
    </>
  );
};
