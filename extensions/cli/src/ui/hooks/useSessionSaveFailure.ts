import { useEffect, useState } from "react";

import {
  getLastSessionSaveFailure,
  subscribeSessionSaveStatus,
  type SessionSaveFailure,
} from "../../session/saveStatus.js";

/** The current session-save failure, re-rendered when a save succeeds or fails. */
export function useSessionSaveFailure(): SessionSaveFailure | null {
  const [failure, setFailure] = useState<SessionSaveFailure | null>(() =>
    getLastSessionSaveFailure(),
  );

  useEffect(() => {
    const sync = () => {
      const next = getLastSessionSaveFailure();
      setFailure((current) => (current === next ? current : next));
    };
    sync();
    return subscribeSessionSaveStatus(sync);
  }, []);

  return failure;
}
