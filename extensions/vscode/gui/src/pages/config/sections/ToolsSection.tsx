import { BUILT_IN_GROUP_NAME } from "core/tools/builtIn";
import { useMemo } from "react";
import Alert from "../../../components/gui/Alert";
import { useTranslation } from "../../../i18n";
import { useAppSelector } from "../../../redux/hooks";
import {
  settingsValueAt,
  useSettingsMirror,
} from "../../../util/settingsMirror";
import {
  CODE_MODE_TOOL,
  ENGINE_BUILTIN_TOOLS,
} from "../../../util/builtinTools";
import { ConfigHeader } from "../components/ConfigHeader";
import { ToolPoliciesGroup } from "../components/ToolPoliciesGroup";

export function ToolsSection() {
  const { t } = useTranslation();
  const mode = useAppSelector((store) => store.session.mode);
  const mirror = useSettingsMirror();
  const legacyCodeMode = useAppSelector(
    (store) => store.config.config.experimental?.codeMode ?? false,
  );
  const codeMode =
    settingsValueAt(mirror.settings, "codeMode") === true || legacyCodeMode;

  // The built-in tools are the ones the engine actually exposes. Use that
  // catalog directly so the list never shows an empty 0 count and every
  // policy toggle maps to the name the engine executes.
  const availableTools = useMemo(() => {
    return [...ENGINE_BUILTIN_TOOLS, ...(codeMode ? [CODE_MODE_TOOL] : [])].map(
      (tool) => {
        const key = `tools.desc.${tool.function.name}`;
        const description = t(key);
        return {
          ...tool,
          function: {
            ...tool.function,
            description:
              description === key ? tool.function.description : description,
          },
        };
      },
    );
  }, [t, codeMode]);

  const duplicateDetection = useMemo(() => {
    const counts: Record<string, number> = {};
    availableTools.forEach((tool) => {
      if (counts[tool.function.name]) {
        counts[tool.function.name] = counts[tool.function.name] + 1;
      } else {
        counts[tool.function.name] = 1;
      }
    });
    return Object.fromEntries(
      Object.entries(counts).map(([k, v]) => [k, v > 1]),
    );
  }, [availableTools]);

  const builtInTools = useMemo(
    () =>
      availableTools.map((tool) => ({
        ...tool,
        group: BUILT_IN_GROUP_NAME,
      })),
    [availableTools],
  );

  const allToolsOff = mode === "chat";
  const availableToolsMessage =
    mode === "chat"
      ? t("tools.chatDisabled")
      : mode === "plan"
        ? t("tools.planReadonly")
        : "";

  return (
    <div className="agent-settings-page">
      <ConfigHeader
        title={t("tools.title")}
        subtext={t("tools.subtitle")}
        className="mb-2"
      />
      {!!availableToolsMessage && (
        <div className="mb-4">
          <Alert type="info" size="sm">
            <span className="text-2xs italic">{availableToolsMessage}</span>
          </Alert>
        </div>
      )}
      <ToolPoliciesGroup
        showIcon={false}
        groupName={BUILT_IN_GROUP_NAME}
        displayName={t("tools.builtIn")}
        allToolsOff={allToolsOff}
        duplicateDetection={duplicateDetection}
        tools={builtInTools}
      />
    </div>
  );
}
