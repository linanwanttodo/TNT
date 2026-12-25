import {
  BugAntIcon,
  ChatBubbleLeftRightIcon,
  ChevronDownIcon,
  CircleStackIcon,
  ClipboardDocumentListIcon,
  MagnifyingGlassIcon,
  PaperClipIcon,
  Squares2X2Icon,
} from "@heroicons/react/24/outline";
import { useContext, useMemo, useState } from "react";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { useTranslation } from "../../i18n";
import { useAppDispatch, useAppSelector } from "../../redux/hooks";
import { setMode, setPermissionMode } from "../../redux/slices/sessionSlice";
import { setWorkflowPanelOpen } from "../../redux/slices/workflowSlice";

interface ComposerPlusMenuProps {
  onClose: () => void;
  onAttachFile: () => void;
}

interface ModeItem {
  id: "plan" | "debug" | "multitask" | "ask";
  label: string;
  description: string;
  Icon: typeof ClipboardDocumentListIcon;
  active: boolean;
  run: () => void;
}

export function ComposerPlusMenu(props: ComposerPlusMenuProps) {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const ideMessenger = useContext(IdeMessengerContext);
  const mode = useAppSelector((state) => state.session.mode);
  const permissionMode = useAppSelector(
    (state) => state.session.permissionMode,
  );
  const workflowOpen = useAppSelector((state) => state.workflow.panelOpen);
  const mcpServers = useAppSelector(
    (state) => state.config.config.mcpServerStatuses,
  );
  const [query, setQuery] = useState("");
  const [mcpOpen, setMcpOpen] = useState(false);

  const items = useMemo<ModeItem[]>(
    () => [
      {
        id: "plan",
        label: t("agentPanel.plus.plan"),
        description: t("agentPanel.plus.planDesc"),
        Icon: ClipboardDocumentListIcon,
        active: mode === "plan" || permissionMode === "plan",
        run: () => {
          dispatch(setMode("plan"));
          dispatch(setPermissionMode("plan"));
          props.onClose();
        },
      },
      {
        id: "debug",
        label: t("agentPanel.plus.debug"),
        description: t("agentPanel.plus.debugDesc"),
        Icon: BugAntIcon,
        active: mode === "debug",
        run: () => {
          dispatch(setMode("debug"));
          props.onClose();
        },
      },
      {
        id: "multitask",
        label: t("agentPanel.plus.multitask"),
        description: t("agentPanel.plus.multitaskDesc"),
        Icon: Squares2X2Icon,
        active: workflowOpen,
        run: () => {
          dispatch(setWorkflowPanelOpen(true));
          props.onClose();
        },
      },
      {
        id: "ask",
        label: t("agentPanel.plus.ask"),
        description: t("agentPanel.plus.askDesc"),
        Icon: ChatBubbleLeftRightIcon,
        active: mode === "chat",
        run: () => {
          dispatch(setMode("chat"));
          props.onClose();
        },
      },
    ],
    [dispatch, mode, permissionMode, props, t, workflowOpen],
  );

  const normalizedQuery = query.trim().toLowerCase();
  const visibleItems = items.filter(
    (item) =>
      !normalizedQuery ||
      item.label.toLowerCase().includes(normalizedQuery) ||
      item.description.toLowerCase().includes(normalizedQuery),
  );
  const attachLabel = t("agentPanel.plus.attach");
  const attachDescription = t("agentPanel.plus.attachDesc");
  const attachVisible =
    !normalizedQuery ||
    attachLabel.toLowerCase().includes(normalizedQuery) ||
    attachDescription.toLowerCase().includes(normalizedQuery);
  const mcpLabel = t("agentPanel.plus.mcp");
  const mcpVisible =
    !normalizedQuery || mcpLabel.toLowerCase().includes(normalizedQuery);

  return (
    <div className="agent-popover agent-plus-popover" role="menu">
      <label className="agent-search-row agent-plus-search">
        <MagnifyingGlassIcon className="h-3.5 w-3.5" />
        <input
          autoFocus
          placeholder={t("agentPanel.plus.search")}
          value={query}
          onChange={(event) => setQuery(event.target.value)}
          onKeyDown={(event) => {
            event.stopPropagation();
            if (event.key === "Escape") {
              props.onClose();
            }
          }}
        />
      </label>
      {visibleItems.length === 0 && !attachVisible && !mcpVisible && (
        <div className="agent-plus-empty">{t("agentPanel.plus.noResults")}</div>
      )}
      {visibleItems.map((item) => (
        <button
          key={item.id}
          type="button"
          role="menuitem"
          className="agent-menu-item agent-plus-row"
          data-mode={item.id}
          data-active={item.active}
          onClick={item.run}
        >
          <span className="agent-plus-row-icon" aria-hidden="true">
            <item.Icon className="h-4 w-4" />
          </span>
          <span className="agent-plus-row-text">
            <span className="agent-plus-row-label">{item.label}</span>
            <span className="agent-plus-row-desc">{item.description}</span>
          </span>
        </button>
      ))}
      {(attachVisible || mcpVisible) && <div className="agent-menu-sep" />}
      {attachVisible && (
        <button
          type="button"
          role="menuitem"
          className="agent-menu-item agent-plus-row agent-plus-row-compact"
          onClick={() => {
            props.onAttachFile();
            props.onClose();
          }}
        >
          <span className="agent-plus-row-icon" aria-hidden="true">
            <PaperClipIcon className="h-4 w-4" />
          </span>
          <span className="agent-plus-row-text">
            <span className="agent-plus-row-label">{attachLabel}</span>
            <span className="agent-plus-row-desc">{attachDescription}</span>
          </span>
        </button>
      )}
      {mcpVisible && (
        <>
          <button
            type="button"
            role="menuitem"
            className="agent-menu-item agent-plus-row agent-plus-row-compact"
            aria-expanded={mcpOpen}
            onClick={() => setMcpOpen((value) => !value)}
          >
            <span className="agent-plus-row-icon" aria-hidden="true">
              <CircleStackIcon className="h-4 w-4" />
            </span>
            <span className="agent-plus-row-text">
              <span className="agent-plus-row-label">{mcpLabel}</span>
            </span>
            <ChevronDownIcon
              className="agent-plus-chevron h-3 w-3"
              data-open={mcpOpen}
              aria-hidden="true"
            />
          </button>
          {mcpOpen && (
            <div className="agent-plus-submenu">
              {mcpServers.length === 0 && (
                <div className="agent-menu-heading">
                  {t("agentPanel.plus.noMcp")}
                </div>
              )}
              {mcpServers.map((server) => (
                <div
                  key={server.name}
                  className="agent-menu-item agent-plus-mcp-row"
                >
                  <span className="agent-editor-meta-row-text">
                    {server.name}
                  </span>
                  <span className="agent-plus-mcp-status">{server.status}</span>
                </div>
              ))}
              <button
                type="button"
                className="agent-menu-item agent-plus-mcp-manage"
                onClick={() => {
                  ideMessenger.post("settings/openEditor", { tab: "mcp" });
                  props.onClose();
                }}
              >
                {t("agentPanel.plus.manageMcp")}
              </button>
            </div>
          )}
        </>
      )}
    </div>
  );
}
