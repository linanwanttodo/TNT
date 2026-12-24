import {
  ArrowPathIcon,
  CheckIcon,
  ChevronDownIcon,
  ChevronLeftIcon,
  CubeIcon,
  MagnifyingGlassIcon,
  PlusIcon,
  StarIcon,
} from "@heroicons/react/24/outline";
import { useContext, useEffect, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { modelPricePerMTok } from "core/util/calculateRequestCost";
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
  favoriteKey,
  favoritesFirst,
  flattenSelectOptions,
  formatModelPrice,
  formatUsdPerMTok,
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

/** Discrete reasoning-depth slider: dragging previews, release commits. */
function ReasoningSlider({
  label,
  items,
  value,
  onChange,
}: {
  label: string;
  items: Array<{ value: string; name: string }>;
  value: string;
  onChange: (value: string) => void;
}) {
  const currentIndex = Math.max(
    0,
    items.findIndex((item) => item.value === value),
  );
  const [pending, setPending] = useState(currentIndex);
  useEffect(() => {
    setPending(currentIndex);
  }, [currentIndex]);
  const commit = (index: number) => {
    const item = items[index];
    if (item && item.value !== value) {
      onChange(item.value);
    }
  };
  if (items.length === 0) {
    return null;
  }
  if (items.length === 1) {
    return (
      <div className="agent-reasoning-row">
        <span>{label}</span>
        <span className="agent-reasoning-value">{items[0].name}</span>
      </div>
    );
  }
  return (
    <div className="agent-reasoning">
      <div className="agent-reasoning-row">
        <span>{label}</span>
        <span className="agent-reasoning-value">{items[pending]?.name}</span>
      </div>
      <input
        type="range"
        className="agent-reasoning-slider"
        min={0}
        max={items.length - 1}
        step={1}
        value={pending}
        aria-label={label}
        aria-valuetext={items[pending]?.name}
        onChange={(event) => setPending(Number(event.target.value))}
        onMouseUp={(event) => commit(Number(event.currentTarget.value))}
        onTouchEnd={(event) => commit(Number(event.currentTarget.value))}
        onKeyUp={(event) => commit(Number(event.currentTarget.value))}
        onBlur={(event) => commit(Number(event.currentTarget.value))}
      />
      <div className="agent-reasoning-ticks" aria-hidden="true">
        {items.map((item, index) => (
          <span
            key={item.value}
            data-active={index === pending}
            data-edge={
              index === 0
                ? "start"
                : index === items.length - 1
                  ? "end"
                  : undefined
            }
          >
            {item.name}
          </span>
        ))}
      </div>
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
  const [favorites, setFavorites] = useState<string[]>(
    () => getLocalStorage("favoriteModels") ?? [],
  );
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
      price:
        model.provider && model.model
          ? modelPricePerMTok(model.provider, model.model)
          : undefined,
    }));
    const ordered = favoritesFirst(
      [...mapped].sort((a, b) => a.title.localeCompare(b.title)),
      favorites,
      (option) => favoriteKey(NATIVE_KERNEL_ID, option.value),
    );
    return [
      ...ordered.filter((option) => !option.disabled),
      ...ordered.filter((option) => option.disabled),
    ];
  }, [allModels, favorites]);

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
  ): Promise<boolean> => {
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
      return true;
    }
    try {
      const { configOptions: fresh } = await setAcpConfigOption(
        ideMessenger,
        sessionId,
        option.id,
        value,
      );
      dispatch(setAcpConfigOptions(fresh));
      return true;
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      return false;
    }
  };

  const toggleFavorite = (key: string) => {
    setFavorites((previous) => {
      const next = previous.includes(key)
        ? previous.filter((entry) => entry !== key)
        : [...previous, key];
      setLocalStorage("favoriteModels", next);
      return next;
    });
  };

  const pickNativeModel = (value: string) => {
    if (value !== selectedModel?.title) {
      void dispatch(
        updateSelectedModelByRole({
          selectedProfile,
          role: isInEdit ? "edit" : "chat",
          modelTitle: value,
        }),
      );
    }
    act({ type: "openEdit", targetId: value });
  };

  const pickExternalModel = async (value: string) => {
    if (partitioned.model && value !== partitioned.model.currentValue) {
      const ok = await changeConfigOption(partitioned.model, value);
      if (!ok) {
        return;
      }
    }
    act({ type: "openEdit", targetId: value });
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
  const externalModelItems = favoritesFirst(
    partitioned.model
      ? flattenSelectOptions(partitioned.model).filter((item) =>
          item.name.toLowerCase().includes(modelQuery.toLowerCase()),
        )
      : [],
    favorites,
    (item) => favoriteKey(kernelId, item.value),
  );

  const kernelLevel = (
    <div className="agent-selector-card">
      <div className="agent-selector-header">
        <span>{translate("model.acpBackend")}</span>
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

  const modelLevel = () => (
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
          aria-label={translate("model.search")}
          autoFocus
          value={modelQuery}
          onChange={(e) => setModelQuery(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown" || e.key === "ArrowUp") {
              e.preventDefault();
              const items = panelRef.current?.querySelectorAll<HTMLElement>(
                ".agent-model-row button:not([disabled])",
              );
              if (items && items.length > 0) {
                items[e.key === "ArrowDown" ? 0 : items.length - 1].focus();
              }
              return;
            }
            if (e.key !== "Escape") {
              e.stopPropagation();
            }
          }}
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
                    onClick={() => pickNativeModel(option.value)}
                  >
                    <CubeIcon className="h-3 w-3 flex-shrink-0" />
                    {favorites.includes(
                      favoriteKey(NATIVE_KERNEL_ID, option.value),
                    ) && (
                      <StarIcon
                        className="agent-favorite-star h-3 w-3 flex-shrink-0"
                        fill="currentColor"
                        aria-hidden="true"
                      />
                    )}
                    <span className="line-clamp-1">
                      {option.title}
                      {option.tag && (
                        <span className="agent-model-endpoint ml-1.5">
                          {option.tag}
                        </span>
                      )}
                    </span>
                    {option.price && (
                      <span
                        className="agent-model-price"
                        title={translate("model.priceHint")}
                      >
                        {formatModelPrice(option.price)}
                      </span>
                    )}
                    {isSelected && (
                      <CheckIcon className="h-3 w-3 flex-shrink-0" />
                    )}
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
                    onClick={() => void pickExternalModel(item.value)}
                  >
                    <CubeIcon className="h-3 w-3 flex-shrink-0" />
                    {favorites.includes(favoriteKey(kernelId, item.value)) && (
                      <StarIcon
                        className="agent-favorite-star h-3 w-3 flex-shrink-0"
                        fill="currentColor"
                        aria-hidden="true"
                      />
                    )}
                    <span className="line-clamp-1">{item.name}</span>
                    {isSelected && (
                      <CheckIcon className="h-3 w-3 flex-shrink-0" />
                    )}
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

  const effortOption =
    partitioned.effort.find(
      (option): option is Extract<AcpConfigOption, { type: "select" }> =>
        option.type === "select",
    ) ?? null;
  const effortItems = effortOption
    ? flattenSelectOptions(effortOption).map((item) => ({
        value: item.value,
        name: isNative ? translate(`effort.${item.name}`) : item.name,
      }))
    : [];
  const extraEffortOptions = partitioned.effort.filter(
    (option) => option !== effortOption,
  );
  const fastOption = editOptions.find(
    (option) => option.type === "boolean" && option.id === "fast",
  );
  const remainingOptions = editOptions.filter(
    (option) => option !== fastOption,
  );
  const editTargetValue =
    selector.editTargetId ??
    (isNative ? selectedModel?.title : partitioned.model?.currentValue);
  const editFavoriteKey = editTargetValue
    ? favoriteKey(kernelId, editTargetValue)
    : undefined;
  const editFavorite = editFavoriteKey
    ? favorites.includes(editFavoriteKey)
    : false;
  const editPrice = isNative ? editTargetOption?.price : undefined;
  const editModelName = isNative
    ? (editTargetOption?.title ?? editTargetValue ?? "")
    : ((partitioned.model
        ? flattenSelectOptions(partitioned.model).find(
            (item) => item.value === editTargetValue,
          )?.name
        : undefined) ??
      editTargetValue ??
      "");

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
        <span className="agent-selector-title line-clamp-1">
          {editModelName}
        </span>
      </div>

      {editFavoriteKey && (
        <button
          type="button"
          className="agent-favorite-btn"
          aria-pressed={editFavorite}
          aria-label={
            editFavorite
              ? translate("model.removeFavorite")
              : translate("model.addFavorite")
          }
          onClick={() => toggleFavorite(editFavoriteKey)}
        >
          <StarIcon
            className="h-3.5 w-3.5 flex-shrink-0"
            fill={editFavorite ? "currentColor" : "none"}
            aria-hidden="true"
          />
          <span>
            {editFavorite
              ? translate("model.removeFavorite")
              : translate("model.addFavorite")}
          </span>
        </button>
      )}

      {editPrice && (
        <>
          <div className="agent-menu-heading">{translate("model.price")}</div>
          <div className="agent-price-row">
            <span>{translate("model.priceInput")}</span>
            <span className="tabular-nums">
              {formatUsdPerMTok(editPrice.input)}
            </span>
          </div>
          <div className="agent-price-row">
            <span>{translate("model.priceOutput")}</span>
            <span className="tabular-nums">
              {formatUsdPerMTok(editPrice.output)}
            </span>
          </div>
          <div className="agent-menu-sep" />
        </>
      )}

      {partitioned.context.length > 0 && (
        <>
          <div className="agent-menu-heading">
            {translate("model.contextWindow")}
          </div>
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

      {effortOption && (
        <>
          <div className="agent-menu-heading">
            {translate("model.reasoning")}
          </div>
          <ReasoningSlider
            label={translate("model.reasoning")}
            items={effortItems}
            value={effortOption.currentValue}
            onChange={(value) => void changeConfigOption(effortOption, value)}
          />
          <div className="agent-menu-sep" />
        </>
      )}

      {extraEffortOptions.length > 0 && (
        <>
          {extraEffortOptions.map((option) => (
            <ConfigOptionControl
              key={option.id}
              option={option}
              onChange={(value) => void changeConfigOption(option, value)}
            />
          ))}
          <div className="agent-menu-sep" />
        </>
      )}

      {fastOption && fastOption.type === "boolean" && (
        <>
          <div className="agent-menu-heading">{translate("model.speed")}</div>
          <ConfigOptionControl
            option={fastOption}
            prefsOnlyTag={
              isNative ? translate("model.prefsOnlyTag") : undefined
            }
            onChange={(value) => void changeConfigOption(fastOption, value)}
          />
          <div className="agent-menu-sep" />
        </>
      )}

      {remainingOptions.length > 0 && (
        <>
          <div className="agent-menu-heading">{translate("model.options")}</div>
          {remainingOptions.map((option) =>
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
      if (event.key !== "Escape") return;
      event.preventDefault();
      const normalized = normalizeSelectorState(selector, selectorCtx);
      if (
        normalized.level === "edit" ||
        (normalized.level === "model" && kernelLevelAvailable(selectorCtx))
      ) {
        setSelector((state) =>
          reduceSelector(
            normalizeSelectorState(state, selectorCtx),
            { type: "back" },
            selectorCtx,
          ),
        );
        return;
      }
      close();
    };
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [panelOpen, selector, historyEmpty, kernelLocked]);

  const onPanelKeyDown = (event: React.KeyboardEvent) => {
    if (event.key !== "ArrowDown" && event.key !== "ArrowUp") {
      return;
    }
    const items = Array.from(
      panelRef.current?.querySelectorAll<HTMLElement>(
        ".agent-menu-item:not([disabled])",
      ) ?? [],
    );
    if (items.length === 0) {
      return;
    }
    const active = document.activeElement as HTMLElement | null;
    const index = active ? items.indexOf(active) : -1;
    const next =
      event.key === "ArrowDown"
        ? items[Math.min(items.length - 1, index + 1)]
        : items[Math.max(0, index === -1 ? items.length - 1 : index - 1)];
    if (next) {
      event.preventDefault();
      next.focus();
    }
  };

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
        onKeyDown={(event) => {
          if (event.key === "ArrowDown" && panelOpen) {
            event.preventDefault();
            panelRef.current
              ?.querySelector<HTMLElement>(".agent-menu-item:not([disabled])")
              ?.focus();
          }
        }}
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
            aria-label={translate("model.select")}
            onKeyDown={onPanelKeyDown}
          >
            {level === "kernel" ? (
              kernelLevel
            ) : level === "edit" ? (
              <>
                {modelLevel()}
                {editLevel}
              </>
            ) : (
              modelLevel()
            )}
          </div>,
          document.body,
        )}
    </div>
  );
}

export default ModelSelect;
