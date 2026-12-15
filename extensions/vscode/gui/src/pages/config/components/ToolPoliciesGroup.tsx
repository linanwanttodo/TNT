import {
  ChevronDownIcon,
  WrenchScrewdriverIcon,
} from "@heroicons/react/24/outline";
import { Tool } from "core";
import { useMemo, useState } from "react";
import ToggleSwitch from "../../../components/gui/Switch";
import { ToolTip } from "../../../components/gui/Tooltip";
import { useTranslation } from "../../../i18n";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks";
import { toggleToolGroupSetting } from "../../../redux/slices/uiSlice";
import { ToolPolicyItem } from "./ToolPolicyItem";

interface ToolPoliciesGroupProps {
  showIcon: boolean;
  groupName: string;
  displayName: string;
  allToolsOff: boolean;
  duplicateDetection: Record<string, boolean>;
  tools?: Tool[];
}

export function ToolPoliciesGroup({
  showIcon,
  groupName,
  displayName,
  allToolsOff,
  duplicateDetection,
  tools: providedTools,
}: ToolPoliciesGroupProps) {
  const { t } = useTranslation();
  const dispatch = useAppDispatch();
  const [isExpanded, setIsExpanded] = useState(false);

  const availableTools = useAppSelector(
    (state) => state.config.config.tools as Tool[],
  );
  const tools = useMemo(() => {
    if (providedTools) {
      return providedTools;
    }
    return availableTools.filter((t) => t.group === groupName);
  }, [availableTools, groupName, providedTools]);

  const toolGroupSettings = useAppSelector(
    (state) => state.ui.toolGroupSettings,
  );
  const toolSettings = useAppSelector((state) => state.ui.toolSettings);
  const isGroupEnabled = useMemo(() => {
    return toolGroupSettings[groupName] !== "exclude";
  }, [toolGroupSettings, groupName]);

  const { enabledCount, totalCount } = useMemo(() => {
    const total = tools.length;
    const enabled = tools.filter(
      (tool) => toolSettings[tool.function.name] !== "disabled",
    ).length;
    return { enabledCount: enabled, totalCount: total };
  }, [tools, toolSettings]);

  const badgeText = useMemo(() => {
    if (enabledCount === totalCount) {
      return totalCount.toString();
    }
    return `${enabledCount}/${totalCount}`;
  }, [enabledCount, totalCount]);

  return (
    <div className="agent-settings-group flex flex-1 flex-col">
      <div
        className="agent-settings-row cursor-pointer"
        onClick={() => setIsExpanded(!isExpanded)}
      >
        <div className="flex items-center gap-3">
          <ChevronDownIcon
            className={`text-description h-3 w-3 transition-transform ${
              isExpanded ? "rotate-180" : ""
            }`}
          />
          <div className="flex items-center gap-2">
            {showIcon && (
              <WrenchScrewdriverIcon className="h-4 w-4 flex-shrink-0" />
            )}
            <span className="text-sm font-semibold">{displayName}</span>
            <div className="flex h-5 min-w-5 items-center justify-center rounded-md bg-gray-600 px-1 text-xs font-medium text-white">
              {badgeText}
            </div>
          </div>
        </div>
        <ToolTip
          content={
            allToolsOff
              ? t("tools.groupOff")
              : isGroupEnabled
                ? t("tools.disableGroup", { name: groupName })
                : t("tools.enableGroup", { name: groupName })
          }
        >
          <div>
            <ToggleSwitch
              isToggled={isGroupEnabled}
              onToggle={() => dispatch(toggleToolGroupSetting(groupName))}
              text=""
              size={10}
              disabled={allToolsOff}
            />
          </div>
        </ToolTip>
      </div>

      {isExpanded && (
        <div className="py-1 pl-2">
          {tools.map((tool) => (
            <ToolPolicyItem
              key={tool.uri + tool.function.name}
              tool={tool}
              duplicatesDetected={duplicateDetection[tool.function.name]}
              isGroupEnabled={isGroupEnabled}
            />
          ))}
        </div>
      )}
    </div>
  );
}
