import { createAsyncThunk, unwrapResult } from "@reduxjs/toolkit";
import { JSONContent } from "@tiptap/core";
import { InputModifiers } from "core";

import { v4 as uuidv4 } from "uuid";
import { resolveEditorContent } from "../../components/mainInput/TipTapEditor/utils/resolveEditorContent";
import {
  editorPlainText,
  parseSystemCommandInput,
} from "../../util/systemCommands";
import { selectSelectedChatModel } from "../slices/configSlice";
import {
  addLocalCommandMessage,
  resetNextCodeBlockToApplyIndex,
  setEngineTurnActive,
  submitEditorAndInitAtIndex,
  updateHistoryItemAtIndex,
} from "../slices/sessionSlice";
import { ThunkApiType } from "../store";
import { streamNormalInput } from "./streamNormalInput";
import { streamThunkWrapper } from "./streamThunkWrapper";
import { executeSystemCommand, fetchSystemCommands } from "./systemCommands";
import { updateFileSymbolsFromFiles } from "./updateFileSymbols";

export const streamResponseThunk = createAsyncThunk<
  void,
  {
    editorState: JSONContent;
    modifiers: InputModifiers;
    index?: number;
  },
  ThunkApiType
>(
  "chat/streamResponse",
  async ({ editorState, modifiers, index }, { dispatch, extra, getState }) => {
    await dispatch(
      streamThunkWrapper(async () => {
        // System slash commands are intercepted before any turn starts:
        // hand-typed `/name args` and dropdown selections alike execute
        // in the host, and only a `prompt` result (e.g. /init) continues
        // into a normal turn with the expanded text. Known builtins the
        // host does not offer here also go to the host, which answers
        // with a local error; only truly unknown slash names fall
        // through as ordinary text.
        // This runs before the model check so /help, /clear and friends
        // work with no model selected.
        let effectiveEditorState = editorState;
        const plainText = editorPlainText(editorState);
        if (plainText !== undefined && plainText.trimStart().startsWith("/")) {
          if (!getState().commands.loaded) {
            await dispatch(fetchSystemCommands());
          }
          const parsed = parseSystemCommandInput(
            plainText.trim(),
            getState().commands.descriptors,
          );
          // A known-but-unavailable builtin is intercepted so the host
          // can error locally instead of the text reaching the model —
          // unless the user defined a config prompt command with that
          // name, which is theirs to run.
          const shadowedByConfigPrompt =
            parsed?.unavailable &&
            (getState().config.config.slashCommands ?? []).some(
              (cmd) => cmd.name.toLowerCase() === parsed.name.toLowerCase(),
            );
          if (parsed && !shadowedByConfigPrompt) {
            const result = unwrapResult(
              await dispatch(
                executeSystemCommand({
                  name: parsed.name,
                  args: parsed.args,
                }),
              ),
            );
            if (result.type === "prompt") {
              if (!selectSelectedChatModel(getState())) {
                dispatch(
                  addLocalCommandMessage({
                    text: `/${parsed.name} needs a chat model selected before it can run.`,
                    error: true,
                  }),
                );
                return;
              }
              effectiveEditorState = {
                type: "doc",
                content: [
                  {
                    type: "paragraph",
                    content: [{ type: "text", text: result.text }],
                  },
                ],
              };
            } else if (result.type !== "none") {
              // message / error / sessionOp / hostAction / stateChange
              // were already applied locally by executeSystemCommand.
              return;
            }
          }
        }

        const state = getState();
        // A compaction in flight is rewriting this session's stored
        // history; starting a turn now would race that write (the host
        // refuses too, but failing here keeps the history untouched).
        if (state.commands.compactingSessionIds.includes(state.session.id)) {
          dispatch(
            addLocalCommandMessage({
              text: "Compaction is in progress for this session. Wait for it to finish, then send your message again.",
              error: true,
            }),
          );
          return;
        }
        const selectedChatModel = selectSelectedChatModel(state);
        const inputIndex = index ?? state.session.history.length; // Either given index or concat to end

        if (!selectedChatModel) {
          throw new Error("No chat model selected");
        }
        dispatch(
          submitEditorAndInitAtIndex({
            index: inputIndex,
            editorState: effectiveEditorState,
          }),
        );
        // The turn is pending from here, while editor content resolves: a
        // stop in that window must enter the stopping state (which
        // streamNormalInput checks before sending) instead of settling a
        // UI whose turn then starts anyway.
        dispatch(setEngineTurnActive(true));

        dispatch(resetNextCodeBlockToApplyIndex());

        const defaultContextProviders =
          state.config.config.experimental?.defaultContext ?? [];

        // Resolve context providers and construct new history
        const { selectedContextItems, selectedCode, content } =
          await resolveEditorContent({
            editorState: effectiveEditorState,
            modifiers,
            ideMessenger: extra.ideMessenger,
            defaultContextProviders,
            availableSlashCommands: state.config.config.slashCommands,
            dispatch,
            getState,
          });

        // symbols for both context items AND selected codeblocks
        const filesForSymbols = [
          ...selectedContextItems
            .filter((item) => item.uri?.type === "file" && item?.uri?.value)
            .map((item) => item.uri!.value),
          ...selectedCode.map((rif) => rif.filepath),
        ];
        void dispatch(updateFileSymbolsFromFiles(filesForSymbols));

        dispatch(
          updateHistoryItemAtIndex({
            index: inputIndex,
            updates: {
              message: {
                role: "user",
                content,
                id: uuidv4(),
              },
              contextItems: selectedContextItems,
            },
          }),
        );

        unwrapResult(await dispatch(streamNormalInput()));
      }),
    );
  },
);
