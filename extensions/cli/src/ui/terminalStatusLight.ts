import { useEffect, useRef } from "react";

/** The terminal title identifies TNT, the session, and whether a turn runs. */
export type SessionStatus = "idle" | "working" | "waiting";
export const TITLE_ANIMATION_INTERVAL_MS = 480;
export const TITLE_MAX_LENGTH = 100;

/**
 * The two half-filled circles the title alternates while a turn runs, the way
 * the reference CLI signals work in the tab strip. A still frame reads as a
 * frozen session, so the pair only makes sense while alternating.
 */
export const TITLE_WORKING_FRAMES = ["\u25D0", "\u25D1"] as const;

export function sessionTitle(
  status: SessionStatus,
  sessionName: string,
  elapsedMs = 0,
): string {
  const name = sessionName.trim();
  const label = `TNT${name ? ` ${name}` : ""}`;
  if (status !== "working") {
    return label;
  }
  const frame =
    TITLE_WORKING_FRAMES[
      Math.floor(elapsedMs / TITLE_ANIMATION_INTERVAL_MS) %
        TITLE_WORKING_FRAMES.length
    ];
  return `${frame} ${label}`;
}

const TITLE_CONTROL_CHARS = /[\u0000-\u001f\u007f]/g;

export function writeTerminalTitle(text: string): void {
  if (!process.stdout.isTTY) return;
  const clean = Array.from(text.replace(TITLE_CONTROL_CHARS, "")).slice(
    0,
    TITLE_MAX_LENGTH,
  );
  process.stdout.write(`\x1b]0;${clean.join("")}\x07`);
}

export function useTerminalStatusLight(
  status: SessionStatus,
  sessionName: string,
): void {
  const nameRef = useRef(sessionName);
  nameRef.current = sessionName;

  useEffect(() => {
    if (status !== "working") {
      writeTerminalTitle(sessionTitle(status, sessionName));
      return;
    }
    const startedAt = Date.now();
    writeTerminalTitle(sessionTitle(status, sessionName, 0));
    const timer = setInterval(() => {
      writeTerminalTitle(
        sessionTitle(status, sessionName, Date.now() - startedAt),
      );
    }, TITLE_ANIMATION_INTERVAL_MS);
    return () => clearInterval(timer);
  }, [status, sessionName]);

  useEffect(
    () => () => {
      writeTerminalTitle(sessionTitle("idle", nameRef.current));
    },
    [],
  );
}
