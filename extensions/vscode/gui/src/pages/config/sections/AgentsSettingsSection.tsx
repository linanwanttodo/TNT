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
          className="agent-pill agent-select-pill"
          aria-label={label}
          disabled={disabled}
        >
          <span>
            {options.find((opt) => opt.value === value)?.label ?? value}
          </span>
          <ChevronDownIcon className="h-2 w-2" />
        </ListboxButton>
        <ListboxOptions className="agent-popover w-[160px]">
          {options.map((option) => (
            <ListboxOption
              key={option.value}
              value={option.value}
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

const STEER_OPTIONS = [
  { label: "Steer", value: "steer" },
  { label: "Queue", value: "queue" },
];

const USAGE_OPTIONS = [
  { label: "Auto", value: "auto" },
  { label: "Always", value: "always" },
  { label: "Never", value: "never" },
];

export function AgentsSettingsSection() {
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
      <h1 className="agent-settings-page-title">Agents</h1>

      <h2 className="agent-settings-heading">Conversation</h2>
      <div className="agent-settings-group">
        <SettingsRow
          title="Text Size"
          description="Adjust the conversation text size"
        >
          <AgentSelect
            label="Text Size"
            value={
              fontSize === 13 ? "small" : fontSize === 15 ? "large" : "default"
            }
            options={[
              { label: "Default", value: "default" },
              { label: "Small", value: "small" },
              { label: "Large", value: "large" },
            ]}
            onChange={updateFontSize}
          />
        </SettingsRow>

        <SettingsRow
          title="Submit with Ctrl + Enter"
          description="Ctrl+Enter submits chat, Enter inserts a newline"
        >
          <AgentSwitch
            label="Submit with Ctrl + Enter"
            value={prefs.submitWithCtrlEnter ?? true}
            onChange={(value) => updatePrefs({ submitWithCtrlEnter: value })}
          />
        </SettingsRow>

        <SettingsRow
          title="Default Model"
          description="What model new agents use by default"
        >
          <button
            type="button"
            className="agent-pill agent-select-pill"
            onClick={() => navigate(CONFIG_ROUTES.MODELS)}
          >
            <span className="line-clamp-1 break-all">
              {selectedModel?.title ?? "Select model"}
            </span>
            <ChevronDownIcon className="h-2 w-2" />
          </button>
        </SettingsRow>

        <SettingsRow
          title="New Messages"
          description="Choose the default behavior of messages sent while Agent is working"
        >
          <AgentSelect
            label="New Messages"
            value={prefs.newMessages ?? "steer"}
            options={STEER_OPTIONS}
            onChange={(value) =>
              updatePrefs({
                newMessages: value as AgentSettingsPrefs["newMessages"],
              })
            }
          />
        </SettingsRow>

        <SettingsRow
          title="Manually Sent Messages from Queue"
          description="Choose the default behavior of messages sent from the queue"
        >
          <AgentSelect
            label="Manually Sent Messages from Queue"
            value={prefs.queuedMessages ?? "steer"}
            options={STEER_OPTIONS}
            onChange={(value) =>
              updatePrefs({
                queuedMessages: value as AgentSettingsPrefs["queuedMessages"],
              })
            }
          />
        </SettingsRow>

        <SettingsRow
          title="Code Block Word Wrap"
          description="Wrap long lines in Agent conversation code blocks"
        >
          <AgentSwitch
            label="Code Block Word Wrap"
            value={config.ui?.codeWrap ?? false}
            onChange={updateCodeWrap}
          />
        </SettingsRow>

        <SettingsRow
          title="Usage Summary"
          description="When to show the usage summary at the bottom of the chat pane"
        >
          <AgentSelect
            label="Usage Summary"
            value={prefs.usageSummary ?? "auto"}
            options={USAGE_OPTIONS}
            onChange={(value) =>
              updatePrefs({
                usageSummary: value as AgentSettingsPrefs["usageSummary"],
              })
            }
          />
        </SettingsRow>

        <SettingsRow
          title="Agent Autocomplete"
          description="Contextual suggestions while prompting Agent"
        >
          <AgentSwitch
            label="Agent Autocomplete"
            value={prefs.agentAutocomplete ?? true}
            onChange={(value) => updatePrefs({ agentAutocomplete: value })}
          />
        </SettingsRow>

        <SettingsRow
          title="Auto-Approve Mode Transitions"
          description="Allow agent to switch to modes like Plan or Debug without asking"
        >
          <AgentSwitch
            label="Auto-Approve Mode Transitions"
            value={prefs.autoApproveModeTransitions ?? false}
            onChange={(value) =>
              updatePrefs({ autoApproveModeTransitions: value })
            }
          />
        </SettingsRow>
      </div>

      <h2 className="agent-settings-heading">Third-Party Imports</h2>
      <div className="agent-settings-group">
        <SettingsRow
          title="Include Third-Party Plugins, Skills, and Other Configs"
          description="Automatically import agent configs from other tools"
        >
          <AgentSwitch
            label="Include Third-Party Plugins, Skills, and Other Configs"
            value={prefs.includeThirdPartyConfigs ?? true}
            onChange={(value) =>
              updatePrefs({ includeThirdPartyConfigs: value })
            }
          />
        </SettingsRow>
      </div>

      <h2 className="agent-settings-heading">Context and Tools</h2>
      <div className="agent-settings-group">
        <SettingsRow
          title="Web Search Tool"
          description="Allow Agent to search the web for relevant information"
        >
          <AgentSwitch
            label="Web Search Tool"
            value={prefs.webSearchTool ?? true}
            onChange={(value) => updatePrefs({ webSearchTool: value })}
          />
        </SettingsRow>

        <SettingsRow
          title="Auto-Accept Web Search"
          description="Enabled by Run Everything Auto-Run Mode: Agent bypasses approval prompts for tools including Web Search."
          disabled
        >
          <AgentSwitch
            label="Auto-Accept Web Search"
            value={prefs.autoAcceptWebSearch ?? true}
            disabled
            onChange={(value) => updatePrefs({ autoAcceptWebSearch: value })}
          />
        </SettingsRow>

        <SettingsRow
          title="Web Fetch Tool"
          description="Allow Agent to fetch content from URLs"
        >
          <AgentSwitch
            label="Web Fetch Tool"
            value={prefs.webFetchTool ?? true}
            onChange={(value) => updatePrefs({ webFetchTool: value })}
          />
        </SettingsRow>

        <SettingsRow
          title="Wait for MCP Authentication"
          description="Wait indefinitely to authenticate when prompted."
        >
          <AgentSwitch
            label="Wait for MCP Authentication"
            value={prefs.waitForMcpAuth ?? true}
            onChange={(value) => updatePrefs({ waitForMcpAuth: value })}
          />
        </SettingsRow>
      </div>
    </div>
  );
}
