import { useContext, useEffect } from "react";
import { WorkflowEventPush } from "../components/workflow/types";
import { requestWorkflowList } from "../components/workflow/workflowClient";
import { IdeMessengerContext } from "../context/IdeMessenger";
import { useAppDispatch } from "../redux/hooks";
import {
  workflowEventReceived,
  workflowListFailed,
  workflowListReceived,
} from "../redux/slices/workflowSlice";
import { useWebviewListener } from "./useWebviewListener";

/**
 * Subscribes to the host's `workflow/event` push (same pattern as other
 * webview listeners) and loads the initial run/saved lists once. A host
 * without workflow support simply leaves the lists empty; the error is
 * surfaced in the workflows panel, not in the chat stream.
 */
export function useWorkflowEvents() {
  const dispatch = useAppDispatch();
  const ideMessenger = useContext(IdeMessengerContext);

  useWebviewListener(
    "workflow/event" as never,
    async (data: WorkflowEventPush) => {
      if (data?.runId && data?.event) {
        dispatch(workflowEventReceived(data));
      }
      return undefined as never;
    },
    [dispatch],
  );

  useEffect(() => {
    let cancelled = false;
    requestWorkflowList(ideMessenger)
      .then((result) => {
        if (!cancelled && result) {
          dispatch(
            workflowListReceived({
              runs: result.runs ?? [],
              saved: result.saved ?? [],
            }),
          );
        }
      })
      .catch((e) => {
        if (!cancelled) {
          dispatch(
            workflowListFailed(e instanceof Error ? e.message : String(e)),
          );
        }
      });
    return () => {
      cancelled = true;
    };
  }, [dispatch, ideMessenger]);
}
