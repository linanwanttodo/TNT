import {
  CheckIcon,
  ClockIcon,
  Cog6ToothIcon,
  MagnifyingGlassIcon,
  PlusIcon,
  XMarkIcon,
} from "@heroicons/react/24/outline";
import React, { useCallback, useEffect, useState } from "react";
import { useDispatch, useSelector } from "react-redux";
import { useNavigate } from "react-router-dom";
import { newSession } from "../../redux/slices/sessionSlice";
import {
  addTab,
  handleSessionChange,
  removeTab,
  setActiveTab,
  setTabs,
} from "../../redux/slices/tabsSlice";
import { AppDispatch, RootState } from "../../redux/store";
import { loadSession, saveCurrentSession } from "../../redux/thunks/session";
import { CONFIG_ROUTES } from "../../util/navigation";

export const TabBar = React.forwardRef<HTMLDivElement>((_, ref) => {
  const dispatch = useDispatch<AppDispatch>();
  const navigate = useNavigate();
  const currentSessionId = useSelector((state: RootState) => state.session.id);
  const currentSessionTitle = useSelector(
    (state: RootState) => state.session.title,
  );
  const hasHistory = useSelector(
    (state: RootState) => state.session.history.length > 0,
  );
  const tabs = useSelector((state: RootState) => state.tabs.tabs);
  const allSessionMetadata = useSelector(
    (state: RootState) => state.session.allSessionMetadata,
  );
  const [historyOpen, setHistoryOpen] = useState(false);
  const [historyQuery, setHistoryQuery] = useState("");

  const generateId = useCallback(() => {
    return Date.now().toString(36) + Math.random().toString(36).substring(2);
  }, []);

  useEffect(() => {
    if (!currentSessionId) return;
    dispatch(
      handleSessionChange({
        currentSessionId,
        currentSessionTitle,
        newTabId: generateId(),
      }),
    );
  }, [currentSessionId, currentSessionTitle]);

  const handleNewTab = useCallback(
    async (openNewSession: boolean) => {
      if (hasHistory) {
        await dispatch(
          saveCurrentSession({ openNewSession, generateTitle: true }),
        );
      }
      dispatch(newSession());
      dispatch(
        addTab({
          id: generateId(),
          title: "New Agent",
          isActive: true,
          sessionId: undefined,
        }),
      );
    },
    [dispatch, generateId, hasHistory],
  );

  useEffect(() => {
    if (!tabs.length) {
      void handleNewTab(false);
    }
  }, [tabs.length, handleNewTab]);

  const handleTabClick = async (id: string) => {
    const targetTab = tabs.find((tab) => tab.id === id);
    if (!targetTab) return;
    if (targetTab.sessionId) {
      await dispatch(
        loadSession({
          sessionId: targetTab.sessionId,
          saveCurrentSession: hasHistory,
        }),
      );
    }
    dispatch(setActiveTab(id));
  };

  const handleTabClose = async (id: string) => {
    const isClosingActive = tabs.find((tab) => tab.id === id)?.isActive;
    const filtered = tabs.filter((tab) => tab.id !== id);
    if (isClosingActive) {
      const lastTab = filtered[filtered.length - 1];
      if (filtered.length) {
        await handleTabClick(lastTab.id);
        dispatch(
          setTabs(
            filtered.map((tab, i) => ({
              ...tab,
              isActive: i === filtered.length - 1,
            })),
          ),
        );
      } else {
        dispatch(setTabs([]));
        dispatch(newSession());
      }
    } else {
      dispatch(removeTab(id));
    }
  };

  return (
    <div ref={ref} className="agent-navbar">
      <div className="agent-navbar-tabs">
        {tabs
          .filter((tab) => tab.title)
          .map((tab) => (
            <div
              key={tab.id}
              className={`agent-tab group ${tab.isActive ? "agent-tab-active" : ""}`}
              onClick={() => void handleTabClick(tab.id)}
            >
              <span className="agent-tab-title">{tab.title}</span>
              <button
                className="agent-tab-close"
                onClick={(e) => {
                  e.stopPropagation();
                  void handleTabClose(tab.id);
                }}
              >
                <XMarkIcon width={10} height={10} />
              </button>
            </div>
          ))}
      </div>
      <div className="agent-navbar-actions">
        <button
          className="agent-icon-btn"
          onClick={() => void handleNewTab(true)}
          title="New agent"
        >
          <PlusIcon className="h-3.5 w-3.5" />
        </button>
        <button
          className="agent-icon-btn"
          data-open={historyOpen}
          onClick={() => setHistoryOpen((value) => !value)}
          title="History"
        >
          <ClockIcon className="h-3.5 w-3.5" />
        </button>
        <button
          className="agent-icon-btn"
          onClick={() => navigate(CONFIG_ROUTES.SETTINGS)}
          title="Settings"
        >
          <Cog6ToothIcon className="h-3.5 w-3.5" />
        </button>
      </div>
      {historyOpen && (
        <div
          className="agent-popover agent-history-popover"
          onMouseLeave={() => setHistoryOpen(false)}
        >
          <label className="agent-search-row">
            <MagnifyingGlassIcon className="h-3.5 w-3.5" />
            <input
              placeholder="Search Agents..."
              value={historyQuery}
              onChange={(event) => setHistoryQuery(event.target.value)}
              onKeyDown={(event) => event.stopPropagation()}
            />
          </label>
          <div className="agent-menu-sep" />
          {(["week", "older"] as const).map((group) => {
            const items = allSessionMetadata.filter((session) => {
              const matchesQuery = session.title
                .toLowerCase()
                .includes(historyQuery.toLowerCase());
              if (!matchesQuery) return false;
              const sevenDays = 7 * 86_400_000;
              const isRecent =
                Date.now() - Date.parse(session.dateCreated) < sevenDays;
              return group === "week" ? isRecent : !isRecent;
            });
            if (!items.length) return null;
            return (
              <div key={group}>
                <div className="agent-menu-heading">
                  {group === "week" ? "Previous 7 days" : "Older"}
                </div>
                {items.map((session) => (
                  <button
                    key={session.sessionId}
                    type="button"
                    className="agent-menu-item"
                    onClick={async () => {
                      await dispatch(
                        loadSession({
                          sessionId: session.sessionId,
                          saveCurrentSession: hasHistory,
                        }),
                      );
                      setHistoryOpen(false);
                    }}
                  >
                    <span className="line-clamp-1">{session.title}</span>
                    {session.sessionId === currentSessionId && (
                      <CheckIcon className="h-3 w-3 flex-shrink-0" />
                    )}
                  </button>
                ))}
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
});
