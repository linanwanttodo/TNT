import { useCallback, useEffect, useRef, useState } from "react";

import { services } from "../../services/index.js";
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
  const recorderRef = useRef<VoiceRecorderProcess | undefined>(undefined);
  const startedAtRef = useRef(0);
  const onTextRef = useRef(options.onText);
  onTextRef.current = options.onText;

  useEffect(() => {
    if (phase !== "recording") {
      return;
    }
    const timer = setInterval(() => {
      setElapsedSeconds(Math.floor((Date.now() - startedAtRef.current) / 1000));
    }, 500);
    return () => clearInterval(timer);
  }, [phase]);

  // Never leave a recorder process holding the microphone on unmount.
  useEffect(
    () => () => {
      void recorderRef.current?.stop(true);
    },
    [],
  );

  const toggle = useCallback(() => {
    if (!options.enabled) {
      return;
    }
    if (phase === "transcribing") {
      return;
    }
    if (phase === "recording") {
      const recorder = recorderRef.current;
      recorderRef.current = undefined;
      setPhase("transcribing");
      void (async () => {
        const wav = (await recorder?.stop()) ?? Buffer.alloc(0);
        const model = services.model.getState().model as
          { provider?: string; apiBase?: string; apiKey?: string } | undefined;
        const result = await transcribeWav({ chatModel: model }, wav);
        setPhase("idle");
        if (result.error) {
          setError(result.error);
        } else if (result.text) {
          setError(undefined);
          onTextRef.current(result.text);
        }
      })();
      return;
    }
    setError(undefined);
    const recorder = new VoiceRecorderProcess();
    const { error: startError } = recorder.start();
    if (startError) {
      setError(startError);
      return;
    }
    recorderRef.current = recorder;
    startedAtRef.current = Date.now();
    setElapsedSeconds(0);
    setPhase("recording");
  }, [options.enabled, phase]);

  const cancel = useCallback(() => {
    if (phase !== "recording") {
      return false;
    }
    void recorderRef.current?.stop(true);
    recorderRef.current = undefined;
    setPhase("idle");
    return true;
  }, [phase]);

  return { phase, error, elapsedSeconds, toggle, cancel };
}
