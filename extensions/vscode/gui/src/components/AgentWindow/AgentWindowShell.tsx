import { useEffect, useMemo, useState } from "react";
import { useAppDispatch, useAppSelector } from "../../redux/hooks";
import { selectSelectedChatModel } from "../../redux/slices/configSlice";
import { newSession } from "../../redux/slices/sessionSlice";
import {
  loadSession,
  refreshSessionMetadata,
  saveCurrentSession,
} from "../../redux/thunks/session";

/** True when this GUI instance runs in the Agent window surface. */
export function isAgentWindowSurface(): boolean {
  if (typeof window === "undefined") {
    return false;
  }
  if ((window as any).tntSurface === "agentWindow") {
    return true;
  }
  // Preview/dev only: ?surface=agent renders the shell in a browser.
  return new URLSearchParams(window.location.search).get("surface") === "agent";
}

function formatDate(value: string | number | undefined): string {
  if (!value) {
    return "";
  }
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? "" : date.toLocaleDateString();
}

/**
 * Agent-window layout: session rail (left), conversation (center, the
 * existing Chat page passed as children), context panel (right, toggleable).
 * Layout only — all data comes from the same redux store / session files
 * the IDE sidebar uses, so both surfaces share one session store.
 */
export default function AgentWindowShell({
  children,
}: {
  children: React.ReactNode;
}) {
  const dispatch = useAppDispatch();
  const sessions = useAppSelector((state) => state.session.allSessionMetadata);
  const currentId = useAppSelector((state) => state.session.id);
  const title = useAppSelector((state) => state.session.title);
  const historyLength = useAppSelector((state) => state.session.history.length);
  const contextPercentage = useAppSelector(
    (state) => state.session.contextPercentage,
  );
  const model = useAppSelector(selectSelectedChatModel);
  const [search, setSearch] = useState("");
  const [showContext, setShowContext] = useState(true);

  useEffect(() => {
    void dispatch(refreshSessionMetadata({}));
  }, [dispatch, currentId, historyLength]);

  const filtered = useMemo(() => {
    const term = search.trim().toLowerCase();
    return [...sessions]
      .filter((s) => !term || s.title.toLowerCase().includes(term))
      .sort(
        (a, b) =>
          new Date(b.dateCreated).getTime() - new Date(a.dateCreated).getTime(),
      );
  }, [sessions, search]);

  const workspacePaths: string[] = (window as any).workspacePaths ?? [];

  return (
    <div className="agent-window-shell">
      <aside className="agent-window-rail" aria-label="Sessions">
        <div className="agent-window-rail-header">
          <span className="agent-window-rail-title">Agents</span>
          <button
            type="button"
            className="agent-window-new-btn"
            onClick={() => {
              void dispatch(
                saveCurrentSession({
                  openNewSession: true,
                  generateTitle: true,
                }),
              ).then(() => dispatch(newSession()));
            }}
          >
            + New Agent
          </button>
        </div>
        <input
          className="agent-window-search"
          placeholder="Search sessions"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />
        <div className="agent-window-session-list">
          {filtered.length === 0 && (
            <div className="agent-window-empty">No sessions yet</div>
          )}
          {filtered.map((session) => (
            <button
              key={session.sessionId}
              type="button"
              className={
                "agent-window-session" +
                (session.sessionId === currentId ? " is-active" : "")
              }
              onClick={() =>
                void dispatch(
                  loadSession({
                    sessionId: session.sessionId,
                    saveCurrentSession: true,
                  }),
                )
              }
            >
              <span className="agent-window-session-title">
                {session.title}
              </span>
              <span className="agent-window-session-date">
                {formatDate(session.dateCreated)}
              </span>
            </button>
          ))}
        </div>
      </aside>

      <main className="agent-window-main">{children}</main>

      {showContext && (
        <aside className="agent-window-context" aria-label="Context">
          <div className="agent-window-rail-header">
            <span className="agent-window-rail-title">Context</span>
            <button
              type="button"
              className="agent-window-new-btn"
              onClick={() => setShowContext(false)}
            >
              Hide
            </button>
          </div>
          <dl className="agent-window-context-list">
            <dt>Session</dt>
            <dd>{title}</dd>
            <dt>Model</dt>
            <dd>{model?.title ?? "—"}</dd>
            <dt>Messages</dt>
            <dd>{historyLength}</dd>
            <dt>Context used</dt>
            <dd>
              {contextPercentage === undefined
                ? "—"
                : `${Math.round(contextPercentage)}%`}
            </dd>
            <dt>Workspace</dt>
            <dd>
              {workspacePaths.length
                ? workspacePaths
                    .map((p) => decodeURIComponent(p.replace(/^file:\/\//, "")))
                    .join("\n")
                : "—"}
            </dd>
          </dl>
        </aside>
      )}
      {!showContext && (
        <button
          type="button"
          className="agent-window-context-show"
          onClick={() => setShowContext(true)}
        >
          Context
        </button>
      )}
    </div>
  );
}
