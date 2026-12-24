import { getLocale, t } from "core/i18n/index.js";
import { useCallback, useEffect, useRef, useState } from "react";

import { VoiceRecorderProcess } from "../../voice/recorder.js";
import { transcribeWav } from "../../voice/transcribe.js";

export type VoiceInputPhase = "idle" | "recording" | "transcribing";

/**
 * Toggle voice input for the terminal composer: Ctrl+Space starts,
 * Ctrl+Space again stops and transcribes, Escape cancels. The text is
 * inserted at the insertion point for editing — never auto-sent. Terminals have
 * no keyup event, so hold-to-talk is not possible here.
 */
export function useVoiceInput(options: {
  enabled: boolean;
  onText: (text: string) => void;
}) {
  const [phase, setPhase] = useState<VoiceInputPhase>("idle");
  const [error, setError] = useState<string | undefined>();
  const [elapsedSeconds, setElapsedSeconds] = useState(0);
  const [levels, setLevels] = useState<number[]>([]);
  const recorderRef = useRef<VoiceRecorderProcess | undefined>(undefined);
  const startedAtRef = useRef(0);
  const onTextRef = useRef(options.onText);
  onTextRef.current = options.onText;
  const mountedRef = useRef(true);
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  useEffect(() => {
    if (phase !== "recording") {
      return;
    }
    const timer = setInterval(() => {
      setElapsedSeconds(Math.floor((Date.now() - startedAtRef.current) / 1000));
    }, 500);
    const meter = setInterval(() => {
      const level = recorderRef.current?.readLevel() ?? 0;
      setLevels((prev) => [...prev.slice(-11), level]);
    }, 120);
    return () => {
      clearInterval(timer);
      clearInterval(meter);
    };
  }, [phase]);

  // Never leave a recorder process holding the microphone on unmount.
  useEffect(
    () => () => {
      void recorderRef.current?.stop(true);
    },
    [],
  );

  const finishRecording = useCallback((notice?: string) => {
    const recorder = recorderRef.current;
    if (!recorder) {
      return;
    }
    recorderRef.current = undefined;
    setPhase("transcribing");
    void (async () => {
      const wav = await recorder.stop();
      if (!mountedRef.current) {
        return;
      }
      if (wav.length === 0) {
        setPhase("idle");
        setError(notice ?? t("voice.noAudio"));
        return;
      }
      const result = await transcribeWav({ locale: getLocale() }, wav);
      if (!mountedRef.current) {
        return;
      }
      setPhase("idle");
      if (result.error) {
        setError(result.error);
      } else if (result.text) {
        // Keep the notice visible alongside the inserted text so the
        // user knows why recording stopped on its own.
        setError(notice);
        onTextRef.current(result.text);
      } else {
        setError(notice ?? t("voice.noSpeech"));
      }
    })();
  }, []);

  const toggle = useCallback(() => {
    if (!options.enabled) {
      return;
    }
    if (phase === "transcribing") {
      return;
    }
    if (phase === "recording") {
      finishRecording();
      return;
    }
    setError(undefined);
    const recorder = new VoiceRecorderProcess();
    // Assign before start so an immediate early-exit event finds it.
    recorderRef.current = recorder;
    const { error: startError } = recorder.start(120, {
      onAutoStop: () => finishRecording(t("voice.limitReached")),
      onEarlyExit: ({ code, signal }) =>
        finishRecording(
          `Recorder exited early (${signal ?? `code ${code ?? "unknown"}`}); transcribing what was captured.`,
        ),
    });
    if (startError) {
      recorderRef.current = undefined;
      setError(startError);
      return;
    }
    startedAtRef.current = Date.now();
    setElapsedSeconds(0);
    setLevels([]);
    setPhase("recording");
  }, [finishRecording, options.enabled, phase]);

  const cancel = useCallback(() => {
    if (phase !== "recording") {
      return false;
    }
    void recorderRef.current?.stop(true);
    recorderRef.current = undefined;
    setPhase("idle");
    return true;
  }, [phase]);

  return { phase, error, elapsedSeconds, levels, toggle, cancel };
}
