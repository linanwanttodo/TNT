import {
  AdjustmentsHorizontalIcon,
  ArrowLeftIcon,
  ArrowTopRightOnSquareIcon,
  ChartBarIcon,
  CircleStackIcon,
  CubeIcon,
  DocumentTextIcon,
  MagnifyingGlassIcon,
  PuzzlePieceIcon,
  QuestionMarkCircleIcon,
  ServerStackIcon,
  ShieldCheckIcon,
  SwatchIcon,
  WrenchScrewdriverIcon,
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
  icon: React.ComponentType<React.SVGProps<SVGSVGElement>>;
  tab?: string;
  external?: string;
  dividerAbove?: boolean;
}

const NAV_ITEMS: NavItem[] = [
  {
    id: "models",
    labelKey: "settings.nav.models",
    icon: CubeIcon,
    tab: "models",
  },
  {
    id: "permissions",
    labelKey: "settings.nav.permissions",
    icon: ShieldCheckIcon,
    tab: "permissions",
  },
  {
    id: "plugins",
    labelKey: "settings.nav.plugins",
    icon: PuzzlePieceIcon,
    tab: "plugins",
  },
  {
    id: "mcp",
    labelKey: "settings.nav.mcp",
    icon: ServerStackIcon,
    tab: "mcp",
  },
  {
    id: "appearance",
    labelKey: "settings.nav.appearance",
    icon: SwatchIcon,
    tab: "appearance",
  },
  {
    id: "tools",
    labelKey: "settings.nav.tools",
    icon: WrenchScrewdriverIcon,
    tab: "tools",
  },
  {
    id: "rules",
    labelKey: "settings.nav.rules",
    icon: DocumentTextIcon,
    tab: "rules",
  },
  {
    id: "usage",
    labelKey: "settings.nav.usage",
    icon: ChartBarIcon,
    tab: "usage",
  },
  {
    id: "storage",
    labelKey: "settings.nav.storage",
    icon: CircleStackIcon,
    tab: "storage",
  },
  {
    id: "advanced",
    labelKey: "settings.nav.advanced",
    icon: AdjustmentsHorizontalIcon,
    tab: "advanced",
    dividerAbove: true,
  },
  {
    id: "help",
    labelKey: "settings.nav.help",
    icon: QuestionMarkCircleIcon,
    tab: "help",
  },
  {
    id: "vscode",
    labelKey: "settings.nav.vscode",
    icon: ArrowTopRightOnSquareIcon,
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

        <div className="agent-settings-rail-title">{t("settings.title")}</div>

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
                aria-current={
                  item.tab !== undefined && item.tab === activeTab
                    ? "page"
                    : undefined
                }
                onClick={() => handleNavClick(item)}
              >
                <item.icon
                  className="agent-settings-nav-icon"
                  aria-hidden="true"
                />
                <span className="agent-settings-nav-label">
                  {t(item.labelKey)}
                </span>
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
