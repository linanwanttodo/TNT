// 本地语音模型管理：列出模型与下载大小、显式下载、切换当前模型、删除已下载文件。
// 所有工作都按需进行，不随包分发。
//
// 来源：extensions/cli/src/commands/voice.ts
package commands

import (
	"errors"
	"fmt"
	"strings"

	voicecatalog "github.com/linanwanttodo/TNT/internal/cli/voice"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func availableVoiceModelsText() string {
	ids := make([]string, 0, len(voicecatalog.LOCAL_VOICE_MODELS))
	for _, model := range voicecatalog.LOCAL_VOICE_MODELS {
		ids = append(ids, model.ID)
	}
	return strings.Join(ids, ", ")
}

// VoiceCommand 执行 voice 子命令的 action。
func VoiceCommand(action string, modelID string) error {
	available := availableVoiceModelsText()
	switch action {
	case "list", "status":
		selected := voicecatalog.GetSelectedModelId()
		fmt.Println(i18n.T("voice.listHeader", nil))
		for _, model := range voicecatalog.LOCAL_VOICE_MODELS {
			mark := " "
			if model.ID == selected {
				mark = "*"
			}
			state := i18n.T("voice.stateMissing", nil)
			if voicecatalog.IsModelDownloaded(model.ID) {
				state = i18n.T("voice.stateDownloaded", nil)
			}
			recommended := ""
			if model.Recommended {
				recommended = i18n.T("voice.recommendedSuffix", nil)
			}
			fmt.Println(i18n.T("voice.modelLine", map[string]any{
				"mark":        mark,
				"id":          model.ID,
				"sizeMb":      model.SizeMb,
				"state":       state,
				"recommended": recommended,
			}))
			fmt.Println("    " + i18n.T(model.LabelKey, nil))
		}
		fmt.Println("\n" + i18n.T("voice.selected", map[string]any{"model": selected}))
		return nil

	case "download":
		if modelID == "" {
			return errors.New(i18n.T("voice.usageDownload", map[string]any{"models": available}))
		}
		var found *voicecatalog.LocalVoiceModel
		for index := range voicecatalog.LOCAL_VOICE_MODELS {
			if voicecatalog.LOCAL_VOICE_MODELS[index].ID == modelID {
				found = &voicecatalog.LOCAL_VOICE_MODELS[index]
				break
			}
		}
		if found == nil {
			return errors.New(i18n.T("voice.unknownModel", map[string]any{"model": modelID, "models": available}))
		}
		fmt.Println(i18n.T("voice.downloading", map[string]any{"model": found.ID, "sizeMb": found.SizeMb}))
		lastPercent := -1
		err := voicecatalog.DownloadVoiceModel(found.ID, &voicecatalog.DownloadVoiceModelOptions{
			OnProgress: func(progress voicecatalog.DownloadProgress) {
				percent := 0
				if progress.TotalBytes > 0 {
					percent = int(float64(progress.ReceivedBytes) / float64(progress.TotalBytes) * 100)
				}
				if percent >= lastPercent+10 {
					lastPercent = percent
					fmt.Println(i18n.T("voice.progress", map[string]any{"file": progress.File, "percent": percent}))
				}
			},
		})
		if err != nil {
			return err
		}
		fmt.Println(i18n.T("voice.selectedModel", map[string]any{"model": found.ID}))
		return nil

	case "use":
		if modelID == "" {
			return errors.New(i18n.T("voice.usageUse", nil))
		}
		if !voicecatalog.IsModelDownloaded(modelID) {
			return errors.New(i18n.T("voice.notDownloaded", map[string]any{"model": modelID}))
		}
		if err := voicecatalog.SetSelectedModelId(modelID); err != nil {
			return err
		}
		fmt.Println(i18n.T("voice.selectedModel", map[string]any{"model": modelID}))
		return nil

	case "delete":
		if modelID == "" {
			return errors.New(i18n.T("voice.usageDelete", nil))
		}
		if voicecatalog.DeleteVoiceModel(modelID) {
			fmt.Println(i18n.T("voice.deleted", map[string]any{"model": modelID}))
		} else {
			fmt.Println(i18n.T("voice.notDownloaded", map[string]any{"model": modelID}))
		}
		return nil

	default:
		return errors.New(i18n.T("voice.unknownAction", map[string]any{"action": action}))
	}
}
