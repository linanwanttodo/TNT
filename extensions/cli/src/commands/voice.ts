import { t } from "core/i18n/index.js";

import {
  deleteVoiceModel,
  downloadVoiceModel,
  getSelectedModelId,
  isModelDownloaded,
  LOCAL_VOICE_MODELS,
  setSelectedModelId,
} from "../voice/catalog.js";

const AVAILABLE = LOCAL_VOICE_MODELS.map((m) => m.id).join(", ");

export async function voiceCommand(
  action: string,
  modelId: string | undefined,
): Promise<void> {
  switch (action) {
    case "list":
    case "status": {
      const selected = getSelectedModelId();
      console.log(t("voice.listHeader"));
      for (const model of LOCAL_VOICE_MODELS) {
        console.log(
          t("voice.modelLine", {
            mark: model.id === selected ? "*" : " ",
            id: model.id,
            sizeMb: model.sizeMb,
            state: isModelDownloaded(model.id)
              ? t("voice.stateDownloaded")
              : t("voice.stateMissing"),
            recommended: model.recommended ? t("voice.recommendedSuffix") : "",
          }),
        );
        console.log(`    ${model.label}`);
      }
      console.log(`\n${t("voice.selected", { model: selected })}`);
      return;
    }
    case "download": {
      if (!modelId) {
        throw new Error(t("voice.usageDownload", { models: AVAILABLE }));
      }
      const model = LOCAL_VOICE_MODELS.find((m) => m.id === modelId);
      if (!model) {
        throw new Error(
          t("voice.unknownModel", { model: modelId, models: AVAILABLE }),
        );
      }
      console.log(
        t("voice.downloading", { model: model.id, sizeMb: model.sizeMb }),
      );
      let lastPercent = -1;
      await downloadVoiceModel(model.id, {
        onProgress: ({ file, receivedBytes, totalBytes }) => {
          const percent = totalBytes
            ? Math.floor((receivedBytes / totalBytes) * 100)
            : 0;
          if (percent >= lastPercent + 10) {
            lastPercent = percent;
            console.log(t("voice.progress", { file, percent }));
          }
        },
      });
      console.log(t("voice.selectedModel", { model: model.id }));
      return;
    }
    case "use": {
      if (!modelId) {
        throw new Error(t("voice.usageUse"));
      }
      if (!isModelDownloaded(modelId)) {
        throw new Error(t("voice.notDownloaded", { model: modelId }));
      }
      setSelectedModelId(modelId);
      console.log(t("voice.selectedModel", { model: modelId }));
      return;
    }
    case "delete": {
      if (!modelId) {
        throw new Error(t("voice.usageDelete"));
      }
      const removed = deleteVoiceModel(modelId);
      console.log(
        removed
          ? t("voice.deleted", { model: modelId })
          : t("voice.notDownloaded", { model: modelId }),
      );
      return;
    }
    default:
      throw new Error(t("voice.unknownAction", { action }));
  }
}
