import {
  ArrowLeftIcon,
  ArrowRightIcon,
  ChatBubbleLeftIcon,
  Cog6ToothIcon,
  CommandLineIcon,
  ComputerDesktopIcon,
  DocumentTextIcon,
  FunnelIcon,
  MagnifyingGlassIcon,
  PencilSquareIcon,
  PlusIcon,
  Squares2X2Icon,
  XMarkIcon,
} from "@heroicons/react/24/outline";
import type { BaseSessionMetadata } from "core";
import {
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useNavigate } from "react-router-dom";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { useAppDispatch, useAppSelector } from "../../redux/hooks";
import { selectSelectedChatModel } from "../../redux/slices/configSlice";
import { newSession } from "../../redux/slices/sessionSlice";
import {
  deleteSession,
  getSession,
  loadSession,
  refreshSessionMetadata,
  saveCurrentSession,
  updateSession,
} from "../../redux/thunks/session";
import ChangesPanel from "./ChangesPanel";
import FilesPanel from "./FilesPanel";
import {
  changeStatsFromHistory,
  closeTab,
  countRunning,
  ensureTab,
  filterSessions,
  formatSessionAge,
  groupSessions,
  workspaceLabel,
  type SessionRunStatus,
} from "./agentWindowLogic";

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

type RightTab = "changes" | "files" | "context";

function StatusDot({
  status,
  unread,
}: {
  status?: SessionRunStatus;
  unread?: boolean;
}) {
  if (!status && !unread) {
    return <span className="agent-window-dot is-idle" aria-hidden="true" />;
  }
  const label = status ?? "unread";
  return (
    <span
      className={`agent-window-dot is-${status ?? "unread"}`}
      title={label}
      aria-label={label}
    />
  );
}

/**
 * Agent-window shell (layout aligned with the reference Agents Window):
 * session rail | conversation (existing Chat) | right panel + icon rail.
 * Every control is wired to real state: session files via history/*
 * messages, git via git/* messages, run status from engine events.
 * Surfaces TNT does not have (cloud agents, canvas, automation page,
 * environment migration, tiled multi-chat) are absent, not faked.
 */
export default function AgentWindowShell({
  children,
}: {
  children: React.ReactNode;
}) {
  const dispatch = useAppDispatch();
  const navigate = useNavigate();
  const ideMessenger = useContext(IdeMessengerContext);
  const sessions = useAppSelector((state) => state.session.allSessionMetadata);
  const currentId = useAppSelector((state) => state.session.id);
  const title = useAppSelector((state) => state.session.title);
  const history = useAppSelector((state) => state.session.history);
  const isStreaming = useAppSelector((state) => state.session.isStreaming);
  const runStates = useAppSelector((state) => state.session.sessionRunStates);
  const contextPercentage = useAppSelector(
    (state) => state.session.contextPercentage,
  );
  const model = useAppSelector(selectSelectedChatModel);

  const [search, setSearch] = useState("");
  const [includeArchived, setIncludeArchived] = useState(false);
  const [filterOpen, setFilterOpen] = useState(false);
  const [railCollapsed, setRailCollapsed] = useState(false);
  const [rightTab, setRightTab] = useState<RightTab | null>("changes");
  const [tabs, setTabs] = useState<string[]>([]);
  const [renamingId, setRenamingId] = useState<string | null>(null);
  const [renameValue, setRenameValue] = useState("");
  const [confirmDeleteId, setConfirmDeleteId] = useState<string | null>(null);
  const [menu, setMenu] = useState<{ id: string; x: number; y: number } | null>(
    null,
  );
  const [error, setError] = useState<string | null>(null);
  const [branchInfo, setBranchInfo] = useState<{
    branch: string | null;
    branches: string[];
  }>({ branch: null, branches: [] });
  const searchRef = useRef<HTMLInputElement>(null);
  const navRef = useRef<{ back: string[]; forward: string[] }>({
    back: [],
    forward: [],
  });
  const [, setNavTick] = useState(0);

  const workspacePaths: string[] = (window as any).workspacePaths ?? [];
  const currentMetadata = sessions.find((s) => s.sessionId === currentId);
  const workspaceDirectory =
    currentMetadata?.workspaceDirectory || workspacePaths[0] || undefined;

  useEffect(() => {
    void dispatch(refreshSessionMetadata({}));
  }, [dispatch, currentId, history.length]);

  useEffect(() => {
    setTabs((prev) => ensureTab(prev, currentId));
  }, [currentId]);

  const refreshBranch = useCallback(async () => {
    const response = await ideMessenger.request("git/changes", {
      workspaceDirectory,
    });
    if (response.status === "success") {
      setBranchInfo({
        branch: response.content.branch,
        branches: response.content.branches,
      });
    }
  }, [ideMessenger, workspaceDirectory]);

  useEffect(() => {
    void refreshBranch();
  }, [refreshBranch, isStreaming]);

  const groups = useMemo(
    () => groupSessions(filterSessions(sessions, { search, includeArchived })),
    [sessions, search, includeArchived],
  );
  const runningCount = countRunning(runStates);
  const stats = useMemo(
    () => changeStatsFromHistory(history as never),
    [history],
  );
  const reviewStats =
    stats.lastTurn.fileCount > 0 ? stats.lastTurn : stats.session;
  const reviewLabel = stats.lastTurn.fileCount > 0 ? "Last turn" : "Session";

  const openSession = useCallback(
    async (sessionId: string, recordNav = true) => {
      if (sessionId === currentId) {
        return;
      }
      if (recordNav) {
        navRef.current.back.push(currentId);
        navRef.current.forward = [];
        setNavTick((t) => t + 1);
      }
      setTabs((prev) => ensureTab(prev, sessionId));
      const meta = sessions.find((s) => s.sessionId === sessionId);
      if (meta?.unread) {
        void ideMessenger
          .request("history/setFlags", { id: sessionId, unread: false })
          .then(() => dispatch(refreshSessionMetadata({})));
      }
      await dispatch(loadSession({ sessionId, saveCurrentSession: true }));
    },
    [currentId, dispatch, ideMessenger, sessions],
  );

  const goBack = () => {
    const target = navRef.current.back.pop();
    if (!target) {
      return;
    }
    navRef.current.forward.push(currentId);
    setNavTick((t) => t + 1);
    void openSession(target, false);
  };
  const goForward = () => {
    const target = navRef.current.forward.pop();
    if (!target) {
      return;
    }
    navRef.current.back.push(currentId);
    setNavTick((t) => t + 1);
    void openSession(target, false);
  };

  const newChat = async () => {
    await dispatch(
      saveCurrentSession({ openNewSession: true, generateTitle: true }),
    );
    dispatch(newSession());
  };

  const setFlags = async (
    sessionId: string,
    flags: { pinned?: boolean; archived?: boolean; unread?: boolean },
  ) => {
    const response = await ideMessenger.request("history/setFlags", {
      id: sessionId,
      ...flags,
    });
    if (response.status === "error") {
      setError(response.error);
      return;
    }
    setError(null);
    await dispatch(refreshSessionMetadata({}));
  };

  const forkSession = async (sessionId: string) => {
    if (sessionId === currentId && history.length > 0) {
      await dispatch(
        saveCurrentSession({ openNewSession: false, generateTitle: true }),
      );
    }
    const response = await ideMessenger.request("history/fork", {
      id: sessionId,
    });
    if (response.status === "error") {
      setError(response.error);
      return;
    }
    setError(null);
    await dispatch(refreshSessionMetadata({}));
    await openSession(response.content.sessionId);
  };

  const commitRename = async (session: BaseSessionMetadata) => {
    const nextTitle = renameValue.trim();
    setRenamingId(null);
    if (!nextTitle || nextTitle === session.title) {
      return;
    }
    try {
      const full = await getSession(ideMessenger, session.sessionId);
      await dispatch(updateSession({ ...full, title: nextTitle }));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  };

  const removeSession = async (sessionId: string) => {
    setConfirmDeleteId(null);
    const { tabs: nextTabs, nextActiveId } = closeTab(
      tabs,
      sessionId,
      currentId,
    );
    setTabs(nextTabs);
    await dispatch(deleteSession(sessionId));
    if (nextActiveId && nextActiveId !== sessionId) {
      await openSession(nextActiveId, false);
    }
  };

  const closeSessionTab = (sessionId: string) => {
    const { tabs: nextTabs, nextActiveId } = closeTab(
      tabs,
      sessionId,
      currentId,
    );
    setTabs(nextTabs);
    if (nextActiveId) {
      void openSession(nextActiveId, false);
    } else if (nextTabs.length === 0) {
      void newChat();
    }
  };

  const checkoutBranch = async (branch: string) => {
    const response = await ideMessenger.request("git/checkoutBranch", {
      workspaceDirectory,
      branch,
    });
    setError(response.status === "error" ? response.error : null);
    await refreshBranch();
  };

  const tabTitle = (sessionId: string): string => {
    if (sessionId === currentId) {
      return title;
    }
    return (
      sessions.find((s) => s.sessionId === sessionId)?.title ?? "New Agent"
    );
  };

  const branchSelect = branchInfo.branches.length > 0 && (
    <label className="agent-window-branch" title="Git branch (checkout)">
      <select
        value={branchInfo.branch ?? ""}
        onChange={(e) => void checkoutBranch(e.target.value)}
        aria-label="Git branch"
      >
        {branchInfo.branch === null && <option value="">detached HEAD</option>}
        {branchInfo.branches.map((b) => (
          <option key={b} value={b}>
            {b}
          </option>
        ))}
      </select>
    </label>
  );

  const renderSessionRow = (session: BaseSessionMetadata) => {
    const isActive = session.sessionId === currentId;
    const status = runStates[session.sessionId]?.status;
    if (renamingId === session.sessionId) {
      return (
        <div key={session.sessionId} className="agent-window-session is-active">
          <input
            className="agent-window-rename-input"
            value={renameValue}
            autoFocus
            onChange={(e) => setRenameValue(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                void commitRename(session);
              } else if (e.key === "Escape") {
                setRenamingId(null);
              }
            }}
            onBlur={() => void commitRename(session)}
            aria-label="Rename session"
          />
        </div>
      );
    }
    return (
      <div
        key={session.sessionId}
        className={
          "agent-window-session" +
          (isActive ? " is-active" : "") +
          (session.unread ? " is-unread" : "") +
          (session.archived ? " is-archived" : "")
        }
        onContextMenu={(e) => {
          e.preventDefault();
          setMenu({ id: session.sessionId, x: e.clientX, y: e.clientY });
        }}
      >
        <button
          type="button"
          className="agent-window-session-main"
          title={session.title}
          onClick={() => void openSession(session.sessionId)}
        >
          <StatusDot status={status} unread={session.unread} />
          <span className="agent-window-session-title">{session.title}</span>
          {session.archived && (
            <span className="agent-window-archived-badge">archived</span>
          )}
          <span className="agent-window-session-date">
            {formatSessionAge(session.dateCreated)}
          </span>
        </button>
        <span className="agent-window-session-actions">
          <button
            type="button"
            title={session.pinned ? "Unpin" : "Pin"}
            onClick={() =>
              void setFlags(session.sessionId, { pinned: !session.pinned })
            }
          >
            {session.pinned ? "Unpin" : "Pin"}
          </button>
          <button
            type="button"
            title="Rename"
            onClick={() => {
              setRenameValue(session.title);
              setRenamingId(session.sessionId);
            }}
          >
            Rename
          </button>
          <button
            type="button"
            title={session.archived ? "Unarchive" : "Archive"}
            onClick={() =>
              void setFlags(session.sessionId, {
                archived: !session.archived,
              })
            }
          >
            {session.archived ? "Unarchive" : "Archive"}
          </button>
          {confirmDeleteId === session.sessionId ? (
            <button
              type="button"
              className="is-danger"
              title="Permanently delete session file"
              onClick={() => void removeSession(session.sessionId)}
            >
              Confirm delete
            </button>
          ) : (
            <button
              type="button"
              title="Delete session"
              onClick={() => setConfirmDeleteId(session.sessionId)}
            >
              Delete
            </button>
          )}
        </span>
      </div>
    );
  };

  const menuSession = menu
    ? sessions.find((s) => s.sessionId === menu.id)
    : undefined;

  return (
    <div
      className={
        "agent-window-shell" + (railCollapsed ? " is-rail-collapsed" : "")
      }
      onClick={() => {
        setMenu(null);
        setFilterOpen(false);
      }}
    >
      {!railCollapsed && (
        <aside className="agent-window-rail" aria-label="Sessions">
          <div className="agent-window-rail-toprow">
            <button
              type="button"
              className="agent-window-icon-btn"
              title="Hide sidebar"
              onClick={() => setRailCollapsed(true)}
            >
              <Squares2X2Icon className="h-4 w-4" />
            </button>
            <button
              type="button"
              className="agent-window-icon-btn"
              title="Search sessions"
              onClick={() => searchRef.current?.focus()}
            >
              <MagnifyingGlassIcon className="h-4 w-4" />
            </button>
            <button
              type="button"
              className="agent-window-icon-btn"
              title="Back"
              disabled={navRef.current.back.length === 0}
              onClick={goBack}
            >
              <ArrowLeftIcon className="h-4 w-4" />
            </button>
            <button
              type="button"
              className="agent-window-icon-btn"
              title="Forward"
              disabled={navRef.current.forward.length === 0}
              onClick={goForward}
            >
              <ArrowRightIcon className="h-4 w-4" />
            </button>
            {runningCount > 0 && (
              <span
                className="agent-window-running-badge"
                title={`${runningCount} session(s) running`}
              >
                {runningCount} running
              </span>
            )}
          </div>

          <nav className="agent-window-rail-nav" aria-label="Agent window">
            <button type="button" onClick={() => void newChat()}>
              <PlusIcon className="h-4 w-4" /> New chat
            </button>
            <button
              type="button"
              title="Plugins, MCP, skills and hooks"
              onClick={() => navigate("/config?tab=plugins")}
            >
              <Squares2X2Icon className="h-4 w-4" /> Customize
            </button>
            <button
              type="button"
              onClick={() => navigate("/config?tab=settings")}
            >
              <Cog6ToothIcon className="h-4 w-4" /> Settings
            </button>
          </nav>

          <input
            ref={searchRef}
            className="agent-window-search"
            placeholder="Search sessions"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />

          <div className="agent-window-session-list">
            {groups.length === 0 && (
              <div className="agent-window-empty">No sessions</div>
            )}
            {groups.map((group) => (
              <section key={group.key} className="agent-window-group">
                <h3 className="agent-window-group-label">{group.label}</h3>
                {group.sessions.map(renderSessionRow)}
              </section>
            ))}
          </div>

          <div className="agent-window-rail-bottom">
            <button
              type="button"
              className="agent-window-icon-btn"
              title="Settings"
              onClick={() => navigate("/config?tab=settings")}
            >
              <Cog6ToothIcon className="h-4 w-4" />
            </button>
            <span className="agent-window-rail-bottom-spacer" />
            <div className="agent-window-filter-wrap">
              <button
                type="button"
                className="agent-window-icon-btn"
                title="Filter sessions"
                aria-expanded={filterOpen}
                onClick={(e) => {
                  e.stopPropagation();
                  setFilterOpen((open) => !open);
                }}
              >
                <FunnelIcon className="h-4 w-4" />
              </button>
              {filterOpen && (
                <div
                  className="agent-window-filter-menu"
                  onClick={(e) => e.stopPropagation()}
                >
                  <label>
                    <input
                      type="checkbox"
                      checked={includeArchived}
                      onChange={(e) => setIncludeArchived(e.target.checked)}
                    />{" "}
                    Include Archived
                  </label>
                </div>
              )}
            </div>
          </div>
        </aside>
      )}

      <main className="agent-window-main">
        <div className="agent-window-topbar">
          {railCollapsed && (
            <button
              type="button"
              className="agent-window-icon-btn"
              title="Show sidebar"
              onClick={() => setRailCollapsed(false)}
            >
              <Squares2X2Icon className="h-4 w-4" />
            </button>
          )}
          <div
            className="agent-window-tabs"
            role="tablist"
            aria-label="Open sessions"
          >
            {tabs.map((sessionId) => (
              <span
                key={sessionId}
                role="tab"
                aria-selected={sessionId === currentId}
                className={
                  "agent-window-tab" +
                  (sessionId === currentId ? " is-active" : "")
                }
              >
                <button
                  type="button"
                  className="agent-window-tab-main"
                  title={tabTitle(sessionId)}
                  onClick={() => void openSession(sessionId)}
                >
                  <StatusDot status={runStates[sessionId]?.status} />
                  <span className="agent-window-tab-title">
                    {tabTitle(sessionId)}
                  </span>
                </button>
                <button
                  type="button"
                  className="agent-window-tab-close"
                  title="Close tab"
                  onClick={() => closeSessionTab(sessionId)}
                >
                  <XMarkIcon className="h-3 w-3" />
                </button>
              </span>
            ))}
            <button
              type="button"
              className="agent-window-icon-btn"
              title="New chat"
              onClick={() => void newChat()}
            >
              <PlusIcon className="h-4 w-4" />
            </button>
          </div>
          <span className="agent-window-topbar-spacer" />
          {runningCount > 0 && (
            <span className="agent-window-running-badge">
              {runningCount} running
            </span>
          )}
          <button
            type="button"
            className="agent-window-new-btn"
            title="Fork this conversation into a new session"
            disabled={history.length === 0}
            onClick={() => void forkSession(currentId)}
          >
            Fork
          </button>
          <button
            type="button"
            className="agent-window-new-btn"
            title="Close the Agent window and return to the IDE"
            onClick={() =>
              void ideMessenger.request("vscode/openEditorWindow", undefined)
            }
          >
            <ComputerDesktopIcon className="h-4 w-4" /> IDE
          </button>
          <button
            type="button"
            className="agent-window-new-btn"
            title={rightTab ? "Hide right panel" : "Show right panel"}
            onClick={() => setRightTab(rightTab ? null : "changes")}
          >
            {rightTab ? "Hide panel" : "Show panel"}
          </button>
        </div>

        {history.length === 0 && (
          <div className="agent-window-empty-strip">
            <span className="agent-window-strip-item" title="Workspace">
              {workspaceLabel(workspaceDirectory ?? "")}
            </span>
            {branchSelect}
            <span className="agent-window-strip-item" title="Runs locally">
              This computer
            </span>
          </div>
        )}

        <div className="agent-window-chat-wrap">
          {children}
          {reviewStats.fileCount > 0 && (
            <button
              type="button"
              className="agent-window-review-pill"
              title="Open Changes"
              onClick={() => setRightTab("changes")}
            >
              Review · {reviewLabel}: {reviewStats.fileCount} file
              {reviewStats.fileCount === 1 ? "" : "s"}
              {reviewStats.additions > 0 && (
                <span className="agent-window-add">
                  {" "}
                  +{reviewStats.additions}
                </span>
              )}
              {reviewStats.deletions > 0 && (
                <span className="agent-window-del">
                  {" "}
                  −{reviewStats.deletions}
                </span>
              )}
            </button>
          )}
        </div>

        <div className="agent-window-footer">
          {branchSelect}
          <span className="agent-window-strip-item">
            {workspaceLabel(workspaceDirectory ?? "")}
          </span>
          <span className="agent-window-strip-item">This computer</span>
          {error && <span className="agent-window-error">{error}</span>}
          <span className="agent-window-topbar-spacer" />
          {contextPercentage !== undefined && (
            <span
              className="agent-window-context-ring"
              title={`Context used: ${Math.round(contextPercentage * 100)}%`}
            >
              {Math.round(contextPercentage * 100)}%
            </span>
          )}
        </div>
      </main>

      {rightTab && (
        <aside className="agent-window-context" aria-label="Right panel">
          <div className="agent-window-right-tabs" role="tablist">
            {(
              [
                ["changes", "Changes"],
                ["files", "Files"],
                ["context", "Context"],
              ] as [RightTab, string][]
            ).map(([id, label]) => (
              <button
                key={id}
                type="button"
                role="tab"
                aria-selected={rightTab === id}
                className={
                  "agent-window-right-tab" +
                  (rightTab === id ? " is-active" : "")
                }
                onClick={() => setRightTab(id)}
              >
                {label}
              </button>
            ))}
            <span className="agent-window-topbar-spacer" />
            <button
              type="button"
              className="agent-window-icon-btn"
              title="Hide panel"
              onClick={() => setRightTab(null)}
            >
              <XMarkIcon className="h-4 w-4" />
            </button>
          </div>
          {rightTab === "changes" && (
            <ChangesPanel workspaceDirectory={workspaceDirectory} />
          )}
          {rightTab === "files" && (
            <FilesPanel workspaceDirectory={workspaceDirectory} />
          )}
          {rightTab === "context" && (
            <dl className="agent-window-context-list">
              <dt>Session</dt>
              <dd>{title}</dd>
              <dt>Model</dt>
              <dd>{model?.title ?? "—"}</dd>
              <dt>Messages</dt>
              <dd>{history.length}</dd>
              <dt>Context used</dt>
              <dd>
                {contextPercentage === undefined
                  ? "—"
                  : `${Math.round(contextPercentage * 100)}%`}
              </dd>
              <dt>Status</dt>
              <dd>{runStates[currentId]?.status ?? "idle"}</dd>
              <dt>Workspace</dt>
              <dd>{workspaceDirectory ?? "—"}</dd>
            </dl>
          )}
        </aside>
      )}

      <div className="agent-window-icon-rail" aria-label="Panels">
        <button
          type="button"
          className={rightTab === "changes" ? "is-active" : ""}
          title="Changes"
          onClick={() =>
            setRightTab(rightTab === "changes" ? null : "changes")
          }
        >
          ±
        </button>
        <button
          type="button"
          className={rightTab === "files" ? "is-active" : ""}
          title="Files"
          onClick={() => setRightTab(rightTab === "files" ? null : "files")}
        >
          <DocumentTextIcon className="h-4 w-4" />
        </button>
        <button
          type="button"
          className={rightTab === "context" ? "is-active" : ""}
          title="Context"
          onClick={() =>
            setRightTab(rightTab === "context" ? null : "context")
          }
        >
          <ChatBubbleLeftIcon className="h-4 w-4" />
        </button>
        <button
          type="button"
          title="Terminal"
          onClick={() =>
            void ideMessenger.request("vscode/openTerminal", undefined)
          }
        >
          <CommandLineIcon className="h-4 w-4" />
        </button>
        <button
          type="button"
          title="Rename current session"
          onClick={() => {
            const meta = sessions.find((s) => s.sessionId === currentId);
            if (meta) {
              setRenameValue(meta.title);
              setRenamingId(meta.sessionId);
              setRailCollapsed(false);
            }
          }}
        >
          <PencilSquareIcon className="h-4 w-4" />
        </button>
      </div>

      {menu && menuSession && (
        <div
          className="agent-window-context-menu"
          style={{ left: menu.x, top: menu.y }}
          onClick={(e) => e.stopPropagation()}
          role="menu"
        >
          <button
            type="button"
            onClick={() => {
              void setFlags(menuSession.sessionId, {
                pinned: !menuSession.pinned,
              });
              setMenu(null);
            }}
          >
            {menuSession.pinned ? "Unpin" : "Pin"}
          </button>
          <button
            type="button"
            onClick={() => {
              setRenameValue(menuSession.title);
              setRenamingId(menuSession.sessionId);
              setMenu(null);
            }}
          >
            Rename
          </button>
          <button
            type="button"
            onClick={() => {
              void setFlags(menuSession.sessionId, {
                unread: !menuSession.unread,
              });
              setMenu(null);
            }}
          >
            {menuSession.unread ? "Mark as read" : "Mark as unread"}
          </button>
          <button
            type="button"
            onClick={() => {
              void forkSession(menuSession.sessionId);
              setMenu(null);
            }}
          >
            Fork
          </button>
          <button
            type="button"
            onClick={() => {
              void setFlags(menuSession.sessionId, {
                archived: !menuSession.archived,
              });
              setMenu(null);
            }}
          >
            {menuSession.archived ? "Unarchive" : "Archive"}
          </button>
          <button
            type="button"
            className="is-danger"
            onClick={() => {
              setConfirmDeleteId(menuSession.sessionId);
              setMenu(null);
            }}
          >
            Delete…
          </button>
        </div>
      )}
    </div>
  );
}
