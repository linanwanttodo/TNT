import { ModelRole } from "@tnt/config-yaml";
import {
  MagnifyingGlassIcon,
  PlusIcon,
  TrashIcon,
} from "@heroicons/react/24/outline";
import { ModelDescription } from "core";
import { useContext, useMemo, useState } from "react";
import Shortcut from "../../../components/gui/Shortcut";
import { useEditModel } from "../../../hooks/useEditBlock";
import { useAuth } from "../../../context/Auth";
import { IdeMessengerContext } from "../../../context/IdeMessenger";
import { AddModelInlineForm } from "./AddModelInlineForm";
import { useTranslation } from "../../../i18n";
import { useAppDispatch, useAppSelector } from "../../../redux/hooks";
import { updateConfig } from "../../../redux/slices/configSlice";
import { updateSelectedModelByRole } from "../../../redux/thunks/updateSelectedModelByRole";
import { getMetaKeyLabel, isJetBrains } from "../../../util";
import { useSettingsMirror } from "../../../util/settingsMirror";
import { AdvisorSettingsBlock } from "../components/AdvisorSettingsBlock";
import { FimSettingsBlock } from "../components/FimSettingsBlock";
import { ModelRoleRow } from "../components/ModelRoleRow";
import { SettingsSwitch } from "../components/SettingsControls";

const INITIAL_VISIBLE_MODELS = 6;

const MODEL_DOCS_URLS = {
  chat: {
    learnMore: "",
    setup: "",
  },
  autocomplete: {
    learnMore: "",
    setup: "",
  },
  edit: {
    learnMore: "",
    setup: "",
  },
} as const;

export function ModelsSection() {
  const { t } = useTranslation();
  const { selectedProfile } = useAuth();
  const dispatch = useAppDispatch();
  const ideMessenger = useContext(IdeMessengerContext);

  const config = useAppSelector((state) => state.config.config);
  const jetbrains = isJetBrains();
  const [query, setQuery] = useState("");
  const [showAddForm, setShowAddForm] = useState(false);
  const [showAllModels, setShowAllModels] = useState(false);
  const settingsMirror = useSettingsMirror();

  function handleRoleUpdate(role: ModelRole, model: ModelDescription | null) {
    void dispatch(
      updateSelectedModelByRole({
        role,
        selectedProfile,
        modelTitle: model?.title ?? null,
      }),
    );
  }

  const handleConfigureModel = useEditModel();

  function handleDeleteModel(model: ModelDescription) {
    const roles = [
      "chat",
      "edit",
      "apply",
      "summarize",
      "autocomplete",
      "commitMessage",
      "advisor",
    ] as const;
    const modelsByRole = { ...config.modelsByRole };
    const selectedModelByRole = { ...config.selectedModelByRole };
    for (const role of roles) {
      modelsByRole[role] = (modelsByRole[role] ?? []).filter(
        (m) => m.title !== model.title,
      );
      if (selectedModelByRole[role]?.title === model.title) {
        selectedModelByRole[role] = modelsByRole[role][0] ?? null;
      }
    }
    dispatch(updateConfig({ ...config, modelsByRole, selectedModelByRole }));
    if (model.sourceFile === "settings.json") {
      // Settings models live in settings.json, not the config file:
      // remove the entry (and its stored secret) through the host.
      void ideMessenger.request("settings/deleteModel", {
        modelName: model.title,
      });
    } else {
      ideMessenger.post("config/deleteModel", { title: model.title });
    }
  }

  function handleAddModel() {
    // Inline form in the settings page (no translucent dialog).
    setShowAddForm(true);
  }

  const allModels = useMemo(() => {
    const byTitle = new Map<string, ModelDescription>();
    for (const list of Object.values(config.modelsByRole ?? {})) {
      for (const model of list ?? []) {
        byTitle.set(model.title, model);
      }
    }
    return [...byTitle.values()].sort((a, b) => a.title.localeCompare(b.title));
  }, [config.modelsByRole]);

  const filteredModels = allModels.filter((model) =>
    `${model.title} ${model.model} ${model.provider}`
      .toLowerCase()
      .includes(query.trim().toLowerCase()),
  );
  const visibleModels =
    showAllModels || query.trim()
      ? filteredModels
      : filteredModels.slice(0, INITIAL_VISIBLE_MODELS);
  const hiddenModelCount = filteredModels.length - visibleModels.length;

  // Models saved through the inline form live in unified settings
  // (settings.models) and merge into the runtime table, so they appear
  // in allModels once config reloads. Until that reload lands, show the
  // mirror entries here too (de-duplicated by title) so a just-added
  // model is visible immediately.
  const settingsModels = (
    Array.isArray(settingsMirror.settings.models)
      ? (settingsMirror.settings.models as {
          name: string;
          provider?: string;
          model?: string;
        }[])
      : []
  ).filter(
    (entry) =>
      entry &&
      typeof entry.name === "string" &&
      !allModels.some((model) => model.title === entry.name) &&
      `${entry.name} ${entry.model ?? ""} ${entry.provider ?? ""}`
        .toLowerCase()
        .includes(query.trim().toLowerCase()),
  );
  const existingModelNames = [
    ...allModels.map((model) => model.title),
    ...(Array.isArray(settingsMirror.settings.models)
      ? (settingsMirror.settings.models as { name?: unknown }[])
      : []
    )
      .map((entry) => entry?.name)
      .filter((name): name is string => typeof name === "string"),
  ];

  const selectedChatModel = config.selectedModelByRole.chat ?? undefined;

  // FIM 模型候选：autocomplete 角色候选优先，其余已配置模型在后。
  const fimModelTitles = useMemo(() => {
    const titles: string[] = [];
    for (const model of [
      ...(config.modelsByRole.autocomplete ?? []),
      ...allModels,
    ]) {
      if (!titles.includes(model.title)) {
        titles.push(model.title);
      }
    }
    return titles;
  }, [config.modelsByRole.autocomplete, allModels]);

  return (
    <div className="agent-settings-page">
      <h1 className="agent-settings-page-title">{t("models.title")}</h1>
      <p className="agent-settings-subtitle">{t("models.subtitle")}</p>

      <div className="agent-models-toolbar">
        <label className="agent-settings-search agent-models-search">
          <MagnifyingGlassIcon className="h-3.5 w-3.5" />
          <input
            placeholder={t("models.searchAdd")}
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "Enter" && query.trim()) {
                event.preventDefault();
                handleAddModel();
              }
            }}
          />
        </label>
        <button
          type="button"
          className="agent-models-add"
          title={t("models.addModel")}
          aria-label={t("models.addModel")}
          onClick={handleAddModel}
        >
          <PlusIcon className="h-3.5 w-3.5" aria-hidden="true" />
          <span>{t("models.addModel")}</span>
        </button>
      </div>

      {showAddForm && (
        <AddModelInlineForm
          existingNames={existingModelNames}
          onCancel={() => setShowAddForm(false)}
          onDone={() => {
            setShowAddForm(false);
            setQuery("");
          }}
        />
      )}

      <div className="agent-settings-group agent-models-list">
        {filteredModels.length === 0 && settingsModels.length === 0 ? (
          <div className="agent-settings-row">
            <div className="agent-settings-text">
              <span className="agent-settings-desc">
                {t("models.noModels")}
              </span>
            </div>
          </div>
        ) : (
          visibleModels.map((model) => {
            const selected = selectedChatModel?.title === model.title;
            return (
              <div key={model.title} className="agent-settings-row">
                <div className="agent-settings-text">
                  <span className="agent-settings-title">
                    {model.title}
                    {selected && (
                      <span className="agent-model-current">
                        {t("models.current")}
                      </span>
                    )}
                  </span>
                  <span className="agent-settings-desc">
                    {model.provider} · {model.model}
                  </span>
                </div>
                <div className="agent-settings-control gap-1">
                  <button
                    type="button"
                    className="agent-settings-icon-btn"
                    title={t("models.delete")}
                    aria-label={t("models.delete")}
                    onClick={() => handleDeleteModel(model)}
                  >
                    <TrashIcon className="h-3.5 w-3.5" />
                  </button>
                  <SettingsSwitch
                    checked={selected}
                    label={model.title}
                    onChange={() => handleRoleUpdate("chat", model)}
                  />
                </div>
              </div>
            );
          })
        )}
        {hiddenModelCount > 0 && (
          <button
            type="button"
            className="agent-models-more"
            onClick={() => setShowAllModels(true)}
          >
            {t("models.showMore", { count: hiddenModelCount })}
          </button>
        )}
        {showAllModels && filteredModels.length > INITIAL_VISIBLE_MODELS && (
          <button
            type="button"
            className="agent-models-more"
            onClick={() => setShowAllModels(false)}
          >
            {t("models.showLess")}
          </button>
        )}
        {settingsModels.map((entry) => (
          <div key={`settings-${entry.name}`} className="agent-settings-row">
            <div className="agent-settings-text">
              <span className="agent-settings-title">{entry.name}</span>
              <span className="agent-settings-desc">
                {entry.provider ?? ""} · {entry.model ?? ""} · settings
              </span>
              <span className="agent-settings-desc">
                {t("models.settingsOnlyNote")}
              </span>
            </div>
          </div>
        ))}
      </div>

      <h2 className="agent-settings-heading">{t("models.roles")}</h2>
      <div className="agent-settings-group">
        <ModelRoleRow
          role="chat"
          displayName={t("models.chat")}
          shortcut={
            <span className="text-2xs text-description-muted">
              (<Shortcut>{`cmd ${jetbrains ? "J" : "L"}`}</Shortcut>)
            </span>
          }
          description={
            <span>
              {t("models.desc.chat")} (
              <a
                href={MODEL_DOCS_URLS.chat.learnMore}
                target="_blank"
                rel="noopener noreferrer"
                className="text-inherit underline hover:brightness-125"
              >
                {t("models.learnMore")}
              </a>
              )
            </span>
          }
          models={config.modelsByRole.chat}
          selectedModel={config.selectedModelByRole.chat ?? undefined}
          onSelect={(model) => handleRoleUpdate("chat", model)}
          onConfigure={handleConfigureModel}
          setupURL={MODEL_DOCS_URLS.chat.setup}
        />

        <ModelRoleRow
          role="autocomplete"
          displayName={t("models.autocomplete")}
          description={
            <span>
              {t("models.desc.autocomplete")} (
              <a
                href={MODEL_DOCS_URLS.autocomplete.learnMore}
                target="_blank"
                rel="noopener noreferrer"
                className="text-inherit underline hover:brightness-125"
              >
                {t("models.learnMore")}
              </a>
              )
            </span>
          }
          models={config.modelsByRole.autocomplete}
          selectedModel={config.selectedModelByRole.autocomplete ?? undefined}
          onSelect={(model) => handleRoleUpdate("autocomplete", model)}
          onConfigure={handleConfigureModel}
          setupURL={MODEL_DOCS_URLS.autocomplete.setup}
        />

        {/* Jetbrains has a model selector inline */}
        {!jetbrains && (
          <ModelRoleRow
            role="edit"
            displayName={t("models.edit")}
            shortcut={
              <span className="text-2xs text-description-muted">
                (<Shortcut>cmd I</Shortcut>)
              </span>
            }
            description={
              <span>
                {t("models.desc.edit")} (
                <a
                  href={MODEL_DOCS_URLS.edit.learnMore}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="text-inherit underline hover:brightness-125"
                >
                  {t("models.learnMore")}
                </a>
                )
              </span>
            }
            models={config.modelsByRole.edit}
            selectedModel={config.selectedModelByRole.edit ?? undefined}
            onSelect={(model) => handleRoleUpdate("edit", model)}
            onConfigure={handleConfigureModel}
            setupURL={MODEL_DOCS_URLS.edit.setup}
          />
        )}
      </div>

      <h2 className="agent-settings-heading">{t("models.advisor.heading")}</h2>
      <AdvisorSettingsBlock modelTitles={allModels.map((m) => m.title)} />

      <FimSettingsBlock
        modelTitles={fimModelTitles}
        selectedAutocompleteTitle={
          config.selectedModelByRole.autocomplete?.title
        }
      />

      <h2 className="agent-settings-heading">{t("models.additionalRoles")}</h2>
      <div className="agent-settings-group">
        <ModelRoleRow
          role="apply"
          displayName={t("models.apply")}
          description={t("models.desc.apply")}
          models={config.modelsByRole.apply}
          selectedModel={config.selectedModelByRole.apply ?? undefined}
          onSelect={(model) => handleRoleUpdate("apply", model)}
          onConfigure={handleConfigureModel}
          setupURL=""
        />

        <ModelRoleRow
          role="embed"
          displayName={t("models.embed")}
          description={t("models.desc.embed")}
          models={config.modelsByRole.embed}
          selectedModel={config.selectedModelByRole.embed ?? undefined}
          onSelect={(model) => handleRoleUpdate("embed", model)}
          onConfigure={handleConfigureModel}
          setupURL=""
        />

        <ModelRoleRow
          role="commitMessage"
          displayName={t("models.commitMessage")}
          description={t("models.desc.commitMessage")}
          models={config.modelsByRole.commitMessage ?? []}
          selectedModel={config.selectedModelByRole.commitMessage ?? undefined}
          onSelect={(model) => handleRoleUpdate("commitMessage", model)}
          onConfigure={handleConfigureModel}
          setupURL=""
          clearLabel={t("models.commitMessageUseChat")}
        />

        <ModelRoleRow
          role="rerank"
          displayName={t("models.rerank")}
          description={t("models.desc.rerank")}
          models={config.modelsByRole.rerank}
          selectedModel={config.selectedModelByRole.rerank ?? undefined}
          onSelect={(model) => handleRoleUpdate("rerank", model)}
          onConfigure={handleConfigureModel}
          setupURL=""
        />
      </div>
    </div>
  );
}
