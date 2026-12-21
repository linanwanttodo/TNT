import { createAsyncThunk, unwrapResult } from "@reduxjs/toolkit";
import { BaseSessionMetadata, ChatMessage, Session } from "core";
import { isDefaultSessionTitle, NEW_SESSION_TITLE } from "core/util/constants";
import { renderChatMessage } from "core/util/messageContent";
import { IIdeMessenger } from "../../context/IdeMessenger";
import { selectSelectedChatModel } from "../slices/configSlice";
import { selectSelectedProfile } from "../slices/profilesSlice";
import { openAcpSession } from "../../components/modelSelection/acpClient";
import { NATIVE_KERNEL_ID } from "../../components/modelSelection/acpTypes";
import {
  acpRebindFailed,
  acpSessionRebound,
  deleteSessionMetadata,
  newSession,
  setAllSessionMetadata,
  setContextPercentage,
  setIsSessionMetadataLoading,
  updateSessionMetadata,
} from "../slices/sessionSlice";
import { ThunkApiType } from "../store";
import { computeContextPercentage } from "../util/contextPercentage";
import { updateSelectedModelByRole } from "../thunks/updateSelectedModelByRole";

const MAX_TITLE_LENGTH = 100;

// Async session functions live in thunks (because of IDE messaging mostly)
// see sessionSlice for sync redux session functions

export async function getSession(
  ideMessenger: IIdeMessenger,
  id: string,
  // "fetch" reads a session without opening it (e.g. rename); it must
  // not claim the session as this surface's currently displayed one.
  purpose: "display" | "fetch" = "display",
): Promise<Session> {
  const result = await ideMessenger.request("history/load", { id, purpose });
  if (result.status === "error") {
    throw new Error(result.error);
  }
  return result.content;
}

/** Rebinds a persisted external-kernel session on the host after load.
 * Failure is surfaced as a notice (and the host will retry/error on the
 * next turn) rather than silently falling back to the native kernel. */
async function rebindAcpKernel(
  ideMessenger: IIdeMessenger,
  dispatch: (action: unknown) => void,
  session: Session,
): Promise<void> {
  if (!session.acpKernelId || session.acpKernelId === NATIVE_KERNEL_ID) {
    return;
  }
  try {
    const sessionState = await openAcpSession(
      ideMessenger,
      session.sessionId,
      session.acpKernelId,
      true,
    );
    dispatch(acpSessionRebound({ sessionId: session.sessionId, sessionState }));
  } catch (e) {
    dispatch(
      acpRebindFailed({
        sessionId: session.sessionId,
        message:
          `Could not rebind ACP kernel "${session.acpKernelId}": ` +
          (e instanceof Error ? e.message : String(e)),
      }),
    );
  }
}

export const refreshSessionMetadata = createAsyncThunk<
  BaseSessionMetadata[],
  {
    offset?: number;
    limit?: number;
  },
  ThunkApiType
>("session/refreshMetadata", async ({ offset, limit }, { dispatch, extra }) => {
  const result = await extra.ideMessenger.request("history/list", {
    limit,
    offset,
  });
  if (result.status === "error") {
    throw new Error(result.error);
  }
  dispatch(setIsSessionMetadataLoading(false));
  dispatch(setAllSessionMetadata(result.content));
  return result.content;
});

export const deleteSession = createAsyncThunk<void, string, ThunkApiType>(
  "session/delete",
  async (id, { getState, dispatch, extra }) => {
    dispatch(deleteSessionMetadata(id)); // optimistic
    const state = getState();
    if (id === state.session.id) {
      await dispatch(loadLastSession());
    }
    const result = await extra.ideMessenger.request("history/delete", { id });
    if (result.status === "error") {
      throw new Error(result.error);
    }
    void dispatch(refreshSessionMetadata({}));
  },
);

export const updateSession = createAsyncThunk<void, Session, ThunkApiType>(
  "session/update",
  async (session, { extra, dispatch }) => {
    dispatch(
      updateSessionMetadata({
        sessionId: session.sessionId,
        title: session.title,
      }),
    ); // optimistic session metadata update
    const result = await extra.ideMessenger.request("history/save", session);
    if (result.status === "error") {
      // The host refused the save. Resync the metadata the optimistic
      // update just changed, then surface the failure: resolving here
      // would let callers (e.g. /clear) act as if the session were
      // safely persisted when it was not.
      void dispatch(refreshSessionMetadata({}));
      throw new Error(result.error);
    }
    await dispatch(refreshSessionMetadata({}));
  },
);

/*
 this is only used for the custom focusContinueSessionId command at the moment
*/
export const loadSession = createAsyncThunk<
  void,
  {
    sessionId: string;
    saveCurrentSession: boolean;
  },
  ThunkApiType
>(
  "session/load",
  async (
    { sessionId, saveCurrentSession: save },
    { extra, dispatch, getState },
  ) => {
    if (save) {
      // save the session in the background
      void dispatch(
        saveCurrentSession({
          openNewSession: false,
          generateTitle: true,
        }),
      );
    }
    const session = await getSession(extra.ideMessenger, sessionId);
    dispatch(newSession(session));
    void rebindAcpKernel(extra.ideMessenger, dispatch, session);

    // newSession clears the meter; recompute it from the loaded history so
    // a resumed (or just-compacted) session shows its real fill instead of
    // a blank ring until the next turn.
    const selectedChatModel = selectSelectedChatModel(getState());
    dispatch(
      setContextPercentage(
        computeContextPercentage(
          session.history,
          (selectedChatModel as { contextLength?: number } | null)
            ?.contextLength,
        ),
      ),
    );

    // Restore selected chat model from session, if present
    if (session.chatModelTitle) {
      void dispatch(selectChatModelForProfile(session.chatModelTitle));
    }
  },
);

export const selectChatModelForProfile = createAsyncThunk<
  void,
  string,
  ThunkApiType
>(
  "session/selectModelForCurrentProfile",
  async (modelTitle, { extra, dispatch, getState }) => {
    const state = getState();
    const modelMatch = state.config.config?.modelsByRole?.chat?.find(
      (m) => m.title === modelTitle,
    );
    const selectedProfile = selectSelectedProfile(state);
    if (selectedProfile && modelMatch) {
      await dispatch(
        updateSelectedModelByRole({
          role: "chat",
          modelTitle: modelTitle,
          selectedProfile,
        }),
      );
    }
  },
);

export const loadLastSession = createAsyncThunk<void, void, ThunkApiType>(
  "session/loadLast",
  async (_, { extra, dispatch, getState }) => {
    let lastSessionId = getState().session.lastSessionId;

    // const lastSessionResult = await extra.ideMessenger.request("history/list", {
    //   limit: 1,
    // });
    // if (lastSessionResult.status === "success") {
    //   lastSessionId = lastSessionResult.content.at(0)?.sessionId;
    // }

    if (!lastSessionId) {
      dispatch(newSession());
      return;
    }

    let session: Session;
    try {
      session = await getSession(extra.ideMessenger, lastSessionId);
    } catch {
      // retry again after 1 sec
      await new Promise((resolve) => setTimeout(resolve, 1000));
      session = await getSession(extra.ideMessenger, lastSessionId);
    }
    dispatch(newSession(session));
    void rebindAcpKernel(extra.ideMessenger, dispatch, session);
    if (session.chatModelTitle) {
      dispatch(selectChatModelForProfile(session.chatModelTitle));
    }
  },
);

function getChatTitleFromMessage(message: ChatMessage) {
  const text =
    renderChatMessage(message)
      .split("\n")
      .filter((l) => l.trim() !== "")
      .slice(-1)[0] || "";

  // Truncate
  if (text.length > MAX_TITLE_LENGTH) {
    return text.slice(0, MAX_TITLE_LENGTH - 3) + "...";
  }
  return text;
}

export const saveCurrentSession = createAsyncThunk<
  void,
  { openNewSession: boolean; generateTitle: boolean },
  ThunkApiType
>(
  "session/saveCurrent",
  async ({ openNewSession, generateTitle }, { dispatch, extra, getState }) => {
    const session = getState().session; // assign to a variable so that even when current session changes, we have the reference to the old session
    if (session.history.length === 0) {
      return;
    }

    if (openNewSession) {
      dispatch(newSession());
    }

    const selectedChatModel = selectSelectedChatModel(getState());

    // New session has already been dispatched
    // Now save previous session and update chat title if relevant
    let title = session.title;
    if (isDefaultSessionTitle(title)) {
      if (
        !getState().config.config?.disableSessionTitles &&
        selectedChatModel
      ) {
        let assistantResponse = session.history
          ?.filter((h) => h.message.role === "assistant")[0]
          ?.message?.content?.toString();

        if (assistantResponse && generateTitle) {
          try {
            const result = await extra.ideMessenger.request(
              "chatDescriber/describe",
              {
                text: assistantResponse,
              },
            );
            if (result.status === "success" && result.content) {
              title = result.content;
            }
          } catch (e) {
            console.error("Error generating chat title", e);
          }
        }
      }
      // Fallbacks if above doesn't work out or session titles disabled
      if (isDefaultSessionTitle(title)) {
        title = getChatTitleFromMessage(session.history[0].message);
      }
    }
    // More fallbacks in case of no title
    if (!title.length) {
      const metadata = session.allSessionMetadata.find(
        (m) => m.sessionId === session.id,
      );
      if (metadata?.title) {
        title = metadata.title;
      }
    }
    if (!title.length) {
      title = NEW_SESSION_TITLE;
    }

    const updatedSession: Session = {
      sessionId: session.id,
      title,
      workspaceDirectory: window.workspacePaths?.[0] || "",
      history: session.history,
      mode: session.mode,
      chatModelTitle: selectedChatModel?.title ?? null,
      // Persist the locked external kernel so reload rebinds it; native
      // sessions leave it absent.
      ...(session.kernelId && session.kernelId !== NATIVE_KERNEL_ID
        ? { acpKernelId: session.kernelId }
        : {}),
      // Keep the /goal value; omitting it here would erase the goal the
      // host persisted on the next save.
      goal: session.goal,
    };

    const result = await dispatch(updateSession(updatedSession));
    unwrapResult(result);
  },
);
