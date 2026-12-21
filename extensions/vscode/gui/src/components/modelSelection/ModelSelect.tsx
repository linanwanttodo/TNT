import {
  ArrowPathIcon,
  CheckIcon,
  ChevronDownIcon,
  ChevronLeftIcon,
  CubeIcon,
  MagnifyingGlassIcon,
  PlusIcon,
} from "@heroicons/react/24/outline";
import { useContext, useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useAuth } from "../../context/Auth";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { translate } from "../../i18n";
import { useAppDispatch, useAppSelector } from "../../redux/hooks";
import {
  setAcpConfigOptions,
  setKernelSelection,
  setKernels,
} from "../../redux/slices/sessionSlice";
import { setModelPickerMounted } from "../../redux/slices/uiSlice";
import { updateSelectedModelByRole } from "../../redux/thunks/updateSelectedModelByRole";
import { getMetaKeyLabel, isMetaEquivalentKeyPressed } from "../../util";
import {
  AgentModelPrefs,
  getLocalStorage,
  setLocalStorage,
} from "../../util/localStorage";
import { useOpenSettings } from "../../util/navigation";
import { KernelIcon } from "../icons/AgentAvatar";
import { Divider } from "../ui/Divider";
import {
  closeAcpSession,
  listKernels,
  openAcpSession,
  setAcpConfigOption,
} from "./acpClient";
import {
  NATIVE_KERNEL_ID,
  type AcpConfigOption,
  type AcpKernelInfo,
} from "./acpTypes";
import {
  currentSelectOptionName,
  flattenSelectOptions,
  initialSelectorState,
  kernelLevelAvailable,
  nativeConfigOptions,
  normalizeSelectorState,
  partitionConfigOptions,
  reduceSelector,
  type NativeModelOption,
  type SelectorState,
} from "./selectorState";

interface Option extends NativeModelOption {
  apiKey?: string;
  /** Key configured host-side; settings models never ship the key itself. */
  hasApiKey?: boolean;
  apiBase?: string;
  sourceFile?: string;
  isAutoDetected?: boolean;
}

function formatEndpoint(apiBase?: string): string | undefined {
  if (!apiBase) {
    return undefined;
  }
  return apiBase
    .replace(/^https?:\/\//, "")
    .replace(/\/+$/, "")
    .toUpperCase();
}

function optionHasKey(option: Option): boolean {
  return option.hasApiKey ?? option.apiKey !== "";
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

function SwitchRow({
  label,
  on,
  onToggle,
  tag,
  title,
}: {
  label: string;
  on: boolean;
  onToggle: () => void;
  tag?: string;
  title?: string;
}) {
  return (
    <div className="agent-switch-row" title={title}>
      <span className="flex items-center gap-2">
        {label}
        {tag && <span className="agent-prefs-tag">{tag}</span>}
      </span>
      <button
        type="button"
        aria-label={label}
        className="agent-switch"
        data-on={on}
        onClick={onToggle}
      />
    </div>
  );
}

/** One config option rendered generically (select list or boolean switch). */
function ConfigOptionControl({
  option,
  onChange,
  prefsOnlyTag,
}: {
  option: AcpConfigOption;
  onChange: (value: string | boolean) => void;
  prefsOnlyTag?: string;
}) {
  if (option.type === "boolean") {
    return (
      <SwitchRow
        label={option.name}
        on={option.currentValue}
        tag={prefsOnlyTag}
        title={option.description ?? undefined}
        onToggle={() => onChange(!option.currentValue)}
      />
    );
  }
  let lastGroup: string | undefined;
  return (
    <>
      {flattenSelectOptions(option).map((item) => {
        const heading =
          item.groupName && item.groupName !== lastGroup
            ? item.groupName
            : undefined;
        lastGroup = item.groupName;
        const active = option.currentValue === item.value;
        return (
          <div key={`${item.groupName ?? ""}:${item.value}`}>
            {heading && <div className="agent-menu-heading">{heading}</div>}
            <button
              type="button"
              className="agent-menu-item"
              data-active={active}
              title={item.description ?? undefined}
              onClick={() => onChange(item.value)}
            >
              <span className="line-clamp-1">{item.name}</span>
              {active && <CheckIcon className="h-3 w-3 flex-shrink-0" />}
            </button>
          </div>
        );
      })}
    </>
  );
}

function ModelSelect() {
  const dispatch = useAppDispatch();
  const openSettings = useOpenSettings();
  const ideMessenger = useContext(IdeMessengerContext);

  const isInEdit = useAppSelector((store) => store.session.isInEdit);
  const config = useAppSelector((state) => state.config.config);
  const isConfigLoading = useAppSelector((state) => state.config.loading);
  const sessionId = useAppSelector((state) => state.session.id);
  const historyEmpty = useAppSelector(
    (state) => state.session.history.length === 0,
  );
  const kernelId = useAppSelector((state) => state.session.kernelId);
  const kernelLocked = useAppSelector((state) => state.session.kernelLocked);
  const kernels = useAppSelector((state) => state.session.kernels);
  const acpConfigOptions = useAppSelector(
    (state) => state.session.acpConfigOptions,
  );
  const acpAgentName = useAppSelector((state) => state.session.acpAgentName);
  const acpNotice = useAppSelector((state) => state.session.acpNotice);

  const isNative = kernelId === NATIVE_KERNEL_ID;
  const selectorCtx = { historyEmpty, kernelLocked };
  const [selector, setSelector] = useState<SelectorState>(() =>
    initialSelectorState(selectorCtx),
  );
  const [modelQuery, setModelQuery] = useState("");
  const [autoMode, setAutoMode] = useState(false);
  const [connectingKernelId, setConnectingKernelId] = useState<string | null>(
    null,
  );
  const [error, setError] = useState<string | null>(null);
  const [modelConfigs, setModelConfigs] = useState<
    Record<string, AgentModelPrefs>
  >(() => getLocalStorage("agentModelConfigs") ?? {});
  const { selectedProfile } = useAuth();
  const buttonRef = useRef<HTMLButtonElement>(null);
  const modelPickerOpenRequests = useAppSelector(
    (state) => state.ui.modelPickerOpenRequests,
  );
  const seenPickerRequests = useRef(modelPickerOpenRequests);

  // `/model` with no argument: open this picker programmatically. The
  // counter makes repeat requests re-open it.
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

  const act = (action: Parameters<typeof reduceSelector>[1]) =>
    setSelector((state) => reduceSelector(state, action, selectorCtx));

  // History filling (first send) removes the kernel level under us.
  const level = normalizeSelectorState(selector, selectorCtx).level;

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

  const nativeOptions: Option[] = useMemo(() => {
    const mapped = (allModels ?? []).map((model: any) => ({
      value: model.title,
      title: modelSelectTitle(model),
      apiKey: model.apiKey,
      hasApiKey: model.hasApiKey,
      apiBase: model.apiBase,
      sourceFile: model.sourceFile,
      isAutoDetected: model.isFromAutoDetect,
      tag: formatEndpoint(model.apiBase),
      disabled: !optionHasKey({
        value: model.title,
        title: modelSelectTitle(model),
        apiKey: model.apiKey,
        hasApiKey: model.hasApiKey,
      }),
      contextLength: model.contextLength,
    }));
    const alpha = [...mapped].sort((a, b) => a.title.localeCompare(b.title));
    return [
      ...alpha.filter((option) => !option.disabled),
      ...alpha.filter((option) => option.disabled),
    ];
  }, [allModels]);

  const editTargetOption =
    nativeOptions.find((option) => option.value === selector.editTargetId) ??
    nativeOptions.find(
      (option) => option.value === modelSelectTitle(selectedModel),
    ) ??
    null;

  const editPrefs: AgentModelPrefs = editTargetOption
    ? (modelConfigs[editTargetOption.title] ?? {})
    : {};
  const selectedPrefs: AgentModelPrefs = selectedModel
    ? (modelConfigs[modelSelectTitle(selectedModel)] ?? {})
    : {};

  const updatePrefs = (modelTitle: string, patch: Partial<AgentModelPrefs>) => {
    const all = {
      ...modelConfigs,
      [modelTitle]: { ...(modelConfigs[modelTitle] ?? {}), ...patch },
    };
    setModelConfigs(all);
    setLocalStorage("agentModelConfigs", all);
  };

  // Unified option shape: native prefs adapted, external as reported.
  const configOptions = isNative
    ? nativeConfigOptions({
        models: nativeOptions,
        selectedTitle: selectedModel?.title,
        panelModel: editTargetOption,
        prefs: editPrefs,
      })
    : acpConfigOptions;
  const partitioned = partitionConfigOptions(configOptions);
  // External Auto/MAX-style booleans surface at the top like native ones;
  // the rest stay in the Edit panel's Options section.
  const topSwitches = isNative
    ? []
    : partitioned.options.filter(
        (option) =>
          option.type === "boolean" &&
          /auto|max/i.test(`${option.id} ${option.name}`),
      );
  const editOptions = partitioned.options.filter(
    (option) => !topSwitches.includes(option),
  );

  const currentKernel: AcpKernelInfo | undefined = kernels.find(
    (kernel) => kernel.id === kernelId,
  );
  const externalModelName = currentSelectOptionName(partitioned.model);
  const effortName = isNative
    ? translate(`effort.${selectedPrefs.effort ?? "High"}`)
    : currentSelectOptionName(
        partitioned.effort.find(
          (option): option is Extract<AcpConfigOption, { type: "select" }> =>
            option.type === "select",
        ) ?? null,
      );

  const refreshKernels = async () => {
    try {
      const { kernels: fresh } = await listKernels(ideMessenger);
      dispatch(setKernels(fresh));
    } catch {
      // Keep the last known list; opening a kernel reports real errors.
    }
  };

  const pickKernel = async (kernel: AcpKernelInfo) => {
    setError(null);
    if (kernel.id === kernelId) {
      act({ type: "selectKernel" });
      return;
    }
    setConnectingKernelId(kernel.id);
    try {
      if (kernel.kind === "native") {
        if (!isNative) {
          await closeAcpSession(ideMessenger, sessionId);
        }
        dispatch(setKernelSelection({ kernelId: NATIVE_KERNEL_ID }));
      } else {
        const sessionState = await openAcpSession(
          ideMessenger,
          sessionId,
          kernel.id,
        );
        dispatch(setKernelSelection({ kernelId: kernel.id, sessionState }));
      }
      act({ type: "selectKernel" });
    } catch (e) {
      // Stay on the kernel level and say why; never pretend it switched.
      setError(
        translate("model.kernelError", {
          error: e instanceof Error ? e.message : String(e),
        }),
      );
    } finally {
      setConnectingKernelId(null);
    }
  };

  const changeConfigOption = async (
    option: AcpConfigOption,
    value: string | boolean,
  ) => {
    setError(null);
    if (isNative) {
      // Native Context/Effort/Fast/MAX are stored prefs only (no engine
      // consumer yet); the panel labels them as such.
      if (option.id === "context" && editTargetOption) {
        updatePrefs(editTargetOption.title, { context: String(value) });
      } else if (option.id === "effort" && editTargetOption) {
        updatePrefs(editTargetOption.title, { effort: String(value) });
      } else if (option.id === "fast" && editTargetOption) {
        updatePrefs(editTargetOption.title, { fast: !!value });
      } else if (option.id === "maxMode" && selectedModel) {
        updatePrefs(modelSelectTitle(selectedModel), { maxMode: !!value });
      }
      return;
    }
    try {
      const { configOptions: fresh } = await setAcpConfigOption(
        ideMessenger,
        sessionId,
        option.id,
        value,
      );
      dispatch(setAcpConfigOptions(fresh));
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  };

  const pickNativeModel = (value: string, close: () => void) => {
    if (value !== selectedModel?.title) {
      void dispatch(
        updateSelectedModelByRole({
          selectedProfile,
          role: isInEdit ? "edit" : "chat",
          modelTitle: value,
        }),
      );
    }
    close();
  };

  const pickExternalModel = async (value: string, close: () => void) => {
    if (!partitioned.model || value === partitioned.model.currentValue) {
      close();
      return;
    }
    await changeConfigOption(partitioned.model, value);
    close();
  };

  // Cmd+' cycles native models (external kernels own their model list).
  useEffect(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if (
        event.key === "'" &&
        isMetaEquivalentKeyPressed(event as any) &&
        !event.shiftKey &&
        isNative &&
        selectedProfile &&
        nativeOptions.length
      ) {
        const currentIndex = nativeOptions.findIndex(
          (option) => option.value === selectedModel?.title,
        );
        let nextIndex = (currentIndex + 1) % nativeOptions.length;
        if (nextIndex < 0) nextIndex = nativeOptions.length - 1;
        void dispatch(
          updateSelectedModelByRole({
            selectedProfile,
            role: "chat",
            modelTitle: nativeOptions[nextIndex].value,
          }),
        );
      }
    };
    window.addEventListener("keydown", handleKeyDown);
    return () => window.removeEventListener("keydown", handleKeyDown);
  }, [nativeOptions, selectedModel, selectedProfile, isNative, dispatch]);

  function onClickConfigureModels(e: React.MouseEvent) {
    e.stopPropagation();
    e.preventDefault();

    if (buttonRef.current) {
      buttonRef.current.classList.add("hidden");
      setTimeout(() => {
        buttonRef.current?.classList.remove("hidden");
      });
    }

    setPanelOpen(false);
    openSettings("models");
  }

  const hasNoModels = (allModels?.length ?? 0) === 0;
  const visibleNativeOptions = nativeOptions.filter((option) =>
    `${option.title} ${option.value}`
      .toLowerCase()
      .includes(modelQuery.toLowerCase()),
  );
  const externalModelItems = partitioned.model
    ? flattenSelectOptions(partitioned.model).filter((item) =>
        item.name.toLowerCase().includes(modelQuery.toLowerCase()),
      )
    : [];

  const kernelLevel = (
    <div className="agent-selector-card">
      <div className="agent-selector-header">
        <span>{translate("model.kernel")}</span>
      </div>
      {kernels.map((kernel) => {
        const unavailable = !kernel.installed || !kernel.enabled;
        const hint = !kernel.installed
          ? (kernel.installHint ?? translate("model.kernelNotInstalled"))
          : !kernel.enabled
            ? translate("model.kernelDisabled")
            : kernel.kind === "native"
              ? translate("model.kernelNativeDesc")
              : kernel.command;
        return (
          <button
            key={kernel.id}
            type="button"
            className="agent-menu-item agent-kernel-row"
            data-active={kernel.id === kernelId}
            disabled={unavailable || connectingKernelId !== null}
            onClick={() => void pickKernel(kernel)}
          >
            <span className="flex min-w-0 items-center gap-2">
              <KernelIcon kernelId={kernel.id} name={kernel.name} size={18} />
              <span className="min-w-0">
                <span className="line-clamp-1">{kernel.name}</span>
                {hint && <span className="agent-kernel-hint">{hint}</span>}
                {connectingKernelId === kernel.id && (
                  <span className="agent-kernel-hint">
                    {translate("model.kernelConnecting")}
                  </span>
                )}
              </span>
            </span>
            {kernel.id === kernelId && (
              <CheckIcon className="h-3 w-3 flex-shrink-0" />
            )}
          </button>
        );
      })}
      {error && <div className="agent-selector-error">{error}</div>}
    </div>
  );

  const modelLevel = (close: () => void) => (
    <div className="agent-selector-card">
      <div className="agent-selector-header">
        {kernelLevelAvailable(selectorCtx) ? (
          <button
            type="button"
            className="agent-selector-back"
            onClick={() => act({ type: "back" })}
          >
            <ChevronLeftIcon className="h-3 w-3" />
            {currentKernel?.name ?? kernelId}
          </button>
        ) : (
          <span className="flex items-center gap-1.5">
            {!isNative && (
              <KernelIcon kernelId={kernelId} name={currentKernel?.name} />
            )}
            {currentKernel?.name ?? kernelId}
          </span>
        )}
      </div>

      <div className="agent-search-row">
        <MagnifyingGlassIcon className="h-3.5 w-3.5" />
        <input
          placeholder={translate("model.search")}
          value={modelQuery}
          onChange={(e) => setModelQuery(e.target.value)}
          onKeyDown={(e) => e.stopPropagation()}
        />
      </div>

      {isNative ? (
        <>
          <SwitchRow
            label={translate("model.auto")}
            on={autoMode}
            onToggle={() => {
              const next = !autoMode;
              setAutoMode(next);
              if (next) {
                const first = nativeOptions.find((option) => !option.disabled);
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
          <SwitchRow
            label={translate("model.maxMode")}
            on={selectedPrefs.maxMode ?? false}
            tag={translate("model.prefsOnlyTag")}
            title={translate("model.prefsOnly")}
            onToggle={() =>
              selectedModel &&
              updatePrefs(modelSelectTitle(selectedModel), {
                maxMode: !(selectedPrefs.maxMode ?? false),
              })
            }
          />
        </>
      ) : (
        topSwitches.map((option) => (
          <ConfigOptionControl
            key={option.id}
            option={option}
            onChange={(value) => void changeConfigOption(option, value)}
          />
        ))
      )}

      <div className="agent-menu-sep" />

      <div className="agent-model-scroll no-scrollbar">
        {isNative ? (
          isConfigLoading ? (
            <div className="text-description flex items-center gap-2 px-2 pb-2 pt-1 text-xs">
              <ArrowPathIcon className="animate-spin-slow h-3 w-3" />
              <span>{translate("model.loadingConfig")}</span>
            </div>
          ) : hasNoModels ? (
            <div className="text-description-muted px-2 py-4 text-center text-sm">
              {translate("model.noModels")}
            </div>
          ) : (
            visibleNativeOptions.map((option) => {
              const isSelected = option.value === selectedModel?.title;
              return (
                <div
                  key={option.value}
                  className="agent-menu-item agent-model-row"
                  data-active={selector.editTargetId === option.value}
                >
                  <button
                    type="button"
                    className="flex min-w-0 flex-1 items-center gap-2 text-left"
                    disabled={option.disabled}
                    onClick={() => pickNativeModel(option.value, close)}
                  >
                    <CubeIcon className="h-3 w-3 flex-shrink-0" />
                    <span className="line-clamp-1">
                      {option.title}
                      {option.tag && (
                        <span className="agent-model-endpoint ml-1.5">
                          {option.tag}
                        </span>
                      )}
                    </span>
                    {isSelected && (
                      <CheckIcon className="h-3 w-3 flex-shrink-0" />
                    )}
                  </button>
                  <button
                    type="button"
                    className="agent-model-edit-btn"
                    aria-label={`${translate("model.edit")} ${option.title}`}
                    onClick={() =>
                      act({ type: "openEdit", targetId: option.value })
                    }
                  >
                    {translate("model.edit")}
                  </button>
                </div>
              );
            })
          )
        ) : externalModelItems.length === 0 ? (
          <div className="text-description-muted px-2 py-4 text-center text-sm">
            {translate("model.noExternalModels")}
          </div>
        ) : (
          externalModelItems.map((item, index) => {
            const showGroup =
              item.groupName &&
              item.groupName !== externalModelItems[index - 1]?.groupName;
            const isSelected = partitioned.model?.currentValue === item.value;
            return (
              <div key={`${item.groupName ?? ""}:${item.value}`}>
                {showGroup && (
                  <div className="agent-menu-heading">{item.groupName}</div>
                )}
                <div
                  className="agent-menu-item agent-model-row"
                  data-active={selector.editTargetId === item.value}
                >
                  <button
                    type="button"
                    className="flex min-w-0 flex-1 items-center gap-2 text-left"
                    title={item.description ?? undefined}
                    onClick={() => void pickExternalModel(item.value, close)}
                  >
                    <CubeIcon className="h-3 w-3 flex-shrink-0" />
                    <span className="line-clamp-1">{item.name}</span>
                    {isSelected && (
                      <CheckIcon className="h-3 w-3 flex-shrink-0" />
                    )}
                  </button>
                  <button
                    type="button"
                    className="agent-model-edit-btn"
                    aria-label={`${translate("model.edit")} ${item.name}`}
                    onClick={() =>
                      act({ type: "openEdit", targetId: item.value })
                    }
                  >
                    {translate("model.edit")}
                  </button>
                </div>
              </div>
            );
          })
        )}
      </div>

      {error && <div className="agent-selector-error">{error}</div>}
      {!error && acpNotice && (
        <div className="agent-selector-note">{acpNotice}</div>
      )}

      {!isNative &&
        (partitioned.context.length > 0 ||
          partitioned.effort.length > 0 ||
          editOptions.length > 0) && (
          <>
            <div className="agent-menu-sep" />
            <button
              type="button"
              className="agent-menu-item"
              onClick={() =>
                act({
                  type: "openEdit",
                  targetId: partitioned.model?.currentValue ?? kernelId,
                })
              }
            >
              {translate("model.options")}
            </button>
          </>
        )}

      {isNative && !isConfigLoading && (
        <>
          <div className="agent-menu-sep" />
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
  );

  const editLevel = (
    <div className="agent-selector-card agent-selector-edit-card">
      <div className="agent-selector-header">
        <button
          type="button"
          className="agent-selector-back"
          onClick={() => act({ type: "closeEdit" })}
        >
          <ChevronLeftIcon className="h-3 w-3" />
          {translate("model.back")}
        </button>
      </div>

      {partitioned.context.length > 0 && (
        <>
          <div className="agent-menu-heading">{translate("model.context")}</div>
          {partitioned.context.map((option) => (
            <ConfigOptionControl
              key={option.id}
              option={option}
              onChange={(value) => void changeConfigOption(option, value)}
            />
          ))}
          <div className="agent-menu-sep" />
        </>
      )}

      {partitioned.effort.length > 0 && (
        <>
          <div className="agent-menu-heading">{translate("model.effort")}</div>
          {partitioned.effort.map((option) => (
            <ConfigOptionControl
              key={option.id}
              option={
                isNative && option.type === "select"
                  ? {
                      ...option,
                      options: option.options.map((entry) =>
                        "group" in entry
                          ? entry
                          : {
                              ...entry,
                              name: translate(`effort.${entry.name}`),
                            },
                      ),
                    }
                  : option
              }
              onChange={(value) => void changeConfigOption(option, value)}
            />
          ))}
          <div className="agent-menu-sep" />
        </>
      )}

      {editOptions.length > 0 && (
        <>
          <div className="agent-menu-heading">{translate("model.options")}</div>
          {editOptions.map((option) =>
            option.type === "boolean" ? (
              <ConfigOptionControl
                key={option.id}
                option={option}
                prefsOnlyTag={
                  isNative ? translate("model.prefsOnlyTag") : undefined
                }
                onChange={(value) => void changeConfigOption(option, value)}
              />
            ) : (
              <div key={option.id}>
                <div className="agent-menu-heading">{option.name}</div>
                <ConfigOptionControl
                  option={option}
                  onChange={(value) => void changeConfigOption(option, value)}
                />
              </div>
            ),
          )}
        </>
      )}

      {isNative && (
        <div className="agent-selector-note">
          {translate("model.prefsOnly")}
        </div>
      )}
      {error && <div className="agent-selector-error">{error}</div>}
    </div>
  );

  // Self-controlled panel: HeadlessUI Popover closed when a level switch
  // replaced the focused panel content, so open/close is managed here.
  const [panelOpen, setPanelOpen] = useState(false);
  const [panelPos, setPanelPos] = useState<{
    left: number;
    top?: number;
    bottom?: number;
  } | null>(null);
  const wrapRef = useRef<HTMLDivElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);
  const close = () => setPanelOpen(false);
  useEffect(() => {
    if (!panelOpen) return;
    const onDown = (event: MouseEvent) => {
      const target = event.target as Node;
      if (
        !wrapRef.current?.contains(target) &&
        !panelRef.current?.contains(target)
      ) {
        close();
      }
    };
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") close();
    };
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [panelOpen]);

  return (
    <div className="relative flex" ref={wrapRef}>
      <button
        type="button"
        data-testid="model-select-button"
        ref={buttonRef}
        className="agent-pill agent-model-pill"
        style={{ borderRadius: 10 }}
        aria-haspopup="dialog"
        aria-expanded={panelOpen}
        onClick={() => {
          if (!panelOpen) {
            setError(null);
            act({ type: "open" });
            void refreshKernels();
            const rect = buttonRef.current?.getBoundingClientRect();
            if (rect) {
              // Portal + fixed positioning: the composer stacking context
              // otherwise paints over (and swallows clicks to) the panel.
              setPanelPos(
                historyEmpty
                  ? { left: rect.left, top: rect.bottom + 6 }
                  : {
                      left: rect.left,
                      bottom: window.innerHeight - rect.top + 6,
                    },
              );
            }
          }
          setPanelOpen(!panelOpen);
        }}
      >
        {!isNative && (
          <KernelIcon
            kernelId={kernelId}
            name={currentKernel?.name ?? acpAgentName}
          />
        )}
        <span className="agent-pill-label">
          {isNative
            ? modelSelectTitle(selectedModel) || translate("model.select")
            : externalModelName ||
              acpAgentName ||
              currentKernel?.name ||
              translate("model.select")}
        </span>
        {effortName && <span className="agent-model-effort">{effortName}</span>}
        <ChevronDownIcon
          className="hidden h-2 w-2 flex-shrink-0 min-[200px]:flex"
          aria-hidden="true"
        />
      </button>
      {panelOpen &&
        panelPos &&
        createPortal(
          <div
            ref={panelRef}
            className="agent-selector-wrap"
            style={{
              position: "fixed",
              left: panelPos.left,
              top: panelPos.top,
              bottom: panelPos.bottom,
              zIndex: 200000,
            }}
            role="dialog"
          >
            {level === "kernel" ? (
              kernelLevel
            ) : level === "edit" ? (
              <>
                {modelLevel(close)}
                {editLevel}
              </>
            ) : (
              modelLevel(close)
            )}
          </div>,
          document.body,
        )}
    </div>
  );
}

export default ModelSelect;
