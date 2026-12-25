import type { Editor } from "@tiptap/react";
import { renderChatMessage } from "core/util/messageContent";
import { useCallback, useContext, useEffect, useRef, useState } from "react";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { useAppSelector } from "../../redux/hooks";
import { ghostKeyAction, shouldShowGhost } from "../../util/composerState";
import { getLocalStorage } from "../../util/localStorage";
import { plainTextNodes } from "../../util/plainTextInsert";

/**
 * Next-step ghost text: after a turn finishes, ask the host for one
 * lightweight suggestion (independent side call, never enters history)
 * and show it as ghost text in the empty composer. Tab accepts it into
 * the editor, Escape or typing dismisses it.
 */
export function useGhostSuggestion(
  editor: Editor | null | undefined,
  isMainInput: boolean,
) {
  const ideMessenger = useContext(IdeMessengerContext);
  const isStreaming = useAppSelector((state) => state.session.isStreaming);
  const history = useAppSelector((state) => state.session.history);
  const [suggestion, setSuggestion] = useState<string | undefined>();
  const [editorEmpty, setEditorEmpty] = useState(true);
  const requestedForRef = useRef<number>(-1);
  const wasStreamingRef = useRef(false);
  const turnFinishedRef = useRef(false);

  const enabled =
    getLocalStorage("agentSettingsPrefs")?.agentAutocomplete ?? true;

  useEffect(() => {
    if (!editor) {
      return;
    }
    const update = () => setEditorEmpty(editor.getText().trim().length === 0);
    update();
    editor.on("update", update);
    return () => {
      editor.off("update", update);
    };
  }, [editor]);

  // Typing dismisses the suggestion.
  useEffect(() => {
    if (!editorEmpty) {
      setSuggestion(undefined);
    }
  }, [editorEmpty]);

  useEffect(() => {
    const finishedNow = wasStreamingRef.current && !isStreaming;
    wasStreamingRef.current = isStreaming;
    if (finishedNow) {
      turnFinishedRef.current = true;
    }
    if (!isMainInput || !enabled || isStreaming || history.length === 0) {
      return;
    }
    // Only a turn that finished while this composer was mounted earns a
    // (paid) suggestion call. Mounting with existing history, or
    // switching to a session with history, used to fire one immediately.
    // The flag survives effect re-runs so a dependency change inside the
    // debounce window reschedules instead of cancelling the request.
    if (!turnFinishedRef.current) {
      return;
    }
    if (requestedForRef.current === history.length) {
      return;
    }
    const lastAssistant = [...history]
      .reverse()
      .find((item) => item.message.role === "assistant");
    const lastUser = [...history]
      .reverse()
      .find((item) => item.message.role === "user");
    if (!lastAssistant || !lastUser) {
      return;
    }
    let cancelled = false;
    const timer = setTimeout(() => {
      turnFinishedRef.current = false;
      requestedForRef.current = history.length;
      void ideMessenger
        .request("composer/suggestNext", {
          lastUserText: renderChatMessage(lastUser.message),
          lastAssistantText: renderChatMessage(lastAssistant.message),
        })
        .then((result) => {
          if (!cancelled && result.status === "success") {
            setSuggestion(result.content.suggestion);
          }
        })
        .catch(() => undefined);
    }, 600);
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, [enabled, history, ideMessenger, isMainInput, isStreaming]);

  const showing = shouldShowGhost({
    suggestion,
    editorEmpty,
    isStreaming,
    enabled: Boolean(enabled && isMainInput),
  });

  const handleGhostKeyDown = useCallback(
    (event: React.KeyboardEvent): boolean => {
      const action = ghostKeyAction(event.key, showing);
      if (action === "none" || !suggestion) {
        return false;
      }
      event.preventDefault();
      event.stopPropagation();
      if (action === "accept" && editor) {
        editor.commands.insertContent(plainTextNodes(suggestion));
        editor.commands.focus("end");
      }
      setSuggestion(undefined);
      return true;
    },
    [editor, showing, suggestion],
  );

  return { suggestion: showing ? suggestion : undefined, handleGhostKeyDown };
}
