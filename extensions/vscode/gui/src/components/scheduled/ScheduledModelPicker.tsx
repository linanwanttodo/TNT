import {
  CheckIcon,
  ChevronDownIcon,
  MagnifyingGlassIcon,
} from "@heroicons/react/24/outline";
import { modelSupportsReasoning } from "core/llm/autodetect";
import { useContext, useEffect, useMemo, useRef, useState } from "react";
import { IdeMessengerContext } from "../../context/IdeMessenger";
import { translate, useTranslation } from "../../i18n";
import { useAppSelector } from "../../redux/hooks";
import {
  AgentModelPrefs,
  getLocalStorage,
  setLocalStorage,
} from "../../util/localStorage";
import { KernelIcon } from "../icons/kernelIcons";
import {
  closeAcpSession,
  openAcpSession,
  setAcpConfigOption,
} from "../modelSelection/acpClient";
import {
  NATIVE_KERNEL,
  NATIVE_KERNEL_ID,
  type AcpConfigOption,
  type AcpKernelInfo,
} from "../modelSelection/acpTypes";
import {
  currentSelectOptionName,
  flattenSelectOptions,
  initialSelectorState,
  nativeConfigOptions,
  partitionConfigOptions,
  reduceSelector,
  type NativeModelOption,
  type SelectorState,
} from "../modelSelection/selectorState";

export interface ModelSelection {
  model?: string;
  kernelId?: string;
}

interface Props {
  value: ModelSelection;
  onChange: (next: ModelSelection) => void;
}

function endpointTag(apiBase?: string): string | undefined {
  if (!apiBase) return undefined;
  return apiBase
    .replace(/^https?:\/\//, "")
    .replace(/\/+$/, "")
    .toUpperCase();
}

function modelOption(model: any): NativeModelOption & { disabled?: boolean } {
  const title = model.title || model.name || model.model || "";
  return {
    value: title,
    title,
    tag: endpointTag(model.apiBase),
    disabled: !(model.hasApiKey ?? Boolean(model.apiKey)),
    contextLength: model.contextLength,
    supportsReasoning: modelSupportsReasoning(model),
  };
}

export function ScheduledModelPicker({ value, onChange }: Props) {
  const { t } = useTranslation();
  const ideMessenger = useContext(IdeMessengerContext);
  const config = useAppSelector((state) => state.config.config);
  const kernels = useAppSelector((state) => state.session.kernels);
  const kernelList = kernels.length > 0 ? kernels : [NATIVE_KERNEL];
  const selectedKernelId = value.kernelId ?? NATIVE_KERNEL_ID;
  const isNative = selectedKernelId === NATIVE_KERNEL_ID;

  const [open, setOpen] = useState(false);
  const [kernelId, setKernelId] = useState(selectedKernelId);
  const [selector, setSelector] = useState<SelectorState>(() =>
    initialSelectorState({ historyEmpty: true, kernelLocked: false }),
  );
  const [query, setQuery] = useState("");
  const [acpOptions, setAcpOptions] = useState<AcpConfigOption[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [prefs, setPrefs] = useState<Record<string, AgentModelPrefs>>(
    () => getLocalStorage("agentModelConfigs") ?? {},
  );
  const acpSessionIdRef = useRef<string | null>(null);
  const rootRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    setKernelId(selectedKernelId);
  }, [selectedKernelId]);

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") setOpen(false);
    };
    const onPointerDown = (event: MouseEvent) => {
      if (!rootRef.current?.contains(event.target as Node)) setOpen(false);
    };
    document.addEventListener("keydown", onKeyDown);
    document.addEventListener("mousedown", onPointerDown);
    return () => {
      document.removeEventListener("keydown", onKeyDown);
      document.removeEventListener("mousedown", onPointerDown);
    };
  }, [open]);

  useEffect(
    () => () => {
      if (acpSessionIdRef.current) {
        void closeAcpSession(ideMessenger, acpSessionIdRef.current);
      }
    },
    [ideMessenger],
  );

  const nativeOptions = useMemo(() => {
    const catalog = config.modelCatalog ?? [];
    const models =
      catalog.length > 0
        ? catalog.filter(
            (model) =>
              !model.roles ||
              model.roles.length === 0 ||
              model.roles.includes("chat"),
          )
        : Object.values(config.modelsByRole ?? {}).flat();
    const seen = new Set<string>();
    const options: (NativeModelOption & { disabled?: boolean })[] = [];
    for (const model of models) {
      const option = modelOption(model);
      if (!option.value || seen.has(option.value)) continue;
      seen.add(option.value);
      options.push(option);
    }
    return options.sort((a, b) => a.title.localeCompare(b.title));
  }, [config.modelCatalog, config.modelsByRole]);

  const activeKernel: AcpKernelInfo | undefined = kernelList.find(
    (kernel) => kernel.id === kernelId,
  );
  const activeIsNative = kernelId === NATIVE_KERNEL_ID;
  const editTargetId = selector.editTargetId;
  const editTargetOption =
    nativeOptions.find((option) => option.value === editTargetId) ??
    nativeOptions.find((option) => option.value === value.model) ??
    null;
  const editPrefs = editTargetOption
    ? (prefs[editTargetOption.title] ?? {})
    : {};

  const configOptions = useMemo(() => {
    if (!activeIsNative) return acpOptions;
    return nativeConfigOptions({
      models: nativeOptions,
      selectedTitle: value.model,
      panelModel: editTargetOption,
      prefs: editPrefs,
    });
  }, [
    activeIsNative,
    acpOptions,
    nativeOptions,
    value.model,
    editTargetOption,
    editPrefs,
  ]);
  const partitioned = useMemo(
    () => partitionConfigOptions(configOptions),
    [configOptions],
  );

  const loadExternal = async (targetKernelId: string) => {
    setLoading(true);
    setError(null);
    try {
      if (acpSessionIdRef.current) {
        await closeAcpSession(ideMessenger, acpSessionIdRef.current);
        acpSessionIdRef.current = null;
      }
      const sessionId = `scheduled-picker-${targetKernelId}`;
      const state = await openAcpSession(
        ideMessenger,
        sessionId,
        targetKernelId,
      );
      acpSessionIdRef.current = sessionId;
      setAcpOptions(state.configOptions ?? []);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
      setAcpOptions([]);
    } finally {
      setLoading(false);
    }
  };

  const pickKernel = async (kernel: AcpKernelInfo) => {
    setKernelId(kernel.id);
    setError(null);
    setSelector((state) =>
      reduceSelector(
        state,
        { type: "selectKernel" },
        { historyEmpty: true, kernelLocked: false },
      ),
    );
    if (kernel.id !== NATIVE_KERNEL_ID) {
      await loadExternal(kernel.id);
    } else {
      setAcpOptions([]);
    }
  };

  const updatePrefs = (modelTitle: string, patch: Partial<AgentModelPrefs>) => {
    const all = {
      ...prefs,
      [modelTitle]: { ...(prefs[modelTitle] ?? {}), ...patch },
    };
    setPrefs(all);
    setLocalStorage("agentModelConfigs", all);
  };

  const selectNativeModel = (option: NativeModelOption) => {
    onChange({ model: option.value || undefined, kernelId: NATIVE_KERNEL_ID });
    setSelector((state) =>
      reduceSelector(
        state,
        { type: "openEdit", targetId: option.value },
        { historyEmpty: true, kernelLocked: false },
      ),
    );
  };

  const selectExternalModel = async (optionValue: string) => {
    if (partitioned.model && optionValue !== partitioned.model.currentValue) {
      try {
        const { configOptions: fresh } = await setAcpConfigOption(
          ideMessenger,
          acpSessionIdRef.current ?? `scheduled-picker-${kernelId}`,
          partitioned.model.id,
          optionValue,
        );
        setAcpOptions(fresh);
      } catch (e) {
        setError(e instanceof Error ? e.message : String(e));
        return;
      }
    }
    const label =
      flattenSelectOptions(partitioned.model!).find(
        (item) => item.value === optionValue,
      )?.name ?? optionValue;
    onChange({ model: label, kernelId });
    setSelector((state) =>
      reduceSelector(
        state,
        { type: "openEdit", targetId: optionValue },
        { historyEmpty: true, kernelLocked: false },
      ),
    );
  };

  const changeConfigOption = async (
    option: AcpConfigOption,
    next: string | boolean,
  ) => {
    if (activeIsNative) {
      if (editTargetOption && option.id === "context") {
        updatePrefs(editTargetOption.title, { context: String(next) });
      } else if (editTargetOption && option.id === "effort") {
        updatePrefs(editTargetOption.title, { effort: String(next) });
      }
      return;
    }
    if (!acpSessionIdRef.current) return;
    try {
      const { configOptions: fresh } = await setAcpConfigOption(
        ideMessenger,
        acpSessionIdRef.current,
        option.id,
        next,
      );
      setAcpOptions(fresh);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    }
  };

  const back = () =>
    setSelector((state) =>
      reduceSelector(
        state,
        { type: "back" },
        { historyEmpty: true, kernelLocked: false },
      ),
    );

  const closeEdit = () =>
    setSelector((state) =>
      reduceSelector(
        state,
        { type: "closeEdit" },
        { historyEmpty: true, kernelLocked: false },
      ),
    );

  const modelLabel = value.model || t("scheduled.modelDefault");
  const contextName = currentSelectOptionName(
    partitioned.context.find(
      (option): option is Extract<AcpConfigOption, { type: "select" }> =>
        option.type === "select",
    ) ?? null,
  );

  const filteredNative = nativeOptions.filter((option) =>
    `${option.title} ${option.value} ${option.tag ?? ""}`
      .toLowerCase()
      .includes(query.trim().toLowerCase()),
  );

  return (
    <div className="relative" ref={rootRef}>
      <button
        type="button"
        data-testid="scheduled-model-button"
        className="agent-pill agent-select-pill"
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-label={t("scheduled.model")}
        onClick={() => {
          setOpen((prev) => !prev);
          setError(null);
          setSelector(
            initialSelectorState({ historyEmpty: true, kernelLocked: false }),
          );
          if (
            (value.kernelId ?? NATIVE_KERNEL_ID) !== NATIVE_KERNEL_ID &&
            acpOptions.length === 0
          ) {
            void loadExternal(value.kernelId!);
          }
        }}
      >
        <span className="agent-pill-label">{modelLabel}</span>
        {contextName && (
          <span className="agent-model-effort">{contextName}</span>
        )}
        <ChevronDownIcon className="h-2 w-2 flex-shrink-0" aria-hidden="true" />
      </button>
      {open && (
        <div
          role="dialog"
          aria-label={t("scheduled.model")}
          style={{
            position: "absolute",
            left: 0,
            top: "calc(100% + 6px)",
            zIndex: 1000,
            width: 560,
            maxWidth: "90vw",
          }}
          className="agent-selector-wrap"
        >
          <div className="agent-selector-panel">
            <div
              className="agent-selector-rail"
              role="group"
              aria-label={translate("model.acpBackend")}
            >
              {kernelList.map((kernel) => {
                const unavailable = !kernel.installed || !kernel.enabled;
                return (
                  <button
                    key={kernel.id}
                    type="button"
                    className="agent-rail-item"
                    data-active={kernel.id === kernelId}
                    aria-label={kernel.name}
                    title={
                      unavailable
                        ? (kernel.installHint ??
                          translate(
                            kernel.installed
                              ? "model.kernelDisabled"
                              : "model.kernelNotInstalled",
                          ))
                        : kernel.name
                    }
                    disabled={unavailable || loading}
                    onClick={() => void pickKernel(kernel)}
                  >
                    <KernelIcon
                      kernelId={kernel.id}
                      name={kernel.name}
                      command={kernel.command}
                      args={kernel.args}
                      size={22}
                    />
                  </button>
                );
              })}
            </div>
            <div className="agent-selector-main" style={{ flex: "1 1 auto" }}>
              <div className="agent-selector-header">
                <span className="agent-selector-kernel">
                  <span className="agent-selector-kernel-name">
                    {activeKernel?.name ?? kernelId}
                  </span>
                </span>
                {selector.level !== "kernel" &&
                  kernelId !== NATIVE_KERNEL_ID && (
                    <button
                      type="button"
                      className="agent-menu-item"
                      onClick={back}
                    >
                      {t("scheduled.back")}
                    </button>
                  )}
              </div>
              {selector.level === "kernel" && (
                <div className="agent-selector-note">
                  {t("scheduled.chooseBackend")}
                </div>
              )}
              {selector.level === "model" && (
                <>
                  <div className="agent-search-row">
                    <MagnifyingGlassIcon
                      className="agent-search-icon"
                      aria-hidden="true"
                    />
                    <input
                      aria-label={translate("model.search")}
                      placeholder={translate("model.search")}
                      autoFocus
                      value={query}
                      onChange={(event) => setQuery(event.target.value)}
                    />
                  </div>
                  {loading && (
                    <div className="agent-selector-loading">
                      {t("scheduled.loadingModels")}
                    </div>
                  )}
                  {error && <div className="agent-selector-error">{error}</div>}
                  {!loading && !error && activeIsNative && (
                    <div className="agent-model-scroll no-scrollbar">
                      <button
                        type="button"
                        className="agent-model-button"
                        data-active={!value.model}
                        onClick={() =>
                          selectNativeModel({ value: "", title: "" })
                        }
                      >
                        <span>{t("scheduled.modelDefault")}</span>
                        {!value.model && (
                          <CheckIcon className="h-3 w-3 flex-shrink-0" />
                        )}
                      </button>
                      {filteredNative.length === 0 && (
                        <div className="agent-selector-empty">
                          <div className="agent-selector-empty-hint">
                            {t("scheduled.modelEmpty")}
                          </div>
                        </div>
                      )}
                      {filteredNative.map((option) => (
                        <button
                          key={option.value}
                          type="button"
                          className="agent-model-button"
                          aria-label={option.title}
                          data-active={option.value === value.model}
                          disabled={option.disabled}
                          onClick={() => selectNativeModel(option)}
                        >
                          <span className="line-clamp-1">{option.title}</span>
                          {option.tag && (
                            <span className="agent-selector-note">
                              {option.tag}
                            </span>
                          )}
                          {option.value === value.model && (
                            <CheckIcon className="h-3 w-3 flex-shrink-0" />
                          )}
                        </button>
                      ))}
                    </div>
                  )}
                  {!loading && !error && !activeIsNative && (
                    <div className="agent-model-scroll no-scrollbar">
                      {partitioned.model
                        ? flattenSelectOptions(partitioned.model).map(
                            (item) => (
                              <button
                                key={`${item.groupName ?? ""}:${item.value}`}
                                type="button"
                                className="agent-model-button"
                                aria-label={item.name}
                                data-active={
                                  item.value === partitioned.model?.currentValue
                                }
                                onClick={() =>
                                  void selectExternalModel(item.value)
                                }
                              >
                                <span className="line-clamp-1">
                                  {item.name}
                                </span>
                                {item.value ===
                                  partitioned.model?.currentValue && (
                                  <CheckIcon className="h-3 w-3 flex-shrink-0" />
                                )}
                              </button>
                            ),
                          )
                        : null}
                    </div>
                  )}
                </>
              )}
              {selector.level === "edit" && (
                <div className="agent-model-scroll no-scrollbar">
                  <div className="agent-selector-header">
                    <span className="agent-selector-kernel">
                      {editTargetOption?.title ??
                        value.model ??
                        partitioned.model?.currentValue ??
                        ""}
                    </span>
                    <button
                      type="button"
                      className="agent-menu-item"
                      onClick={closeEdit}
                    >
                      {t("scheduled.back")}
                    </button>
                  </div>
                  {partitioned.context.length === 0 &&
                    partitioned.effort.length === 0 && (
                      <div className="agent-selector-note">
                        {t("scheduled.noModelOptions")}
                      </div>
                    )}
                  {partitioned.context.map((option) =>
                    option.type === "select" ? (
                      <div key={option.id}>
                        <div className="agent-menu-heading">
                          {t("scheduled.contextWindow")}
                        </div>
                        {flattenSelectOptions(option).map((item) => (
                          <button
                            key={item.value}
                            type="button"
                            className="agent-model-button"
                            data-active={option.currentValue === item.value}
                            onClick={() =>
                              void changeConfigOption(option, item.value)
                            }
                          >
                            <span>{item.name}</span>
                            {option.currentValue === item.value && (
                              <CheckIcon className="h-3 w-3 flex-shrink-0" />
                            )}
                          </button>
                        ))}
                      </div>
                    ) : null,
                  )}
                  {partitioned.effort.map((option) =>
                    option.type === "select" ? (
                      <div key={option.id}>
                        <div className="agent-menu-heading">
                          {t("scheduled.reasoning")}
                        </div>
                        {flattenSelectOptions(option).map((item) => (
                          <button
                            key={item.value}
                            type="button"
                            className="agent-model-button"
                            data-active={option.currentValue === item.value}
                            onClick={() =>
                              void changeConfigOption(option, item.value)
                            }
                          >
                            <span>
                              {activeIsNative
                                ? translate(
                                    `effort.${item.name}` as Parameters<
                                      typeof translate
                                    >[0],
                                  )
                                : item.name}
                            </span>
                            {option.currentValue === item.value && (
                              <CheckIcon className="h-3 w-3 flex-shrink-0" />
                            )}
                          </button>
                        ))}
                      </div>
                    ) : null,
                  )}
                </div>
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
