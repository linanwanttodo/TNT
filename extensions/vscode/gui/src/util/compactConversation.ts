import { useContext } from "react";
import { IdeMessengerContext } from "../context/IdeMessenger";
import { useAppDispatch, useAppSelector } from "../redux/hooks";
import {
  setCompactionLoading,
  deleteCompaction,
} from "../redux/slices/sessionSlice";
import { loadSession, saveCurrentSession } from "../redux/thunks/session";

/**
 * Manual compaction through the shared engine. The host compacts the
 * persisted session with the same summarizer as automatic compaction, so
 * the current session is saved first - compacting a stale on-disk copy
 * would summarize a conversation the user is no longer looking at. A host
 * failure throws to the caller instead of a silent reload that
 * looks like success. On success the session reloads, which also
 * recomputes the context meter from the compacted history.
 */
export const useCompactConversation = () => {
  const dispatch = useAppDispatch();
  const ideMessenger = useContext(IdeMessengerContext);
  const currentSessionId = useAppSelector((state) => state.session.id);
  const engineTurnActive = useAppSelector(
    (state) => state.session.engineTurnActive,
  );
  const historyLength = useAppSelector((state) => state.session.history.length);

  return async (index?: number) => {
    if (!currentSessionId || historyLength === 0 || engineTurnActive) {
      return;
    }
    const targetIndex = index ?? historyLength - 1;

    try {
      dispatch(setCompactionLoading({ index: targetIndex, loading: true }));

      await dispatch(
        saveCurrentSession({
          openNewSession: false,
          generateTitle: false,
        }),
      );

      const result = await ideMessenger.request("conversation/compact", {
        index: targetIndex,
        sessionId: currentSessionId,
      });
      if (result.status === "error") {
        throw new Error(result.error);
      }

      // Reload the compacted session; loadSession recomputes the context
      // percentage from the new history.
      await dispatch(
        loadSession({
          sessionId: currentSessionId,
          saveCurrentSession: false,
        }),
      );
    } catch (error) {
      // The caller shows this; a swallowed failure followed by a reload
      // would look exactly like a successful compaction.
      console.error("Error compacting conversation:", error);
      throw error;
    } finally {
      dispatch(setCompactionLoading({ index: targetIndex, loading: false }));
    }
  };
};

export const useDeleteCompaction = () => {
  const dispatch = useAppDispatch();

  return (index: number) => {
    // Update local state and save to persistence
    dispatch(deleteCompaction(index));
    dispatch(
      saveCurrentSession({
        openNewSession: false,
        generateTitle: false,
      }),
    );
  };
};
