import {
  DocumentArrowUpIcon,
  LinkIcon,
  NumberedListIcon,
  PaintBrushIcon,
  TableCellsIcon,
} from "@heroicons/react/24/outline";
import { useContext, useMemo } from "react";
import { useNavigate } from "react-router-dom";
import Shortcut from "../../../components/gui/Shortcut";
import { IdeMessengerContext } from "../../../context/IdeMessenger";
import { useTranslation } from "../../../i18n";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks";
import { setOnboardingCard } from "../../../redux/slices/uiSlice";
import { saveCurrentSession } from "../../../redux/thunks/session";
import { isJetBrains } from "../../../util";
import { ROUTES } from "../../../util/navigation";
import { ConfigHeader } from "../components/ConfigHeader";
import { ConfigRow } from "../components/ConfigRow";

interface KeyboardShortcutProps {
  shortcut: string;
  description: string;
  isEven: boolean;
}

function KeyboardShortcut(props: KeyboardShortcutProps) {
  return (
    <div className="agent-settings-row">
      <span className="agent-settings-title break-words">
        {props.description}
      </span>
      <div className="agent-settings-control whitespace-nowrap">
        <Shortcut>{props.shortcut}</Shortcut>
      </div>
    </div>
  );
}

// Shortcut strings will be rendered correctly based on the platform by the Shortcut component
const vscodeShortcuts: { shortcut: string; descriptionKey: string }[] = [
  { shortcut: "cmd '", descriptionKey: "help.sc.toggleModel" },
  { shortcut: "cmd I", descriptionKey: "help.sc.editCode" },
  { shortcut: "cmd L", descriptionKey: "help.sc.newChat" },
  { shortcut: "cmd backspace", descriptionKey: "help.sc.cancel" },
  { shortcut: "cmd shift I", descriptionKey: "help.sc.toggleInlineEdit" },
  { shortcut: "cmd shift L", descriptionKey: "help.sc.focusChat" },
  { shortcut: "cmd shift R", descriptionKey: "help.sc.debugTerminal" },
  { shortcut: "cmd shift backspace", descriptionKey: "help.sc.rejectDiff" },
  { shortcut: "cmd shift enter", descriptionKey: "help.sc.acceptDiff" },
  { shortcut: "alt cmd N", descriptionKey: "help.sc.rejectTop" },
  { shortcut: "alt cmd Y", descriptionKey: "help.sc.acceptTop" },
  { shortcut: "cmd K cmd A", descriptionKey: "help.sc.toggleAutocomplete" },
  { shortcut: "cmd alt space", descriptionKey: "help.sc.forceAutocomplete" },
  { shortcut: "cmd K cmd M", descriptionKey: "help.sc.fullScreen" },
];

const jetbrainsShortcuts: { shortcut: string; descriptionKey: string }[] = [
  { shortcut: "cmd '", descriptionKey: "help.sc.toggleModel" },
  { shortcut: "cmd I", descriptionKey: "help.sc.editCode" },
  { shortcut: "cmd J", descriptionKey: "help.sc.newChat" },
  { shortcut: "cmd backspace", descriptionKey: "help.sc.cancel" },
  { shortcut: "cmd shift I", descriptionKey: "help.sc.toggleInlineEdit" },
  { shortcut: "cmd shift J", descriptionKey: "help.sc.focusChat" },
  { shortcut: "cmd shift backspace", descriptionKey: "help.sc.rejectDiff" },
  { shortcut: "cmd shift enter", descriptionKey: "help.sc.acceptDiff" },
  { shortcut: "alt shift J", descriptionKey: "help.sc.quickInput" },
  { shortcut: "alt cmd J", descriptionKey: "help.sc.toggleSidebar" },
];

export function HelpSection() {
  const { t } = useTranslation();
  const ideMessenger = useContext(IdeMessengerContext);
  const navigate = useNavigate();
  const dispatch = useAppDispatch();

  const currentSession = useAppSelector((state) => state.session);

  const shortcuts = useMemo(() => {
    return isJetBrains() ? jetbrainsShortcuts : vscodeShortcuts;
  }, []);

  const handleViewSessionData = async () => {
    const sessionData = await ideMessenger.request("history/load", {
      id: currentSession.id,
      purpose: "fetch",
    });

    if (sessionData.status === "success") {
      await ideMessenger.request("showVirtualFile", {
        name: `${sessionData.content.title}.json`,
        content: JSON.stringify(sessionData.content, null, 2),
      });
    }
  };

  return (
    <div className="agent-settings-page flex flex-col">
      <ConfigHeader title={t("help.title")} />
      <div className="space-y-6">
        {/* Resources */}
        <div>
          <h2 className="agent-settings-heading">{t("help.resources")}</h2>
          <div className="agent-settings-group">
            <ConfigRow
              title={t("help.docs")}
              description={t("help.docsDesc")}
              icon={LinkIcon}
              onClick={() =>
                ideMessenger.post(
                  "openUrl",
                  "https://github.com/linanwanttodo/TNT",
                )
              }
            />
          </div>
        </div>

        {/* Tools */}
        <div>
          <h2 className="agent-settings-heading">{t("help.tools")}</h2>
          <div className="agent-settings-group">
            <ConfigRow
              title={t("help.tokenUsage")}
              description={t("help.tokenUsageDesc")}
              icon={TableCellsIcon}
              onClick={() => navigate(ROUTES.STATS)}
            />

            {currentSession.history.length > 0 &&
              !currentSession.isStreaming && (
                <ConfigRow
                  title={t("help.sessionHistory")}
                  description={t("help.sessionHistoryDesc")}
                  icon={NumberedListIcon}
                  onClick={handleViewSessionData}
                />
              )}

            <ConfigRow
              title={t("help.quickstart")}
              description={t("help.quickstartDesc")}
              icon={DocumentArrowUpIcon}
              onClick={async () => {
                navigate("/");
                // Used to clear the chat panel before showing onboarding card
                await dispatch(
                  saveCurrentSession({
                    openNewSession: true,
                    generateTitle: true,
                  }),
                );
                dispatch(
                  setOnboardingCard({
                    show: true,
                    activeTab: undefined,
                  }),
                );
                ideMessenger.post("showTutorial", undefined);
              }}
            />

            {process.env.NODE_ENV === "development" && (
              <ConfigRow
                title={t("help.themeTest")}
                description={t("help.themeTestDesc")}
                icon={PaintBrushIcon}
                onClick={async () => {
                  navigate(ROUTES.THEME);
                }}
              />
            )}
          </div>
        </div>

        {/* Keyboard Shortcuts */}
        <div>
          <h2 className="agent-settings-heading">{t("help.shortcuts")}</h2>
          <div className="agent-settings-group">
            {shortcuts.map((shortcut, i) => {
              return (
                <KeyboardShortcut
                  key={i}
                  shortcut={shortcut.shortcut}
                  description={t(shortcut.descriptionKey)}
                  isEven={i % 2 === 0}
                />
              );
            })}
          </div>
        </div>
      </div>
    </div>
  );
}
