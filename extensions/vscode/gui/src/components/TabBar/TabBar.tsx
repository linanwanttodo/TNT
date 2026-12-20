import {
  CheckCircleIcon,
  ClockIcon,
  Cog6ToothIcon,
  MagnifyingGlassIcon,
  PlusIcon,
  UsersIcon,
  XMarkIcon,
} from "@heroicons/react/24/outline";
import React, { useCallback, useEffect, useRef, useState } from "react";
import { useDispatch, useSelector } from "react-redux";
import { groupSessionsByDate } from "../History/util";
import { useNavigate } from "react-router-dom";
import { useTranslation } from "../../i18n";
import { newSession } from "../../redux/slices/sessionSlice";
import { setHistoryPopoverMounted } from "../../redux/slices/uiSlice";
import {
  addTab,
  handleSessionChange,
  removeTab,
  setActiveTab,
  setTabs,
} from "../../redux/slices/tabsSlice";
import { AppDispatch, RootState } from "../../redux/store";
import { loadSession, saveCurrentSession } from "../../redux/thunks/session";
import { CONFIG_ROUTES, ROUTES, useOpenSettings } from "../../util/navigation";
import { WorkflowEntryButton } from "../workflow/WorkflowStream";

export const TabBar = React.forwardRef<HTMLDivElement>((_, ref) => {
  const { t } = useTranslation();
  const dispatch = useDispatch<AppDispatch>();
  const navigate = useNavigate();
  const openSettings = useOpenSettings();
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
  const [closeError, setCloseError] = useState<string | undefined>(undefined);
  const [historyQuery, setHistoryQuery] = useState("");
  const historySearchRef = useRef<HTMLInputElement>(null);
  const historyPopoverOpenRequests = useSelector(
    (state: RootState) => state.ui.historyPopoverOpenRequests,
  );
  const seenHistoryRequests = useRef(historyPopoverOpenRequests);

  // `/resume` with no argument opens this popover and focuses its search,
  // matching the CLI session selector's type-to-filter behaviour.
  useEffect(() => {
    if (historyPopoverOpenRequests > seenHistoryRequests.current) {
      seenHistoryRequests.current = historyPopoverOpenRequests;
      setHistoryOpen(true);
    }
  }, [historyPopoverOpenRequests]);

  // Register mount so /resume can tell the user when no history
  // popover is visible instead of dropping the request silently.
  useEffect(() => {
    dispatch(setHistoryPopoverMounted(true));
    return () => {
      dispatch(setHistoryPopoverMounted(false));
    };
  }, [dispatch]);

  useEffect(() => {
    if (historyOpen) {
      historySearchRef.current?.focus();
    }
  }, [historyOpen]);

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
          title: t("tabs.newAgent"),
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
    // Clicking the tab that is already showing must not reload its session:
    // a reload races any in-flight stream and re-saves the current history.
    if (
      targetTab.isActive ||
      (targetTab.sessionId && targetTab.sessionId === currentSessionId)
    ) {
      return;
    }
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
        // Closing the last tab discards the current view, so persist the
        // session first and keep the tab when saving fails.
        if (hasHistory) {
          try {
            await dispatch(
              saveCurrentSession({
                openNewSession: false,
                generateTitle: true,
              }),
            ).unwrap();
          } catch {
            setCloseError(t("tabs.saveFailed"));
            return;
          }
        }
        setCloseError(undefined);
        dispatch(setTabs([]));
        dispatch(newSession());
      }
    } else {
      dispatch(removeTab(id));
    }
  };

  const visibleTabs = tabs.filter((tab) => tab.title);

  return (
    <div ref={ref} className="agent-navbar">
      {visibleTabs.length > 0 && (
        <div className="agent-navbar-tabs">
          {visibleTabs.map((tab) => (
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
      )}
      {closeError && (
        <div className="agent-tab-error" role="alert">
          {closeError}
        </div>
      )}
      <div className="agent-navbar-actions">
        <button
          className="agent-icon-btn"
          onClick={() => void handleNewTab(true)}
          title={t("tabs.newAgent")}
        >
          <PlusIcon className="h-4 w-4" />
        </button>
        <button
          className="agent-icon-btn"
          data-open={historyOpen}
          onClick={() => setHistoryOpen((value) => !value)}
          title={t("tabs.history")}
        >
          <ClockIcon className="h-4 w-4" />
        </button>
        <WorkflowEntryButton />
        <button
          className="agent-icon-btn"
          onClick={() => navigate(ROUTES.MEETING)}
          title={t("tabs.meeting")}
        >
          <UsersIcon className="h-4 w-4" />
        </button>
        <button
          className="agent-icon-btn"
          onClick={() => openSettings("appearance")}
          title={t("tabs.settings")}
        >
          <Cog6ToothIcon className="h-4 w-4" />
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
              ref={historySearchRef}
              placeholder={t("tabs.searchAgents")}
              value={historyQuery}
              onChange={(event) => setHistoryQuery(event.target.value)}
              onKeyDown={(event) => event.stopPropagation()}
            />
          </label>
          {groupSessionsByDate(
            allSessionMetadata.filter((session) =>
              session.title.toLowerCase().includes(historyQuery.toLowerCase()),
            ),
          ).map((group) => (
            <div key={group.label}>
              <div className="agent-menu-heading">{group.label}</div>
              {group.sessions.map((session) => {
                const isCurrent = session.sessionId === currentSessionId;
                return (
                  <button
                    key={session.sessionId}
                    type="button"
                    className="agent-menu-item agent-history-row"
                    onClick={async () => {
                      if (!isCurrent) {
                        await dispatch(
                          loadSession({
                            sessionId: session.sessionId,
                            saveCurrentSession: hasHistory,
                          }),
                        );
                      }
                      setHistoryOpen(false);
                    }}
                  >
                    <span className="agent-history-row-main">
                      {isCurrent && (
                        <CheckCircleIcon
                          className="agent-history-row-check"
                          aria-hidden="true"
                        />
                      )}
                      <span className="agent-history-row-title">
                        {session.title}
                      </span>
                    </span>
                  </button>
                );
              })}
            </div>
          ))}
        </div>
      )}
    </div>
  );
});
