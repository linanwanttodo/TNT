// 本地语音转写（sherpa-onnx）：按语言选择 SenseVoice 或 Whisper 模型，把 WAV 交给本地识别器。
// 识别器与模型文件只在第一次转写时用到，从不使用语音的会话不付任何成本。
//
// 来源：extensions/cli/src/voice/sherpa.ts
package voice

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// LocalTranscribeOptions 是一次本地转写入参。
type LocalTranscribeOptions struct {
	ModelID string
	Locale  string
}

// LocalTranscribeResult 是本地转写结果（与 TranscribeResult 同形）。
type LocalTranscribeResult = TranscribeResult

// PrimaryLanguage 取 locale 的主语言码（zh-CN / zh_CN -> zh）。
func PrimaryLanguage(locale string) string {
	if locale == "" {
		return ""
	}
	primary := locale
	if index := strings.IndexAny(primary, "-_"); index >= 0 {
		primary = primary[:index]
	}
	return strings.ToLower(primary)
}

// PickLanguage 选模型语言：SenseVoice 不在清单内时用 auto；
// sherpa 的 Whisper 解码器拒绝 auto，必须给具体语言，默认 en。
func PickLanguage(model LocalVoiceModel, locale string) string {
	primary := PrimaryLanguage(locale)
	supported := primary != ""
	if supported {
		supported = false
		for _, language := range model.Languages {
			if language == primary {
				supported = true
				break
			}
		}
	}
	if model.Engine == EngineSenseVoice {
		if supported {
			return primary
		}
		return "auto"
	}
	if supported {
		return primary
	}
	return "en"
}

// TranscribeLocal 用选中的本地模型转写 WAV 字节。
func TranscribeLocal(wav []byte, options LocalTranscribeOptions) LocalTranscribeResult {
	model := findModel(options.ModelID)
	if model == nil {
		return LocalTranscribeResult{
			Error: fmt.Sprintf("Unknown local voice model: %s. Available: %s", options.ModelID, strings.Join(ModelIDs(), ", ")),
		}
	}
	if !IsModelDownloaded(model.ID) {
		return LocalTranscribeResult{
			Error: fmt.Sprintf("Local voice model %s (%d MB) is not downloaded. Run: tnt voice download %s", model.ID, model.SizeMb, model.ID),
		}
	}
	encoded := base64.StdEncoding.EncodeToString(wav)
	decoded := util.DecodeWav(encoded)
	if decoded == nil {
		return LocalTranscribeResult{Error: "Could not decode the recorded audio."}
	}
	language := PickLanguage(*model, options.Locale)
	// shortcut: Go 侧还没有 sherpa-onnx-node 的绑定；复用 core/util/voice.go 的
	// 转写运行时（当前返回 ErrSpeechRuntimeUnavailable），等 ONNX provider 接入后
	// 在这里加载并按 modelID:language 缓存 recognizer。
	text, err := util.TranscribeAudio(util.TranscribeOptions{
		WavBase64:  encoded,
		SampleRate: decoded.SampleRate,
		Model:      model.ID,
		Locale:     language,
	})
	if err != nil {
		if errors.Is(err, util.ErrSpeechRuntimeUnavailable) {
			return LocalTranscribeResult{Error: "Local transcription failed: " + err.Error() +
				". Set TNT_TRANSCRIPTION_API_BASE (and TNT_TRANSCRIPTION_API_KEY if the endpoint requires it) to use a remote Whisper-compatible endpoint."}
		}
		return LocalTranscribeResult{Error: "Local transcription failed: " + err.Error()}
	}
	return LocalTranscribeResult{Text: strings.TrimSpace(text)}
}
