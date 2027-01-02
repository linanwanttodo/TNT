// 本地语音模型目录：可选模型清单、按需下载与字节校验、当前模型选择与安全删除。
// 模型文件按需下载到全局语音模型目录，不随安装包分发。
//
// 来源：extensions/cli/src/voice/catalog.ts
package voice

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/storage"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// LocalVoiceEngine 是本地转写引擎。
type LocalVoiceEngine string

const (
	EngineSenseVoice LocalVoiceEngine = "sensevoice"
	EngineWhisper    LocalVoiceEngine = "whisper"
)

// VoiceModelFile 是模型的一个下载文件。
type VoiceModelFile struct {
	Name  string
	URL   string
	Bytes int64
}

// LocalVoiceModel 是一个可下载的本地语音模型。
type LocalVoiceModel struct {
	ID          string
	LabelKey    string
	Engine      LocalVoiceEngine
	Languages   []string
	SizeMb      int
	Recommended bool
	Files       []VoiceModelFile
}

const localVoiceHF = "https://huggingface.co/csukuangfj"

// LOCAL_VOICE_MODELS 是可选模型清单。
var LOCAL_VOICE_MODELS = []LocalVoiceModel{
	{
		ID:          "sensevoice-small-int8",
		LabelKey:    "voice.labelSenseVoice",
		Engine:      EngineSenseVoice,
		Languages:   []string{"zh", "en", "ja", "ko", "yue"},
		SizeMb:      239,
		Recommended: true,
		Files: []VoiceModelFile{
			{
				Name:  "model.int8.onnx",
				URL:   localVoiceHF + "/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17/resolve/main/model.int8.onnx",
				Bytes: 239_233_841,
			},
			{
				Name:  "tokens.txt",
				URL:   localVoiceHF + "/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-2024-07-17/resolve/main/tokens.txt",
				Bytes: 315_894,
			},
		},
	},
	{
		ID:        "whisper-base-int8",
		LabelKey:  "voice.labelWhisperBase",
		Engine:    EngineWhisper,
		Languages: []string{"zh", "en"},
		SizeMb:    161,
		Files: []VoiceModelFile{
			{
				Name:  "base-encoder.int8.onnx",
				URL:   localVoiceHF + "/sherpa-onnx-whisper-base/resolve/main/base-encoder.int8.onnx",
				Bytes: 29_120_534,
			},
			{
				Name:  "base-decoder.int8.onnx",
				URL:   localVoiceHF + "/sherpa-onnx-whisper-base/resolve/main/base-decoder.int8.onnx",
				Bytes: 130_672_026,
			},
			{
				Name:  "base-tokens.txt",
				URL:   localVoiceHF + "/sherpa-onnx-whisper-base/resolve/main/base-tokens.txt",
				Bytes: 816_730,
			},
		},
	},
	{
		ID:        "whisper-tiny-int8",
		LabelKey:  "voice.labelWhisperTiny",
		Engine:    EngineWhisper,
		Languages: []string{"zh", "en"},
		SizeMb:    104,
		Files: []VoiceModelFile{
			{
				Name:  "tiny-encoder.int8.onnx",
				URL:   localVoiceHF + "/sherpa-onnx-whisper-tiny/resolve/main/tiny-encoder.int8.onnx",
				Bytes: 12_937_772,
			},
			{
				Name:  "tiny-decoder.int8.onnx",
				URL:   localVoiceHF + "/sherpa-onnx-whisper-tiny/resolve/main/tiny-decoder.int8.onnx",
				Bytes: 89_855_401,
			},
			{
				Name:  "tiny-tokens.txt",
				URL:   localVoiceHF + "/sherpa-onnx-whisper-tiny/resolve/main/tiny-tokens.txt",
				Bytes: 816_730,
			},
		},
	},
}

// DEFAULT_VOICE_MODEL 是默认模型 id。
const DEFAULT_VOICE_MODEL = "sensevoice-small-int8"

// VoiceModelsDir 返回语音模型目录。
func VoiceModelsDir() string {
	return storage.StorageVoiceModelsDir(util.GetTntGlobalPath(), true)
}

// ModelDir 返回某个模型的目录。
func ModelDir(id string) string {
	return filepath.Join(VoiceModelsDir(), id)
}

func findModel(id string) *LocalVoiceModel {
	for index := range LOCAL_VOICE_MODELS {
		if LOCAL_VOICE_MODELS[index].ID == id {
			return &LOCAL_VOICE_MODELS[index]
		}
	}
	return nil
}

// ModelIDs 返回按清单顺序的模型 id 列表。
func ModelIDs() []string {
	ids := make([]string, 0, len(LOCAL_VOICE_MODELS))
	for _, model := range LOCAL_VOICE_MODELS {
		ids = append(ids, model.ID)
	}
	return ids
}

// IsModelDownloaded 报告模型文件是否全部在磁盘上。
func IsModelDownloaded(id string) bool {
	model := findModel(id)
	if model == nil {
		return false
	}
	for _, file := range model.Files {
		if _, err := os.Stat(filepath.Join(ModelDir(id), file.Name)); err != nil {
			return false
		}
	}
	return true
}

func selectionPath() string {
	return filepath.Join(VoiceModelsDir(), "selected.json")
}

func envValue(env map[string]string, key string) string {
	if env != nil {
		return env[key]
	}
	return os.Getenv(key)
}

// GetSelectedModelId 返回当前模型：TNT_VOICE_MODEL 优先，其次已下载的已选模型，
// 再次第一个已下载的模型，最后回退默认模型。env 为空时读进程环境变量。
func GetSelectedModelId(envs ...map[string]string) string {
	var env map[string]string
	if len(envs) > 0 {
		env = envs[0]
	}
	if fromEnv := strings.TrimSpace(envValue(env, "TNT_VOICE_MODEL")); fromEnv != "" {
		return fromEnv
	}
	if data, err := os.ReadFile(selectionPath()); err == nil {
		var parsed struct {
			Model string `json:"model"`
		}
		if json.Unmarshal(data, &parsed) == nil && parsed.Model != "" && IsModelDownloaded(parsed.Model) {
			return parsed.Model
		}
	}
	for _, model := range LOCAL_VOICE_MODELS {
		if IsModelDownloaded(model.ID) {
			return model.ID
		}
	}
	return DEFAULT_VOICE_MODEL
}

// SetSelectedModelId 校验模型存在且已下载后写入选择文件。
func SetSelectedModelId(id string) error {
	if findModel(id) == nil {
		return errors.New(i18n.T("voice.unknownModelShort", map[string]any{"model": id}))
	}
	if !IsModelDownloaded(id) {
		return errors.New(i18n.T("voice.modelNotDownloadedHint", map[string]any{"model": id}))
	}
	if err := os.MkdirAll(VoiceModelsDir(), 0o755); err != nil {
		return err
	}
	encoded, err := json.MarshalIndent(map[string]string{"model": id}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(selectionPath(), encoded, 0o644)
}

// DownloadProgress 是一次下载进度回报。
type DownloadProgress struct {
	File          string
	ReceivedBytes int64
	TotalBytes    int64
}

// DownloadVoiceModelOptions 是下载选项。
type DownloadVoiceModelOptions struct {
	FetchFn    func(url string) (*http.Response, error)
	OnProgress func(progress DownloadProgress)
}

func defaultFetch(url string) (*http.Response, error) {
	return http.Get(url)
}

// DownloadVoiceModel 下载模型缺失的文件（已有文件跳过），校验大小后选中该模型。
func DownloadVoiceModel(id string, options *DownloadVoiceModelOptions) error {
	model := findModel(id)
	if model == nil {
		return errors.New(i18n.T("voice.unknownModel", map[string]any{"model": id, "models": strings.Join(ModelIDs(), ", ")}))
	}
	dir := ModelDir(id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var opts DownloadVoiceModelOptions
	if options != nil {
		opts = *options
	}
	fetchFn := opts.FetchFn
	if fetchFn == nil {
		fetchFn = defaultFetch
	}
	for _, file := range model.Files {
		target := filepath.Join(dir, file.Name)
		if _, err := os.Stat(target); err == nil {
			continue
		}
		part := target + ".part"
		response, err := fetchFn(file.URL)
		if err != nil {
			return err
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 || response.Body == nil {
			if response.Body != nil {
				_ = response.Body.Close()
			}
			return errors.New(i18n.T("voice.downloadFailed", map[string]any{"file": file.Name, "status": response.StatusCode}))
		}
		out, err := os.Create(part)
		if err != nil {
			_ = response.Body.Close()
			return err
		}
		received, copyErr := copyWithProgress(out, response.Body, file, opts.OnProgress)
		_ = response.Body.Close()
		closeErr := out.Close()
		if copyErr != nil {
			_ = os.Remove(part)
			return copyErr
		}
		if closeErr != nil {
			_ = os.Remove(part)
			return closeErr
		}
		if received != file.Bytes {
			_ = os.Remove(part)
			return errors.New(i18n.T("voice.downloadSizeMismatch", map[string]any{"file": file.Name, "received": received, "expected": file.Bytes}))
		}
		if err := os.Rename(part, target); err != nil {
			return err
		}
	}
	return SetSelectedModelId(id)
}

func copyWithProgress(dst io.Writer, src io.Reader, file VoiceModelFile, onProgress func(DownloadProgress)) (int64, error) {
	buffer := make([]byte, 32*1024)
	var received int64
	for {
		n, readErr := src.Read(buffer)
		if n > 0 {
			if _, err := dst.Write(buffer[:n]); err != nil {
				return received, err
			}
			received += int64(n)
			if onProgress != nil {
				onProgress(DownloadProgress{File: file.Name, ReceivedBytes: received, TotalBytes: file.Bytes})
			}
		}
		if readErr == io.EOF {
			return received, nil
		}
		if readErr != nil {
			return received, readErr
		}
	}
}

// DeleteVoiceModel 删除一个已下载模型；只允许清单内的 id，并再次校验解析后路径仍在模型目录内。
func DeleteVoiceModel(id string) bool {
	// id 来自用户输入且会触发递归删除，因此必须命中清单；`../../x` 一类直接拒绝。
	// 模型目录可能是符号链接或 id 带分隔符，所以对解析后的真实路径再校验一次包含关系。
	if findModel(id) == nil {
		return false
	}
	dir := ModelDir(id)
	if _, err := os.Stat(dir); err != nil {
		return false
	}
	modelsRoot, err := filepath.EvalSymlinks(VoiceModelsDir())
	if err != nil {
		return false
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	if resolved != filepath.Join(modelsRoot, id) {
		return false
	}
	if err := os.RemoveAll(resolved); err != nil {
		return false
	}
	return true
}
