import {
  ArrowUpIcon,
  ArrowUturnLeftIcon,
  MicrophoneIcon,
  SparklesIcon,
  StopIcon,
  XMarkIcon,
} from "@heroicons/react/24/outline";
import type { Editor } from "@tiptap/react";
import { useCallback, useContext, useEffect, useRef, useState } from "react";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { useTranslation } from "../../i18n";
import { blobToBase64, VoiceRecorder } from "../../util/composerAudio";
import {
  flattenDraft,
  rebuildDraft,
  type ComposerDocNode,
} from "../../util/composerOptimize";
import { composerButtonMode } from "../../util/composerState";
import { plainTextNodes } from "../../util/plainTextInsert";
import { ToolTip } from "../gui/Tooltip";

type VoicePhase = "idle" | "recording" | "transcribing" | "polishing";

interface ComposerActionsProps {
  editor: Editor | null | undefined;
  editorEmpty: boolean;
  isMainInput?: boolean;
  isInEdit: boolean;
  disabled?: boolean;
  mode?: string;
  onSend: (event: React.MouseEvent) => void;
  sendDisabled: boolean;
  sendTooltip: string;
}

/**
 * Right side of the composer footer: prompt-optimize button plus the
 * dual-state round button (send arrow with content, white voice button
 * when empty, stop while recording).
 */
export function ComposerActions(props: ComposerActionsProps) {
  const { t } = useTranslation();
  const ideMessenger = useContext(IdeMessengerContext);
  const [phase, setPhase] = useState<VoicePhase>("idle");
  const [levels, setLevels] = useState<number[]>([]);
  const [elapsed, setElapsed] = useState(0);
  const [error, setError] = useState<string | undefined>();
  const [optimizing, setOptimizing] = useState(false);
  // Undo state: the pre-optimize document plus the exact document the
  // rewrite produced. Undo only restores while the editor still holds
  // that produced document — if the user typed since, restoring would
  // silently overwrite their new input.
  const [undoState, setUndoState] = useState<
    { doc: ComposerDocNode; appliedJson: string } | undefined
  >();

  const recorderRef = useRef<VoiceRecorder | undefined>();
  const rawTranscriptRef = useRef("");
  const insertFromRef = useRef<number | undefined>();
  const segmentQueueRef = useRef<Promise<void>>(Promise.resolve());
  const optimizeAbortRef = useRef<AbortController | undefined>();
  const timerRef = useRef<ReturnType<typeof setInterval> | undefined>();
  // Synchronous guards: phase state updates only after async recorder
  // start resolves, so a double-click used to open two recorders (the
  // first one's microphone then leaked, unreachable by stop/unmount).
  const startingRef = useRef(false);
  const stoppingRef = useRef(false);
  const mountedRef = useRef(true);

  const recording = phase === "recording";
  const buttonMode = composerButtonMode({
    editorEmpty: props.editorEmpty,
    recording,
    isMainInput: Boolean(props.isMainInput) && !props.isInEdit,
  });

  useEffect(
    () => () => {
      mountedRef.current = false;
      recorderRef.current?.stop();
      if (timerRef.current) {
        clearInterval(timerRef.current);
      }
      optimizeAbortRef.current?.abort();
    },
    [],
  );

  const insertTranscript = useCallback(
    (text: string) => {
      const editor = props.editor;
      if (!editor || !text) {
        return;
      }
      if (insertFromRef.current === undefined) {
        insertFromRef.current = editor.state.selection.from;
      }
      const prefix =
        rawTranscriptRef.current && !rawTranscriptRef.current.endsWith(" ")
          ? " "
          : "";
      editor.commands.insertContent(plainTextNodes(prefix + text));
      rawTranscriptRef.current += prefix + text;
    },
    [props.editor],
  );

  const transcribeSegment = useCallback(
    (wav: Blob) => {
      segmentQueueRef.current = segmentQueueRef.current.then(async () => {
        if (!mountedRef.current) {
          return;
        }
        try {
          const audioBase64 = await blobToBase64(wav);
          const result = await ideMessenger.request("composer/transcribe", {
            audioBase64,
            mimeType: "audio/wav",
          });
          if (result.status === "error") {
            setError(result.error ?? t("composer.voiceDenied"));
            return;
          }
          if (!mountedRef.current) {
            return;
          }
          const { text, error: transcribeError } = result.content;
          if (transcribeError) {
            setError(transcribeError);
            return;
          }
          if (text) {
            insertTranscript(text);
          }
        } catch (e) {
          setError(e instanceof Error ? e.message : String(e));
        }
      });
    },
    [ideMessenger, insertTranscript, t],
  );

  const polishTranscript = useCallback(async () => {
    const raw = rawTranscriptRef.current.trim();
    const editor = props.editor;
    const from = insertFromRef.current;
    if (!raw || !editor || from === undefined) {
      return;
    }
    setPhase("polishing");
    try {
      let polished = "";
      const stream = ideMessenger.streamRequest("composer/polishVoice", {
        text: raw,
      });
      for await (const chunks of stream) {
        for (const chunk of chunks) {
          polished += chunk;
        }
      }
      polished = polished.trim();
      if (!mountedRef.current) {
        return;
      }
      if (polished && polished !== raw) {
        const to = from + rawTranscriptRef.current.length;
        // Range-replace only when the range still holds exactly the raw
        // transcript. If the user typed, deleted or pasted meanwhile,
        // positions have shifted and replacing [from, to] would delete
        // unrelated text; keeping the raw transcript is the safe outcome.
        const current =
          to <= editor.state.doc.content.size
            ? editor.state.doc.textBetween(from, to)
            : undefined;
        if (current === rawTranscriptRef.current) {
          editor
            .chain()
            .focus()
            .insertContentAt({ from, to }, plainTextNodes(polished))
            .run();
          rawTranscriptRef.current = polished;
        }
      }
    } catch {
      // Polish is best-effort: keep the raw transcript.
    }
  }, [ideMessenger, props.editor]);

  const startRecording = useCallback(async () => {
    if (startingRef.current || recorderRef.current || phase !== "idle") {
      return;
    }
    startingRef.current = true;
    setError(undefined);
    rawTranscriptRef.current = "";
    insertFromRef.current = undefined;
    setLevels([]);
    const recorder = new VoiceRecorder({
      onSegment: transcribeSegment,
      onLevel: (level) => setLevels((prev) => [...prev.slice(-23), level]),
      onError: (e) => setError(e.message),
    });
    recorderRef.current = recorder;
    try {
      await recorder.start();
      if (!mountedRef.current) {
        // Unmounted while the permission prompt was up: release the
        // microphone instead of recording into a dead component.
        recorder.stop();
        recorderRef.current = undefined;
        return;
      }
    } catch (e) {
      recorderRef.current = undefined;
      const denied =
        e instanceof DOMException &&
        (e.name === "NotAllowedError" || e.name === "SecurityError");
      setError(
        denied
          ? t("composer.voiceDenied")
          : e instanceof Error
            ? e.message
            : String(e),
      );
      return;
    } finally {
      startingRef.current = false;
    }
    setPhase("recording");
    setElapsed(0);
    timerRef.current = setInterval(() => setElapsed(recorder.elapsedMs), 250);
  }, [phase, t, transcribeSegment]);

  const stopRecordingInner = useCallback(async () => {
    if (timerRef.current) {
      clearInterval(timerRef.current);
    }
    recorderRef.current?.stop();
    recorderRef.current = undefined;
    setPhase("transcribing");
    await segmentQueueRef.current;
    await polishTranscript();
    setPhase("idle");
    setLevels([]);
    props.editor?.commands.focus();
  }, [polishTranscript, props.editor]);

  const stopRecording = useCallback(async () => {
    if (stoppingRef.current) {
      return;
    }
    stoppingRef.current = true;
    try {
      await stopRecordingInner();
    } finally {
      stoppingRef.current = false;
    }
  }, [stopRecordingInner]);

  const runOptimize = useCallback(async () => {
    const editor = props.editor;
    if (!editor || optimizing) {
      return;
    }
    // Snapshot the whole document: @mentions/images are nodes, not text,
    // and a text-only replacement destroyed them. The draft sent to the
    // optimizer carries a placeholder per non-text node (see
    // composerOptimize), and undo restores this exact document.
    const snapshot = editor.getJSON() as ComposerDocNode;
    const snapshotJson = JSON.stringify(snapshot);
    const flattened = flattenDraft(snapshot);
    const original = flattened.text;
    if (!original.trim()) {
      return;
    }
    setError(undefined);
    setOptimizing(true);
    const abort = new AbortController();
    optimizeAbortRef.current = abort;
    let streamed = "";
    try {
      const stream = ideMessenger.streamRequest(
        "composer/optimizePrompt",
        { text: original, mode: props.mode },
        abort.signal,
      );
      // Collect, do not stream into the editor: writing each chunk with
      // setContent both destroyed non-text nodes and overwrote whatever
      // the user typed while the rewrite was in flight.
      for await (const chunks of stream) {
        for (const chunk of chunks) {
          streamed += chunk;
        }
      }
      if (abort.signal.aborted) {
        return; // Cancelled: the draft is untouched, partial text dropped.
      }
      const optimized = streamed.trim();
      if (!optimized || optimized === original.trim()) {
        return;
      }
      if (JSON.stringify(editor.getJSON()) !== snapshotJson) {
        // The user kept typing during the rewrite. Their edits win; the
        // optimized text is discarded rather than merged by guessing.
        setError(t("composer.optimizeDraftChanged"));
        return;
      }
      editor.commands.setContent(rebuildDraft(optimized, flattened));
      // Capture the document as the editor normalized it, so the undo
      // guard compares against what is actually on screen.
      setUndoState({
        doc: snapshot,
        appliedJson: JSON.stringify(editor.getJSON()),
      });
    } catch (e) {
      if (!abort.signal.aborted) {
        setError(e instanceof Error ? e.message : String(e));
      }
    } finally {
      setOptimizing(false);
      optimizeAbortRef.current = undefined;
      editor.commands.focus("end");
    }
  }, [ideMessenger, optimizing, props.editor, props.mode, t]);

  // Always visible in the main composer (disabled while empty), so the action
  // is discoverable before anything is typed.
  const showOptimize = props.isMainInput && !props.isInEdit;

  return (
    <>
      {error && (
        <span className="agent-composer-error" role="alert" title={error}>
          <span className="agent-composer-error-text">{error}</span>
          <button
            type="button"
            aria-label="Dismiss"
            onClick={() => setError(undefined)}
          >
            <XMarkIcon className="h-3 w-3" />
          </button>
        </span>
      )}

      {recording && (
        <span className="agent-voice-meter" aria-hidden="true">
          <span className="agent-voice-bars">
            {Array.from({ length: 24 }).map((_, i) => (
              <span
                key={i}
                className="agent-voice-bar"
                style={{
                  height: `${3 + Math.round((levels[i] ?? 0) * 13)}px`,
                }}
              />
            ))}
          </span>
          <span className="agent-voice-time">
            {Math.floor(elapsed / 60000)}:
            {String(Math.floor(elapsed / 1000) % 60).padStart(2, "0")}
          </span>
        </span>
      )}

      {(phase === "transcribing" || phase === "polishing") && (
        <span className="agent-voice-status">
          {phase === "transcribing"
            ? t("composer.voiceTranscribing")
            : t("composer.voicePolishing")}
        </span>
      )}

      {undoState !== undefined && !optimizing && (
        <ToolTip place="top" content={t("composer.optimizeUndo")}>
          <button
            type="button"
            className="agent-composer-icon-btn"
            aria-label={t("composer.optimizeUndo")}
            onClick={() => {
              const editor = props.editor;
              if (!editor) {
                return;
              }
              if (JSON.stringify(editor.getJSON()) !== undoState.appliedJson) {
                // Typed since the rewrite landed: their new input wins,
                // undo is dropped instead of overwriting it.
                setError(t("composer.optimizeUndoDraftChanged"));
                setUndoState(undefined);
                return;
              }
              editor.commands.setContent(undoState.doc);
              setUndoState(undefined);
              editor.commands.focus("end");
            }}
          >
            <ArrowUturnLeftIcon className="h-3.5 w-3.5" />
          </button>
        </ToolTip>
      )}

      {showOptimize && (
        <ToolTip
          place="top"
          content={
            optimizing ? t("composer.optimizeCancel") : t("composer.optimize")
          }
        >
          <button
            type="button"
            className="agent-composer-icon-btn"
            data-testid="optimize-prompt-button"
            disabled={!optimizing && props.editorEmpty}
            aria-label={
              optimizing ? t("composer.optimizeCancel") : t("composer.optimize")
            }
            onClick={() => {
              if (optimizing) {
                optimizeAbortRef.current?.abort();
              } else {
                void runOptimize();
              }
            }}
          >
            {optimizing ? (
              <StopIcon className="h-3.5 w-3.5" />
            ) : (
              <SparklesIcon className="h-3.5 w-3.5" />
            )}
          </button>
        </ToolTip>
      )}

      {buttonMode === "send" && phase === "idle" && (
        <ToolTip place="top" content={t("composer.voice")}>
          <button
            type="button"
            className="agent-composer-icon-btn"
            data-testid="voice-inline-button"
            aria-label={t("composer.voice")}
            disabled={props.disabled}
            onClick={() => void startRecording()}
          >
            <MicrophoneIcon className="h-3.5 w-3.5" />
          </button>
        </ToolTip>
      )}

      {buttonMode === "voice" ? (
        <ToolTip place="top" content={t("composer.voice")}>
          <button
            type="button"
            className="agent-send agent-send-voice"
            data-testid="voice-input-button"
            aria-label={t("composer.voice")}
            disabled={props.disabled || phase !== "idle"}
            onClick={() => void startRecording()}
          >
            <MicrophoneIcon className="h-3.5 w-3.5" />
          </button>
        </ToolTip>
      ) : buttonMode === "stop-recording" ? (
        <ToolTip place="top" content={t("composer.voiceStop")}>
          <button
            type="button"
            className="agent-send agent-send-recording"
            data-testid="voice-stop-button"
            aria-label={t("composer.voiceStop")}
            onClick={() => void stopRecording()}
          >
            <StopIcon className="h-3.5 w-3.5" />
          </button>
        </ToolTip>
      ) : (
        <ToolTip place="top" content={props.sendTooltip}>
          <button
            data-mode={props.mode}
            aria-label="Send"
            className="agent-send"
            data-testid="submit-input-button"
            onClick={props.onSend}
            disabled={props.sendDisabled}
          >
            <ArrowUpIcon className="h-3.5 w-3.5" />
          </button>
        </ToolTip>
      )}
    </>
  );
}
