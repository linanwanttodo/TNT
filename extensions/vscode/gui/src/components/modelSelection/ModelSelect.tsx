import {
  ArrowPathIcon,
  CheckIcon,
  ChevronDownIcon,
  CubeIcon,
  MagnifyingGlassIcon,
  PlusIcon,
} from "@heroicons/react/24/outline";
import { useEffect, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import { useAuth } from "../../context/Auth";
import { translate } from "../../i18n";
import { useAppDispatch, useAppSelector } from "../../redux/hooks";
import { setModelPickerMounted } from "../../redux/slices/uiSlice";
import { updateSelectedModelByRole } from "../../redux/thunks/updateSelectedModelByRole";
import { getMetaKeyLabel, isMetaEquivalentKeyPressed } from "../../util";
import {
  AgentModelPrefs,
  getLocalStorage,
  setLocalStorage,
} from "../../util/localStorage";
import { useOpenSettings } from "../../util/navigation";
import {
  Button,
  Listbox,
  ListboxButton,
  ListboxOption,
  ListboxOptions,
} from "../ui";
import { Divider } from "../ui/Divider";

interface Option {
  value: string;
  title: string;
  apiKey?: string;
  /** Key configured host-side; settings models never ship the key itself. */
  hasApiKey?: boolean;
  apiBase?: string;
  sourceFile?: string;
  isAutoDetected?: boolean;
  contextLength?: number;
}

const EFFORTS = ["Low", "Medium", "High", "Extra High", "Max"];

function formatEndpoint(apiBase?: string): string | undefined {
  if (!apiBase) {
    return undefined;
  }
  return apiBase
    .replace(/^https?:\/\//, "")
    .replace(/\/+$/, "")
    .toUpperCase();
}

function formatContext(value?: number): string {
  if (!value || value <= 0) {
    return "";
  }
  if (value >= 1_000_000) {
    return `${Number((value / 1_000_000).toFixed(1))}M`;
  }
  return `${Math.round(value / 1000)}K`;
}

function contextOptions(model?: Option): string[] {
  const values = new Set<string>();
  if (model?.contextLength) {
    values.add(formatContext(model.contextLength));
  }
  for (const preset of [100_000, 128_000, 200_000, 500_000, 1_000_000]) {
    values.add(formatContext(preset));
  }
  return [...values];
}

function modelSelectTitle(model: any): string {
  if (model?.title) return model?.title;
  if (model?.model !== undefined && model?.model.trim() !== "") {
    if (model?.class_name) {
      return `${model?.class_name} - ${model?.model}`;
    }
    return model?.model;
  }
  return model?.class_name;
}

function optionHasKey(option: Option): boolean {
  return option.hasApiKey ?? option.apiKey !== "";
}

function ModelSelect() {
  const dispatch = useAppDispatch();
  const navigate = useNavigate();
  const openSettings = useOpenSettings();

  const isInEdit = useAppSelector((store) => store.session.isInEdit);
  const config = useAppSelector((state) => state.config.config);
  const isConfigLoading = useAppSelector((state) => state.config.loading);
  const buttonRef = useRef<HTMLButtonElement>(null);
  const modelPickerOpenRequests = useAppSelector(
    (state) => state.ui.modelPickerOpenRequests,
  );
  const seenPickerRequests = useRef(modelPickerOpenRequests);

  // `/model` with no argument: open this picker programmatically. The
  // headlessui Listbox opens on button click, so a synthetic click is
  // the supported path; the counter makes repeat requests re-open it.
  useEffect(() => {
    if (modelPickerOpenRequests > seenPickerRequests.current) {
      seenPickerRequests.current = modelPickerOpenRequests;
      buttonRef.current?.click();
    }
  }, [modelPickerOpenRequests]);

  // Register mount so /model can tell the user when no picker is
  // visible instead of dropping the request silently.
  useEffect(() => {
    dispatch(setModelPickerMounted(true));
    return () => {
      dispatch(setModelPickerMounted(false));
    };
  }, [dispatch]);
  const [options, setOptions] = useState<Option[]>([]);
  const [sortedOptions, setSortedOptions] = useState<Option[]>([]);
  const [modelQuery, setModelQuery] = useState("");
  const [autoMode, setAutoMode] = useState(false);
  const [panelModel, setPanelModel] = useState<Option | null>(null);
  const [modelConfigs, setModelConfigs] = useState<
    Record<string, AgentModelPrefs>
  >(() => getLocalStorage("agentModelConfigs") ?? {});
  const { selectedProfile } = useAuth();

  let selectedModel = null;
  let allModels = null;
  if (isInEdit) {
    allModels = config.modelsByRole.edit;
    selectedModel = config.selectedModelByRole.edit;
  }
  if (!selectedModel) {
    selectedModel = config.selectedModelByRole.chat;
  }
  if (!allModels || allModels.length === 0) {
    allModels = config.modelsByRole.chat;
  }

  const activePanelModel =
    panelModel ??
    options.find(
      (option) => option.value === modelSelectTitle(selectedModel),
    ) ??
    null;

  const prefs: AgentModelPrefs = activePanelModel
    ? (modelConfigs[activePanelModel.title] ?? {})
    : {};

  const currentEffort = selectedModel
    ? (modelConfigs[modelSelectTitle(selectedModel)]?.effort ?? "High")
    : "High";

  const updatePrefs = (patch: Partial<AgentModelPrefs>) => {
    if (!activePanelModel) {
      return;
    }
    const next = { ...(modelConfigs[activePanelModel.title] ?? {}), ...patch };
    const all = { ...modelConfigs, [activePanelModel.title]: next };
    setModelConfigs(all);
    setLocalStorage("agentModelConfigs", all);
  };

  useEffect(() => {
    const alphaSort = [...options].sort((a, b) =>
      a.title.localeCompare(b.title),
    );
    const enabledOptions = alphaSort.filter(optionHasKey);
    const disabledOptions = alphaSort.filter((option) => !optionHasKey(option));
    setSortedOptions([...enabledOptions, ...disabledOptions]);
  }, [options]);

  useEffect(() => {
    setOptions(
      allModels.map((model) => {
        return {
          value: model.title,
          title: modelSelectTitle(model),
          apiKey: model.apiKey,
          hasApiKey: model.hasApiKey,
          apiBase: model.apiBase,
          sourceFile: model.sourceFile,
          isAutoDetected: model.isFromAutoDetect,
          contextLength: model.contextLength,
        };
      }),
    );
  }, [allModels]);

  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if (
        event.key === "'" &&
        isMetaEquivalentKeyPressed(event as any) &&
        !event.shiftKey
      ) {
        if (!selectedProfile) {
          return;
        }

        const direction = event.shiftKey ? -1 : 1;
        const currentIndex = options.findIndex(
          (option) => option.value === selectedModel?.title,
        );
        let nextIndex = (currentIndex + 1 * direction) % options.length;
        if (nextIndex < 0) nextIndex = options.length - 1;
        const newModelTitle = options[nextIndex].value;

        void dispatch(
          updateSelectedModelByRole({
            selectedProfile,
            role: "chat",
            modelTitle: newModelTitle,
          }),
        );
      }
    };

    window.addEventListener("keydown", handleKeyDown);
    return () => {
      window.removeEventListener("keydown", handleKeyDown);
    };
  }, [options, selectedModel]);

  function onClickConfigureModels(e: React.MouseEvent) {
    e.stopPropagation();
    e.preventDefault();

    if (buttonRef.current) {
      buttonRef.current.classList.add("hidden");
      setTimeout(() => {
        buttonRef.current?.classList.remove("hidden");
      });
    }

    openSettings("models");
  }

  const hasNoModels = allModels?.length === 0;
  const visibleOptions = sortedOptions.filter((option) =>
    `${option.title} ${option.value}`
      .toLowerCase()
      .includes(modelQuery.toLowerCase()),
  );

  return (
    <Listbox
      onChange={async (val: string) => {
        if (val === selectedModel?.title) return;
        void dispatch(
          updateSelectedModelByRole({
            selectedProfile,
            role: isInEdit ? "edit" : "chat",
            modelTitle: val,
          }),
        );
      }}
    >
      <div className="relative flex">
        <ListboxButton
          variant="agent"
          data-testid="model-select-button"
          ref={buttonRef}
          className="agent-pill agent-model-pill"
        >
          <span className="agent-pill-label">
            {modelSelectTitle(selectedModel) || translate("model.select")}
          </span>
          <span className="agent-model-effort">
            {translate(`effort.${currentEffort}`)}
          </span>
          <ChevronDownIcon
            className="hidden h-2 w-2 flex-shrink-0 min-[200px]:flex"
            aria-hidden="true"
          />
        </ListboxButton>
        <ListboxOptions
          variant="agent"
          className="agent-popover agent-model-popover"
          style={{
            flexDirection: "row",
            alignItems: "stretch",
            overflow: "hidden",
            maxWidth: "none",
            minWidth: 0,
            borderRadius: 10,
          }}
        >
          <div className="agent-model-main">
            <div className="agent-search-row">
              <MagnifyingGlassIcon className="h-3.5 w-3.5" />
              <input
                placeholder={translate("model.search")}
                value={modelQuery}
                onChange={(e) => setModelQuery(e.target.value)}
                onKeyDown={(e) => e.stopPropagation()}
              />
            </div>

            <div className="agent-switch-row">
              {translate("model.auto")}
              <button
                type="button"
                aria-label="Auto"
                className="agent-switch"
                data-on={autoMode}
                onClick={() => {
                  const next = !autoMode;
                  setAutoMode(next);
                  if (next) {
                    const first = sortedOptions.find(optionHasKey);
                    if (first && first.value !== selectedModel?.title) {
                      void dispatch(
                        updateSelectedModelByRole({
                          selectedProfile,
                          role: isInEdit ? "edit" : "chat",
                          modelTitle: first.value,
                        }),
                      );
                    }
                  }
                }}
              />
            </div>

            <div className="agent-menu-sep" />

            <div className="agent-model-scroll no-scrollbar">
              {isConfigLoading ? (
                <div className="text-description flex items-center gap-2 px-2 pb-2 pt-1 text-xs">
                  <ArrowPathIcon className="animate-spin-slow h-3 w-3" />
                  <span>{translate("model.loadingConfig")}</span>
                </div>
              ) : hasNoModels ? (
                <div className="text-description-muted px-2 py-4 text-center text-sm">
                  {translate("model.noModels")}
                </div>
              ) : (
                visibleOptions.map((option) => {
                  const isSelected = option.value === selectedModel?.title;
                  return (
                    <ListboxOption
                      key={option.value}
                      value={option.value}
                      disabled={!optionHasKey(option)}
                      variant="agent"
                      className="agent-menu-item"
                      data-active={panelModel?.value === option.value}
                      onMouseEnter={() => setPanelModel(option)}
                      onFocus={() => setPanelModel(option)}
                    >
                      <span className="flex min-w-0 items-center gap-2">
                        <CubeIcon className="h-3 w-3 flex-shrink-0" />
                        <span className="line-clamp-1">
                          {option.title}
                          {formatEndpoint(option.apiBase) && (
                            <span className="agent-model-endpoint ml-1.5">
                              {formatEndpoint(option.apiBase)}
                            </span>
                          )}
                        </span>
                      </span>
                      {isSelected && (
                        <CheckIcon className="h-3 w-3 flex-shrink-0" />
                      )}
                    </ListboxOption>
                  );
                })
              )}
            </div>

            <div className="agent-menu-sep" />

            {!isConfigLoading && (
              <>
                <Divider className="!my-0" />
                <button
                  type="button"
                  className="agent-menu-item"
                  onClick={onClickConfigureModels}
                >
                  <span className="text-description flex flex-row items-center">
                    <PlusIcon className="mr-1.5 h-3.5 w-3.5" />
                    {translate("model.moreModels")}
                  </span>
                </button>

                <Divider className="!my-0" />
                <div className="text-description flex items-center justify-start p-2">
                  <span className="block text-[10px]">
                    {translate("model.toggleHint", {
                      key: `${getMetaKeyLabel()}'`,
                    })}
                  </span>
                </div>
              </>
            )}
          </div>

          <div className="agent-model-side">
            <div className="agent-menu-heading">
              {activePanelModel?.title ?? translate("model.title")}
            </div>

            <div className="agent-menu-heading">
              {translate("model.context")}
            </div>
            {contextOptions(activePanelModel ?? undefined).map((value) => (
              <button
                key={value}
                type="button"
                className="agent-menu-item"
                data-active={prefs.context === value}
                onClick={() => updatePrefs({ context: value })}
              >
                {value}
                {prefs.context === value && <CheckIcon className="h-3 w-3" />}
              </button>
            ))}

            <div className="agent-menu-sep" />
            <div className="agent-menu-heading">
              {translate("model.effort")}
            </div>
            {EFFORTS.map((value) => (
              <button
                key={value}
                type="button"
                className="agent-menu-item"
                data-active={prefs.effort === value}
                onClick={() => updatePrefs({ effort: value })}
              >
                {translate(`effort.${value}`)}
                {prefs.effort === value && <CheckIcon className="h-3 w-3" />}
              </button>
            ))}
          </div>
        </ListboxOptions>
      </div>
    </Listbox>
  );
}

export default ModelSelect;
