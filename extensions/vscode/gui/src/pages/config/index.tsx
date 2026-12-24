import {
  ArrowLeftIcon,
  MagnifyingGlassIcon,
} from "@heroicons/react/24/outline";
import React, { useContext, useMemo, useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import Alert from "../../components/gui/Alert";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { useNavigationListener } from "../../hooks/useNavigationListener";
import { useTranslation } from "../../i18n";
import { getAllTabs } from "./configTabs";

interface NavItem {
  id: string;
  labelKey: string;
  tab?: string;
  external?: string;
  dividerAbove?: boolean;
}

const NAV_ITEMS: NavItem[] = [
  { id: "models", labelKey: "settings.nav.models", tab: "models" },
  {
    id: "permissions",
    labelKey: "settings.nav.permissions",
    tab: "permissions",
  },
  { id: "plugins", labelKey: "settings.nav.plugins", tab: "plugins" },
  { id: "mcp", labelKey: "settings.nav.mcp", tab: "mcp" },
  { id: "appearance", labelKey: "settings.nav.appearance", tab: "appearance" },
  { id: "tools", labelKey: "settings.nav.tools", tab: "tools" },
  { id: "rules", labelKey: "settings.nav.rules", tab: "rules" },
  { id: "storage", labelKey: "settings.nav.storage", tab: "storage" },
  {
    id: "advanced",
    labelKey: "settings.nav.advanced",
    tab: "advanced",
    dividerAbove: true,
  },
  { id: "help", labelKey: "settings.nav.help", tab: "help" },
  {
    id: "vscode",
    labelKey: "settings.nav.vscode",
    external: "vscode://settings",
  },
];

function ConfigPage() {
  useNavigationListener();
  const { t } = useTranslation();
  const navigate = useNavigate();
  const ideMessenger = useContext(IdeMessengerContext);
  const [searchParams] = useSearchParams();
  const [query, setQuery] = useState("");
  const activeTab = searchParams.get("tab") || "models";

  const allTabs = getAllTabs();
  const visibleNavItems = useMemo(
    () =>
      NAV_ITEMS.filter((item) =>
        t(item.labelKey).toLowerCase().includes(query.trim().toLowerCase()),
      ),
    [query, t],
  );

  const handleNavClick = (item: NavItem) => {
    if (item.external) {
      ideMessenger.post("openUrl", item.external);
      return;
    }
    if (item.tab) {
      navigate(`/config?tab=${item.tab}`);
    }
  };

  return (
    <div className="agent-settings-shell">
      <aside className="agent-settings-nav">
        {!(window as { tntInitialRoute?: string }).tntInitialRoute?.startsWith(
          "/config",
        ) && (
          <button
            type="button"
            className="agent-settings-back"
            onClick={() => navigate("/")}
          >
            <ArrowLeftIcon className="h-3.5 w-3.5" />
            {t("settings.back")}
          </button>
        )}

        <label className="agent-settings-search">
          <MagnifyingGlassIcon className="h-3.5 w-3.5" />
          <input
            placeholder={t("settings.search")}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
          />
        </label>

        <nav className="agent-settings-nav-list">
          {visibleNavItems.map((item) => (
            <React.Fragment key={item.id}>
              {item.dividerAbove && <div className="agent-settings-nav-sep" />}
              <button
                type="button"
                className="agent-settings-nav-item"
                data-active={item.tab !== undefined && item.tab === activeTab}
                onClick={() => handleNavClick(item)}
              >
                <span>{t(item.labelKey)}</span>
                {item.external && (
                  <span className="agent-settings-nav-hint">↗</span>
                )}
              </button>
            </React.Fragment>
          ))}
        </nav>
      </aside>

      <div className="agent-settings-content">
        <div className="block px-4 py-4 sm:hidden">
          <Alert type="warning" className="max-w-md">
            <div className="flex flex-col">
              <div className="font-medium">{t("settings.tooNarrow")}</div>
              <div className="text-description mt-1 text-sm">
                {t("settings.tooNarrowHint")}
              </div>
            </div>
          </Alert>
        </div>

        <div className="agent-settings-content-scroll thin-scrollbar hidden sm:block">
          {allTabs.find((tab) => tab.id === activeTab)?.component}
        </div>
      </div>
    </div>
  );
}

export default ConfigPage;
