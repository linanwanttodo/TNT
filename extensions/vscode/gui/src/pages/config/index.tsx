import {
  ArrowLeftIcon,
  MagnifyingGlassIcon,
} from "@heroicons/react/24/outline";
import React, { useContext, useMemo, useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import Alert from "../../components/gui/Alert";
import { useAuth } from "../../context/Auth";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { useNavigationListener } from "../../hooks/useNavigationListener";
import { getAllTabs } from "./configTabs";

interface NavItem {
  id: string;
  label: string;
  tab?: string;
  external?: string;
  soon?: boolean;
  dividerAbove?: boolean;
}

const NAV_ITEMS: NavItem[] = [
  { id: "general", label: "General", tab: "settings" },
  { id: "vscode", label: "VS Code Settings", external: "vscode://settings" },
  { id: "agents", label: "Agents", tab: "agents" },
  { id: "cloud", label: "Cloud Agents", soon: true },
  { id: "models", label: "Models", tab: "models" },
  { id: "voice", label: "Voice", tab: "voice" },
  { id: "source", label: "Source Control", soon: true },
  {
    id: "customize",
    label: "Customize",
    tab: "configs",
    dividerAbove: true,
  },
  { id: "browser", label: "Browser & Network", tab: "tools" },
  { id: "intelligence", label: "Code Intelligence", tab: "indexing" },
  { id: "beta", label: "Beta", soon: true },
  {
    id: "docs",
    label: "Docs",
    external: "https://linanwanttodo.github.io/TNT/",
  },
];

function ConfigPage() {
  useNavigationListener();
  const navigate = useNavigate();
  const ideMessenger = useContext(IdeMessengerContext);
  const { selectedProfile } = useAuth();
  const [searchParams] = useSearchParams();
  const [query, setQuery] = useState("");
  const activeTab = searchParams.get("tab") || "agents";

  const allTabs = getAllTabs();
  const visibleNavItems = useMemo(
    () =>
      NAV_ITEMS.filter((item) =>
        item.label.toLowerCase().includes(query.trim().toLowerCase()),
      ),
    [query],
  );

  const handleNavClick = (item: NavItem) => {
    if (item.soon) {
      return;
    }
    if (item.external) {
      ideMessenger.post("openUrl", item.external);
      return;
    }
    if (item.tab) {
      navigate(`/config?tab=${item.tab}`);
    }
  };

  const accountName = selectedProfile?.title ?? "Local workspace";
  const accountInitial = accountName.trim().charAt(0).toUpperCase() || "T";

  return (
    <div className="agent-settings-shell">
      <aside className="agent-settings-nav">
        <button
          type="button"
          className="agent-settings-back"
          onClick={() => navigate("/")}
        >
          <ArrowLeftIcon className="h-3.5 w-3.5" />
          Back to chat
        </button>

        <div className="agent-settings-account">
          <span className="agent-settings-avatar">{accountInitial}</span>
          <span className="agent-settings-account-text">
            <span className="agent-settings-account-name">{accountName}</span>
          </span>
        </div>

        <label className="agent-settings-search">
          <MagnifyingGlassIcon className="h-3.5 w-3.5" />
          <input
            placeholder="Search settings"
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
                data-soon={item.soon}
                disabled={item.soon}
                onClick={() => handleNavClick(item)}
              >
                <span>{item.label}</span>
                {item.external && (
                  <span className="agent-settings-nav-hint">↗</span>
                )}
                {item.soon && (
                  <span className="agent-settings-nav-hint">Soon</span>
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
              <div className="font-medium">Screen width too small</div>
              <div className="text-description mt-1 text-sm">
                To view settings, please expand the sidebar by dragging the
                left/right border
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
