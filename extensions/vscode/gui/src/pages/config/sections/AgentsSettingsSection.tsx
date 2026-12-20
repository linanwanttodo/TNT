import { ChevronDownIcon } from "@heroicons/react/24/outline";
import { useContext, useState } from "react";
import { useNavigate } from "react-router-dom";
import {
  Listbox,
  ListboxButton,
  ListboxOption,
  ListboxOptions,
} from "../../../components/ui";
import { IdeMessengerContext } from "../../../context/IdeMessenger";
import { Language, setLanguage, useTranslation } from "../../../i18n";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks";
import { selectSelectedChatModel } from "../../../redux/slices/configSlice";
import { updateConfig } from "../../../redux/slices/configSlice";
import {
  AgentSettingsPrefs,
  getLocalStorage,
  setLocalStorage,
} from "../../../util/localStorage";
import { CONFIG_ROUTES } from "../../../util/navigation";
import { SettingsRow } from "../components/SettingsRow";
import { AcpKernelsSection } from "./AcpKernelsSection";

interface AgentSelectProps {
  label: string;
  value: string;
  options: { label: string; value: string }[];
  disabled?: boolean;
  onChange: (value: string) => void;
}

function AgentSelect({
  label,
  value,
  options,
  disabled,
  onChange,
}: AgentSelectProps) {
  return (
    <Listbox value={value} onChange={onChange} disabled={disabled}>
      <div className="relative">
        <ListboxButton
          variant="agent"
          className="agent-pill agent-select-pill"
          aria-label={label}
          disabled={disabled}
        >
          <span>
            {options.find((opt) => opt.value === value)?.label ?? value}
          </span>
          <ChevronDownIcon className="h-2 w-2" />
        </ListboxButton>
        <ListboxOptions variant="agent" className="agent-popover w-[160px]">
          {options.map((option) => (
            <ListboxOption
              key={option.value}
              value={option.value}
              variant="agent"
              className="agent-menu-item"
            >
              {option.label}
            </ListboxOption>
          ))}
        </ListboxOptions>
      </div>
    </Listbox>
  );
}

function AgentSwitch({
  label,
  value,
  disabled,
  onChange,
}: {
  label: string;
  value: boolean;
  disabled?: boolean;
  onChange: (value: boolean) => void;
}) {
  return (
    <button
      type="button"
      aria-label={label}
      className="agent-switch"
      data-on={value}
      disabled={disabled}
      onClick={() => onChange(!value)}
    />
  );
}

const DEFAULTS: AgentSettingsPrefs = {
  submitWithCtrlEnter: true,
  newMessages: "steer",
  queuedMessages: "steer",
  usageSummary: "auto",
  agentAutocomplete: true,
  autoApproveModeTransitions: false,
  includeThirdPartyConfigs: true,
  webSearchTool: true,
  autoAcceptWebSearch: true,
  webFetchTool: true,
  waitForMcpAuth: true,
};

export function AgentsSettingsSection() {
  const { t, language } = useTranslation();
  const dispatch = useAppDispatch();
  const navigate = useNavigate();
  const ideMessenger = useContext(IdeMessengerContext);
  const config = useAppSelector((state) => state.config.config);
  const selectedModel = useAppSelector(selectSelectedChatModel);
  const [prefs, setPrefs] = useState<AgentSettingsPrefs>({
    ...DEFAULTS,
    ...(getLocalStorage("agentSettingsPrefs") ?? {}),
  });
  const [fontSize, setFontSizeState] = useState(
    () => getLocalStorage("fontSize") ?? 14,
  );

  const steerOptions = [
    { label: t("agents.steer"), value: "steer" },
    { label: t("agents.queue"), value: "queue" },
  ];

  const usageOptions = [
    { label: t("agents.usageAuto"), value: "auto" },
    { label: t("agents.usageAlways"), value: "always" },
    { label: t("agents.usageNever"), value: "never" },
  ];

  const updatePrefs = (patch: Partial<AgentSettingsPrefs>) => {
    const next = { ...prefs, ...patch };
    setPrefs(next);
    setLocalStorage("agentSettingsPrefs", next);
  };

  const updateCodeWrap = (value: boolean) => {
    const updatedConfig = { ...config, ui: { ...config.ui, codeWrap: value } };
    dispatch(updateConfig(updatedConfig));
    ideMessenger.post("config/updateSharedConfig", { codeWrap: value });
  };

  const updateFontSize = (value: string) => {
    const size = value === "small" ? 13 : value === "large" ? 15 : 14;
    setFontSizeState(size);
    setLocalStorage("fontSize", size);
    document.body.style.fontSize = `${size}px`;
  };

  return (
    <div className="agent-settings-page">
      <h1 className="agent-settings-page-title">{t("agents.title")}</h1>

      <h2 className="agent-settings-heading">{t("agents.conversation")}</h2>
      <div className="agent-settings-group">
        <SettingsRow
          title={t("agents.language")}
          description={t("agents.languageDesc")}
        >
          <AgentSelect
            label={t("agents.language")}
            value={language}
            options={[
              { label: t("agents.langZh"), value: "zh" },
              { label: t("agents.langEn"), value: "en" },
            ]}
            onChange={(value) => setLanguage(value as Language)}
          />
        </SettingsRow>

        <SettingsRow
          title={t("agents.textSize")}
          description={t("agents.textSizeDesc")}
        >
          <AgentSelect
            label={t("agents.textSize")}
            value={
              fontSize === 13 ? "small" : fontSize === 15 ? "large" : "default"
            }
            options={[
              { label: t("agents.sizeDefault"), value: "default" },
              { label: t("agents.sizeSmall"), value: "small" },
              { label: t("agents.sizeLarge"), value: "large" },
            ]}
            onChange={updateFontSize}
          />
        </SettingsRow>

        <SettingsRow
          title={t("agents.submitCtrlEnter")}
          description={t("agents.submitCtrlEnterDesc")}
        >
          <AgentSwitch
            label={t("agents.submitCtrlEnter")}
            value={prefs.submitWithCtrlEnter ?? true}
            onChange={(value) => updatePrefs({ submitWithCtrlEnter: value })}
          />
        </SettingsRow>

        <SettingsRow
          title={t("agents.defaultModel")}
          description={t("agents.defaultModelDesc")}
        >
          <button
            type="button"
            className="agent-pill agent-select-pill"
            onClick={() => navigate(CONFIG_ROUTES.MODELS)}
          >
            <span className="line-clamp-1 break-all">
              {selectedModel?.title ?? t("agents.selectModel")}
            </span>
            <ChevronDownIcon className="h-2 w-2" />
          </button>
        </SettingsRow>

        <SettingsRow
          title={t("agents.newMessages")}
          description={t("agents.newMessagesDesc")}
        >
          <AgentSelect
            label={t("agents.newMessages")}
            value={prefs.newMessages ?? "steer"}
            options={steerOptions}
            onChange={(value) =>
              updatePrefs({
                newMessages: value as AgentSettingsPrefs["newMessages"],
              })
            }
          />
        </SettingsRow>

        <SettingsRow
          title={t("agents.queuedMessages")}
          description={t("agents.queuedMessagesDesc")}
        >
          <AgentSelect
            label={t("agents.queuedMessages")}
            value={prefs.queuedMessages ?? "steer"}
            options={steerOptions}
            onChange={(value) =>
              updatePrefs({
                queuedMessages: value as AgentSettingsPrefs["queuedMessages"],
              })
            }
          />
        </SettingsRow>

        <SettingsRow
          title={t("agents.codeWrap")}
          description={t("agents.codeWrapDesc")}
        >
          <AgentSwitch
            label={t("agents.codeWrap")}
            value={config.ui?.codeWrap ?? false}
            onChange={updateCodeWrap}
          />
        </SettingsRow>

        <SettingsRow
          title={t("agents.usageSummary")}
          description={t("agents.usageSummaryDesc")}
        >
          <AgentSelect
            label={t("agents.usageSummary")}
            value={prefs.usageSummary ?? "auto"}
            options={usageOptions}
            onChange={(value) =>
              updatePrefs({
                usageSummary: value as AgentSettingsPrefs["usageSummary"],
              })
            }
          />
        </SettingsRow>

        <SettingsRow
          title={t("agents.autocomplete")}
          description={t("agents.autocompleteDesc")}
        >
          <AgentSwitch
            label={t("agents.autocomplete")}
            value={prefs.agentAutocomplete ?? true}
            onChange={(value) => updatePrefs({ agentAutocomplete: value })}
          />
        </SettingsRow>

        <SettingsRow
          title={t("agents.autoApprove")}
          description={t("agents.autoApproveDesc")}
        >
          <AgentSwitch
            label={t("agents.autoApprove")}
            value={prefs.autoApproveModeTransitions ?? false}
            onChange={(value) =>
              updatePrefs({ autoApproveModeTransitions: value })
            }
          />
        </SettingsRow>
      </div>

      <h2 className="agent-settings-heading">{t("agents.thirdParty")}</h2>
      <div className="agent-settings-group">
        <SettingsRow
          title={t("agents.includeThirdParty")}
          description={t("agents.includeThirdPartyDesc")}
        >
          <AgentSwitch
            label={t("agents.includeThirdParty")}
            value={prefs.includeThirdPartyConfigs ?? true}
            onChange={(value) =>
              updatePrefs({ includeThirdPartyConfigs: value })
            }
          />
        </SettingsRow>
      </div>

      <h2 className="agent-settings-heading">{t("agents.contextAndTools")}</h2>
      <div className="agent-settings-group">
        <SettingsRow
          title={t("agents.webSearch")}
          description={t("agents.webSearchDesc")}
        >
          <AgentSwitch
            label={t("agents.webSearch")}
            value={prefs.webSearchTool ?? true}
            onChange={(value) => updatePrefs({ webSearchTool: value })}
          />
        </SettingsRow>

        <SettingsRow
          title={t("agents.autoAcceptWebSearch")}
          description={t("agents.autoAcceptWebSearchDesc")}
          disabled
        >
          <AgentSwitch
            label={t("agents.autoAcceptWebSearch")}
            value={prefs.autoAcceptWebSearch ?? true}
            disabled
            onChange={(value) => updatePrefs({ autoAcceptWebSearch: value })}
          />
        </SettingsRow>

        <SettingsRow
          title={t("agents.webFetch")}
          description={t("agents.webFetchDesc")}
        >
          <AgentSwitch
            label={t("agents.webFetch")}
            value={prefs.webFetchTool ?? true}
            onChange={(value) => updatePrefs({ webFetchTool: value })}
          />
        </SettingsRow>

        <SettingsRow
          title={t("agents.waitMcp")}
          description={t("agents.waitMcpDesc")}
        >
          <AgentSwitch
            label={t("agents.waitMcp")}
            value={prefs.waitForMcpAuth ?? true}
            onChange={(value) => updatePrefs({ waitForMcpAuth: value })}
          />
        </SettingsRow>
      </div>

      <AcpKernelsSection />
    </div>
  );
}
