import { ModelRole } from "@tnt/config-yaml";
import { Cog6ToothIcon } from "@heroicons/react/24/outline";
import { ModelDescription } from "core";
import { ReactNode } from "react";
import { ToolTip } from "../../../components/gui/Tooltip";
import { Button } from "../../../components/ui";
import { useTranslation } from "../../../i18n";
import ModelRoleSelector from "./ModelRoleSelector";

interface ModelRoleRowProps {
  role: ModelRole;
  displayName: string;
  description: string | ReactNode;
  models: ModelDescription[];
  selectedModel: ModelDescription | undefined;
  onSelect: (model: ModelDescription | null) => void;
  onConfigure: (model: ModelDescription | null) => void;
  setupURL: string;
  shortcut?: ReactNode;
  clearLabel?: string;
}

export function ModelRoleRow({
  role,
  displayName,
  description,
  models,
  selectedModel,
  onSelect,
  onConfigure,
  setupURL,
  shortcut,
  clearLabel,
}: ModelRoleRowProps) {
  const { t } = useTranslation();
  return (
    <div className="agent-settings-row">
      <div className="agent-settings-text">
        <div className="flex items-center gap-2">
          <span className="agent-settings-title">{displayName}</span>
          {shortcut && shortcut}
        </div>
        <span className="agent-settings-desc">{description}</span>
      </div>
      <div className="agent-settings-control gap-1">
        <div className="w-40">
          <ModelRoleSelector
            displayName={displayName}
            description={description}
            models={models}
            selectedModel={selectedModel ?? null}
            onSelect={onSelect}
            setupURL={setupURL}
            hideTitle={true}
            clearLabel={clearLabel}
          />
        </div>
        {selectedModel && (
          <ToolTip content={t("models.configure")}>
            <Button
              variant="ghost"
              size="sm"
              onClick={() => onConfigure(selectedModel)}
              className="text-description hover:enabled:text-foreground my-0 h-6 w-6 p-0"
            >
              <Cog6ToothIcon className="h-4 w-4 flex-shrink-0" />
            </Button>
          </ToolTip>
        )}
      </div>
    </div>
  );
}
