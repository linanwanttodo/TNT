// 本地语音输入工具：Whisper 模型目录、WAV 解码、静音检测与转写入口。
// TS 通过 vendored transformers.js 运行本地模型；Go 侧暂无对应运行时，
// TranscribeAudio 只做静音短路后返回「运行时不可用」错误（见 shortcut）。
//
// 来源：core/util/voice.ts
package util

import (
	"encoding/base64"
	"encoding/binary"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// VoiceModelView 是语音模型目录里的一个可选项。
type VoiceModelView struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Quality     string `json:"quality"`
	SizeMb      int    `json:"sizeMb"`
	Recommended bool   `json:"recommended,omitempty"`
	Downloaded  bool   `json:"downloaded"`
}

type voiceModelDef struct {
	id          string
	label       string
	quality     string
	sizeMb      int
	recommended bool
	repo        string
}

var voiceModels = []voiceModelDef{
	{id: "Xenova/whisper-tiny", label: "Whisper Tiny", quality: "poor", sizeMb: 46, repo: "Xenova/whisper-tiny"},
	{id: "Xenova/whisper-base", label: "Whisper Base", quality: "fair", sizeMb: 253, recommended: true, repo: "Xenova/whisper-base"},
	{id: "Xenova/whisper-small", label: "Whisper Small", quality: "good", sizeMb: 751, repo: "Xenova/whisper-small"},
	{id: "Xenova/whisper-large-v3-turbo", label: "Whisper Large v3 Turbo", quality: "excellent", sizeMb: 886, repo: "Xenova/whisper-large-v3-turbo"},
}

// voiceModelsDir 复刻 core/storage/layout.ts 的 storageVoiceModelsDir(..., {forRead:true})：
// 新位置 <root>/models/voice，不存在时兼容旧位置 <root>/.utils/voice-models。
// shortcut: 14.2 的 storage/layout.go 落盘前内联这段路径逻辑，落盘后可改调用它。
func voiceModelsDir() string {
	root := GlobalDir("")
	canonical := filepath.Join(root, "models", "voice")
	if _, err := os.Stat(canonical); err != nil {
		legacy := filepath.Join(root, ".utils", "voice-models")
		if _, legacyErr := os.Stat(legacy); legacyErr == nil {
			return legacy
		}
	}
	return canonical
}

// ListVoiceModels 列出语音模型以及它们是否已下载到磁盘。
func ListVoiceModels() []VoiceModelView {
	root := voiceModelsDir()
	models := make([]VoiceModelView, 0, len(voiceModels))
	for _, model := range voiceModels {
		_, err := os.Stat(filepath.Join(root, model.id))
		models = append(models, VoiceModelView{
			ID:          model.id,
			Label:       model.label,
			Quality:     model.quality,
			SizeMb:      model.sizeMb,
			Recommended: model.recommended,
			Downloaded:  err == nil,
		})
	}
	return models
}

var supportedLanguages = map[string]struct{}{
	"zh": {}, "en": {}, "ja": {}, "ko": {}, "es": {}, "fr": {}, "de": {},
}

// localeToWhisperCode 把 "zh-CN"/"en_US" 之类 locale 归一为主语言子标签。
func localeToWhisperCode(locale string) string {
	parts := strings.FieldsFunc(locale, func(r rune) bool {
		return r == '-' || r == '_'
	})
	if len(parts) == 0 {
		return ""
	}
	primary := strings.ToLower(parts[0])
	if _, ok := supportedLanguages[primary]; ok {
		return primary
	}
	return ""
}

// WavDecoded 是解码后的 16-bit PCM 样本。
type WavDecoded struct {
	Samples    []float32
	SampleRate int
}

// DecodeWav 以 base64 输入遍历 RIFF chunk 解码 16-bit PCM WAV，
// 兼容在 data 前后带 LIST/fact 等额外 chunk 的编码器。无效输入返回 nil。
func DecodeWav(wavBase64 string) *WavDecoded {
	bytes, err := base64.StdEncoding.DecodeString(wavBase64)
	if err != nil {
		return nil
	}
	if len(bytes) < 44 || string(bytes[0:4]) != "RIFF" || string(bytes[8:12]) != "WAVE" {
		return nil
	}
	sampleRate := 0
	channels := 1
	bits := 16
	dataOffset := -1
	dataLength := 0
	offset := 12
	for offset+8 <= len(bytes) {
		id := string(bytes[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(bytes[offset+4 : offset+8]))
		body := offset + 8
		if id == "fmt " && body+16 <= len(bytes) {
			channels = int(binary.LittleEndian.Uint16(bytes[body+2 : body+4]))
			sampleRate = int(binary.LittleEndian.Uint32(bytes[body+4 : body+8]))
			bits = int(binary.LittleEndian.Uint16(bytes[body+14 : body+16]))
		} else if id == "data" {
			dataOffset = body
			dataLength = min(size, len(bytes)-body)
			break
		}
		if size > len(bytes)-body {
			// 声明长度超过文件的 chunk 是截断录音；继续前进会越界读下一个头。
			break
		}
		next := body + size + (size % 2)
		if next <= offset {
			break
		}
		offset = next
	}
	if dataOffset < 0 || bits != 16 || channels < 1 {
		return nil
	}
	frameCount := dataLength / (2 * channels)
	samples := make([]float32, frameCount)
	for i := 0; i < frameCount; i++ {
		// 编码器忽略声道请求时混成单声道。
		sum := 0
		for c := 0; c < channels; c++ {
			pos := dataOffset + (i*channels+c)*2
			sum += int(int16(binary.LittleEndian.Uint16(bytes[pos : pos+2])))
		}
		samples[i] = float32(sum) / float32(channels*32768)
	}
	if sampleRate == 0 {
		sampleRate = 16000
	}
	return &WavDecoded{Samples: samples, SampleRate: sampleRate}
}

// decodeLegacyWav 是头部解析失败时的兜底解码：假定 44 字节头后全是 16-bit 样本。
func decodeLegacyWav(wavBase64 string) []float32 {
	bytes, err := base64.StdEncoding.DecodeString(wavBase64)
	if err != nil {
		return nil
	}
	sampleCount := max(0, (len(bytes)-44)/2)
	out := make([]float32, sampleCount)
	for i := 0; i < sampleCount; i++ {
		pos := 44 + i*2
		out[i] = float32(int16(binary.LittleEndian.Uint16(bytes[pos:pos+2]))) / 32768
	}
	return out
}

// SpeechStats 是录音的时长与均方根能量。
type SpeechStats struct {
	DurationSeconds float64 `json:"durationSeconds"`
	RMS             float64 `json:"rms"`
}

// ComputeSpeechStats 计算样本的时长与 RMS；空样本返回零值。
func ComputeSpeechStats(samples []float32, sampleRate int) SpeechStats {
	if len(samples) == 0 {
		return SpeechStats{}
	}
	sum := 0.0
	for _, sample := range samples {
		sum += float64(sample) * float64(sample)
	}
	return SpeechStats{
		DurationSeconds: float64(len(samples)) / float64(sampleRate),
		RMS:             math.Sqrt(sum / float64(len(samples))),
	}
}

const (
	// SilenceRMSThreshold 是低于噪声门限的 RMS。
	SilenceRMSThreshold = 0.001
	// SilenceMinDurationSeconds 是最短可用录音时长。
	SilenceMinDurationSeconds = 0.2
)

// IsLikelySilent 判断录音是否低于噪声门限或过短。
// 这类录音送给 Whisper 只会浪费请求并倾向编造文字。
func IsLikelySilent(stats SpeechStats) bool {
	return stats.DurationSeconds < SilenceMinDurationSeconds || stats.RMS < SilenceRMSThreshold
}

// WavSpeechStats 解码 WAV 并返回统计；非 WAV 输入返回 nil。
func WavSpeechStats(wavBase64 string) *SpeechStats {
	decoded := DecodeWav(wavBase64)
	if decoded == nil {
		return nil
	}
	stats := ComputeSpeechStats(decoded.Samples, decoded.SampleRate)
	return &stats
}

// TranscribeOptions 是一次语音转写的输入。
type TranscribeOptions struct {
	WavBase64  string `json:"wavBase64"`
	SampleRate int    `json:"sampleRate"`
	Model      string `json:"model"`
	Locale     string `json:"locale,omitempty"`
}

// ErrSpeechRuntimeUnavailable 表示 Go 侧尚无本地 Whisper 运行时。
var ErrSpeechRuntimeUnavailable = errors.New("local speech recognition runtime is not available in this build")

// TranscribeAudio 转写一段 WAV 录音。
// shortcut: TS 走 vendored transformers.js 本地 Whisper；Go 侧暂缺 ONNX 绑定，
// 静音检测与参数解析照搬，真正推理返回 ErrSpeechRuntimeUnavailable，等引入 ONNX/HTTP 转写 provider 后接入。
func TranscribeAudio(options TranscribeOptions) (string, error) {
	decoded := DecodeWav(options.WavBase64)
	pcm := decodeLegacyWav(options.WavBase64)
	sampleRate := options.SampleRate
	if decoded != nil {
		pcm = decoded.Samples
		sampleRate = decoded.SampleRate
	}
	if IsLikelySilent(ComputeSpeechStats(pcm, sampleRate)) {
		// Whisper 会在静音上编造句子；静音绝不进模型。
		return "", nil
	}
	_ = localeToWhisperCode(options.Locale)
	return "", ErrSpeechRuntimeUnavailable
}
