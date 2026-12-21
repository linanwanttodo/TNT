import type { FimIdeSettings } from "../autocomplete/fimSettings";
import { ToIdeFromWebviewOrCoreProtocol } from "./ide";
import { ToWebviewFromIdeOrCoreProtocol } from "./webview";
import type {
  WorkflowEventPush,
  WorkflowListResponse,
  WorkflowSavedManageRequest,
  WorkflowSavedManageResponse,
  WorkflowStartRequest,
} from "./workflow";

import {
  AcceptOrRejectDiffPayload,
  AddToChatPayload,
  ApplyState,
  ApplyToFilePayload,
  AttachmentRef,
  HighlightedCodePayload,
  MessageContent,
  RangeInFileWithContents,
  SetCodeToEditPayload,
  ShowFilePayload,
} from "../";

export type ToIdeFromWebviewProtocol = ToIdeFromWebviewOrCoreProtocol & {
  // 行内补全设置：界面读写宿主设置（启用开关、models.fim、fim.* 数值）。
  // 数值传 null 表示清除该项、沿用配置文件；返回值为实际生效值（已 clamp）。
  "fim/getSettings": [undefined, FimIdeSettings];
  "fim/updateSettings": [Partial<FimIdeSettings>, FimIdeSettings];
  openUrl: [string, void];
  applyToFile: [ApplyToFilePayload, void];
  overwriteFile: [{ filepath: string; prevFileContent: string | null }, void];
  showTutorial: [undefined, void];
  showFile: [ShowFilePayload, void];
  toggleDevTools: [undefined, void];
  reloadWindow: [undefined, void];
  focusEditor: [undefined, void];
  toggleFullScreen: [{ newWindow?: boolean } | undefined, void];
  insertAtCursor: [{ text: string }, void];
  copyText: [{ text: string }, void];
  "jetbrains/isOSREnabled": [undefined, boolean];
  "jetbrains/onLoad": [
    undefined,
    {
      windowId: string;
      serverUrl: string;
      workspacePaths: string[];
      vscMachineId: string;
      vscMediaUrl: string;
    },
  ];
  "jetbrains/getColors": [undefined, Record<string, string | null | undefined>];
  "vscode/openMoveRightMarkdown": [undefined, void];
  acceptDiff: [AcceptOrRejectDiffPayload, void];
  rejectDiff: [AcceptOrRejectDiffPayload, void];
  "edit/sendPrompt": [
    {
      prompt: MessageContent;
      range: RangeInFileWithContents;
    },
    string | undefined,
  ];
  "edit/addCurrentSelection": [undefined, void];
  "edit/clearDecorations": [undefined, void];
  "session/share": [{ sessionId: string }, void];
  /** Agent window: open a VS Code diff for a repo-relative path. */
  "vscode/openGitDiff": [
    { root: string; path: string; staged: boolean; untracked: boolean },
    void,
  ];
  /** Agent window: close it and return focus to the IDE window. */
  "vscode/openEditorWindow": [undefined, void];
  /** Agent window right rail: open/focus a VS Code terminal. */
  "vscode/openTerminal": [undefined, void];
  "workflow/list": [undefined, WorkflowListResponse];
  "workflow/start": [WorkflowStartRequest, { runId: string }];
  "workflow/confirmResponse": [{ runId: string; approved: boolean }, void];
  "workflow/stop": [{ runId: string }, void];
  "workflow/savedManage": [
    WorkflowSavedManageRequest,
    WorkflowSavedManageResponse,
  ];
  "attachments/referencePath": [
    { path: string },
    { attachment: AttachmentRef },
  ];
  "attachments/read": [
    { ref?: string; path?: string; mime?: string },
    { dataUrl: string },
  ];
};

export type ToWebviewFromIdeProtocol = ToWebviewFromIdeOrCoreProtocol & {
  setInactive: [undefined, void];
  newSessionWithPrompt: [{ prompt: string }, void];
  userInput: [{ input: string }, void];
  focusContinueInput: [undefined, void];
  focusContinueInputWithoutClear: [undefined, void];
  focusContinueInputWithNewSession: [undefined, void];
  highlightedCode: [HighlightedCodePayload, void];
  setCodeToEdit: [SetCodeToEditPayload, void];
  navigateTo: [{ path: string; toggle?: boolean }, void];
  addModel: [undefined, void];

  focusContinueSessionId: [{ sessionId: string | undefined }, void];
  newSession: [undefined, void];
  setTheme: [{ theme: any }, void];
  setColors: [{ [key: string]: string }, void];
  "jetbrains/editorInsetRefresh": [undefined, void];
  "jetbrains/isOSREnabled": [boolean, void];
  setupApiKey: [undefined, void];
  setupLocalConfig: [undefined, void];
  incrementFtc: [undefined, void];
  openOnboardingCard: [undefined, void];
  applyCodeFromChat: [undefined, void];
  updateApplyState: [ApplyState, void];
  exitEditMode: [undefined, void];
  focusEdit: [undefined, void];
  addToChat: [AddToChatPayload, void];
  /** Workflow timeline push; see core/protocol/workflow.ts. */
  "workflow/event": [WorkflowEventPush, void];
};
