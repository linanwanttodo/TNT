import { t } from "core/i18n/index.js";
import React, { useEffect, useState } from "react";

import { services } from "../services/index.js";

import { Selector, SelectorOption } from "./Selector.js";
import { formatTokens } from "./utils/contextReadout.js";

interface ModelOption extends SelectorOption {
  index: number;
  provider: string;
  contextLength?: number;
}

interface ModelSelectorProps {
  onSelect: (model: ModelOption) => void;
  /** Open the add-model form; offered alongside the list and when it is empty. */
  onAdd: () => void;
  onCancel: () => void;
}

const ADD_MODEL_ID = "__add__";

const ModelSelector: React.FC<ModelSelectorProps> = ({
  onSelect,
  onAdd,
  onCancel,
}) => {
  const [models, setModels] = useState<ModelOption[]>([]);
  const [selectedIndex, setSelectedIndex] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [currentModelIndex, setCurrentModelIndex] = useState<number>(-1);

  useEffect(() => {
    const loadModels = async () => {
      try {
        const availableModels = services.model.getAvailableChatModels();
        const currentIndex = services.model.getCurrentModelIndex();

        const contextWindowFor = (
          services.model as {
            getModelContextWindow?: (index: number) => number | undefined;
          }
        ).getModelContextWindow;
        const modelOptions: ModelOption[] = availableModels.map((model) => {
          const contextLength = contextWindowFor?.call(
            services.model,
            model.index,
          );
          const suffix = [
            model.provider,
            contextLength
              ? `${formatTokens(contextLength)} context`
              : undefined,
          ].filter((part): part is string => !!part);
          return {
            id: `${model.provider}-${model.name}-${model.index}`,
            name: model.name,
            displaySuffix:
              suffix.length > 0 ? `  (${suffix.join(" · ")})` : undefined,
            index: model.index,
            provider: model.provider,
            contextLength,
          };
        });

        setModels(modelOptions);
        setCurrentModelIndex(currentIndex);
        const currentPosition = modelOptions.findIndex(
          (model) => model.index === currentIndex,
        );
        setSelectedIndex(currentPosition >= 0 ? currentPosition + 1 : 0);
        setLoading(false);
      } catch (err: any) {
        setError(err.message || t("models.loadFailed"));
        setLoading(false);
      }
    };

    void loadModels();
  }, []);

  // Add model stays at the top so it is visible even when the model list is
  // long enough to push entries at the bottom out of the terminal. It is also
  // the only entry when nothing is configured, so an empty selector is a door
  // rather than a wall.
  const options: ModelOption[] = [
    {
      id: ADD_MODEL_ID,
      name: t("models.add"),
      index: -1,
      provider: "",
    },
    ...models,
  ];

  return (
    <Selector
      title={t("models.title")}
      options={options}
      selectedIndex={selectedIndex}
      loading={loading}
      error={error}
      loadingMessage={t("models.loading")}
      searchable
      notice={models.length === 0 ? t("models.none") : undefined}
      currentId={
        models.find((model) => model.index === currentModelIndex)?.id ?? null
      }
      onSelect={(option) => {
        if (option.id === ADD_MODEL_ID) {
          onAdd();
          return;
        }
        onSelect(option);
      }}
      onCancel={onCancel}
      onNavigate={setSelectedIndex}
    />
  );
};

export { ModelSelector };
