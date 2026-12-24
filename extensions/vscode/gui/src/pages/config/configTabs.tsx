import { ConfigSection } from "./components/ConfigSection";
import { AcpKernelsSection } from "./sections/AcpKernelsSection";
import { HelpSection } from "./sections/HelpSection";
import { McpSection } from "./sections/McpSection";
import { ModelsSection } from "./sections/ModelsSection";
import { PluginsSection } from "./sections/PluginsSection";
import { RulesSection } from "./sections/RulesSection";
import { StorageSection } from "./sections/StorageSection";
import { ToolsSection } from "./sections/ToolsSection";
import { UnifiedSettingsSection } from "./sections/UnifiedSettingsSection";
import { UsageSection } from "./sections/UsageSection";

export interface ConfigTabDef {
  id: string;
  labelKey: string;
  component: React.ReactNode;
}

/** Unified-settings sections (S3): one schema, editor-area page. */
export const CONFIG_TABS: ConfigTabDef[] = [
  {
    id: "models",
    labelKey: "settings.nav.models",
    component: (
      <ConfigSection>
        <ModelsSection />
        <UnifiedSettingsSection section="models" />
        <AcpKernelsSection />
      </ConfigSection>
    ),
  },
  {
    id: "permissions",
    labelKey: "settings.nav.permissions",
    component: (
      <ConfigSection>
        <UnifiedSettingsSection section="permissions" />
      </ConfigSection>
    ),
  },
  {
    id: "plugins",
    labelKey: "settings.nav.plugins",
    component: (
      <ConfigSection>
        <PluginsSection />
      </ConfigSection>
    ),
  },
  {
    id: "mcp",
    labelKey: "settings.nav.mcp",
    component: (
      <ConfigSection>
        <McpSection />
      </ConfigSection>
    ),
  },
  {
    id: "appearance",
    labelKey: "settings.nav.appearance",
    component: (
      <ConfigSection>
        <UnifiedSettingsSection section="appearance" />
      </ConfigSection>
    ),
  },
  {
    id: "tools",
    labelKey: "settings.nav.tools",
    component: (
      <ConfigSection>
        <ToolsSection />
        <UnifiedSettingsSection section="tools" />
      </ConfigSection>
    ),
  },
  {
    id: "rules",
    labelKey: "settings.nav.rules",
    component: (
      <ConfigSection>
        <RulesSection />
      </ConfigSection>
    ),
  },
  {
    id: "storage",
    labelKey: "settings.nav.storage",
    component: (
      <ConfigSection>
        <StorageSection />
      </ConfigSection>
    ),
  },
  {
    id: "usage",
    labelKey: "settings.nav.usage",
    component: (
      <ConfigSection>
        <UsageSection />
      </ConfigSection>
    ),
  },
  {
    id: "advanced",
    labelKey: "settings.nav.advanced",
    component: (
      <ConfigSection>
        <UnifiedSettingsSection section="advanced" />
      </ConfigSection>
    ),
  },
  {
    id: "help",
    labelKey: "settings.nav.help",
    component: (
      <ConfigSection>
        <HelpSection />
      </ConfigSection>
    ),
  },
];

export const getAllTabs = (): ConfigTabDef[] => CONFIG_TABS;
