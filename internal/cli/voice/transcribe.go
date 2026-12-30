// CLI 语音转写入口：默认走本地模型（选中的 sherpa-onnx 模型在本机运行）。
// 只有显式配置了 Whisper 兼容端点（TNT_TRANSCRIPTION_API_BASE /
// TNT_TRANSCRIPTION_API_KEY）才走远端，绝不复用聊天模型的凭据。
//
// 来源：extensions/cli/src/voice/transcribe.ts
package voice

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"regexp"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// MaxTranscriptionBytes 是 Whisper 兼容端点约 25 MB 的上传上限。
const MaxTranscriptionBytes = 25 * 1024 * 1024

// TranscriptionTimeoutMs 是默认转写超时。
const TranscriptionTimeoutMs = 60_000

// TranscribeResult 是转写结果，Error 非空表示失败。
type TranscribeResult struct {
	Text  string
	Error string
}

// VoiceTranscribeDeps 是转写依赖，测试可替换其中任一项。
type VoiceTranscribeDeps struct {
	Env             map[string]string
	FetchFn         func(ctx context.Context, req *http.Request) (*http.Response, error)
	Locale          string
	LocalTranscribe func(wav []byte, options LocalTranscribeOptions) (TranscribeResult, error)
	ModelDownloaded func(modelID string) bool
	VoiceIsSilent   func(wav []byte) bool
	TimeoutMs       int
	MaxBytes        int
}

var groqBaseRE = regexp.MustCompile(`(?i)\bgroq\b`)

// VoiceLocalHint 提示先下载推荐模型。
func VoiceLocalHint() string {
	id := "sensevoice-small-int8"
	sizeMb := 239
	for _, model := range LOCAL_VOICE_MODELS {
		if model.Recommended {
			id = model.ID
			sizeMb = model.SizeMb
			break
		}
	}
	return fmt.Sprintf("Local voice input is not set up. Download a model first: tnt voice download %s (%d MB). Run `tnt voice list` for smaller options.", id, sizeMb)
}

func defaultLocalTranscribe(wav []byte, options LocalTranscribeOptions) (TranscribeResult, error) {
	return TranscribeLocal(wav, options), nil
}

func defaultVoiceIsSilent(wav []byte) bool {
	stats := util.WavSpeechStats(base64.StdEncoding.EncodeToString(wav))
	// 解不出来的音频不归这里丢弃，让后端去报告。
	if stats == nil {
		return false
	}
	return util.IsLikelySilent(*stats)
}

func transcribeLocally(deps VoiceTranscribeDeps, wav []byte, env map[string]string, timeoutMs int) TranscribeResult {
	modelID := GetSelectedModelId(env)
	downloaded := deps.ModelDownloaded
	if downloaded == nil {
		downloaded = IsModelDownloaded
	}
	if !downloaded(modelID) {
		return TranscribeResult{Error: VoiceLocalHint()}
	}
	run := deps.LocalTranscribe
	if run == nil {
		run = defaultLocalTranscribe
	}
	locale := deps.Locale
	if locale == "" {
		locale = envValue(env, "TNT_VOICE_LOCALE")
	}
	type outcome struct {
		result TranscribeResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, err := run(wav, LocalTranscribeOptions{ModelID: modelID, Locale: locale})
		done <- outcome{result: result, err: err}
	}()
	timer := time.NewTimer(time.Duration(timeoutMs) * time.Millisecond)
	defer timer.Stop()
	select {
	case out := <-done:
		if out.err != nil {
			return TranscribeResult{Error: "Local transcription failed: " + out.err.Error()}
		}
		return out.result
	case <-timer.C:
		return TranscribeResult{Error: fmt.Sprintf("Local transcription failed: Local transcription timed out after %dms", timeoutMs)}
	}
}

func buildTranscriptionForm(wav []byte, env map[string]string) (*bytes.Buffer, string) {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", `form-data; name="file"; filename="voice.wav"`)
	header.Set("Content-Type", "audio/wav")
	if part, err := writer.CreatePart(header); err == nil {
		_, _ = part.Write(wav)
	}
	modelName := envValue(env, "TNT_TRANSCRIPTION_MODEL")
	if modelName == "" {
		if groqBaseRE.MatchString(envValue(env, "TNT_TRANSCRIPTION_API_BASE")) {
			modelName = "whisper-large-v3-turbo"
		} else {
			modelName = "whisper-1"
		}
	}
	_ = writer.WriteField("model", modelName)
	_ = writer.WriteField("response_format", "json")
	_ = writer.Close()
	return body, writer.FormDataContentType()
}

func transcribeRemote(deps VoiceTranscribeDeps, wav []byte, env map[string]string, timeoutMs int) TranscribeResult {
	apiBase := strings.TrimSuffix(strings.TrimSpace(envValue(env, "TNT_TRANSCRIPTION_API_BASE")), "/")
	if apiBase == "" {
		return TranscribeResult{Error: VoiceLocalHint()}
	}
	apiKey := envValue(env, "TNT_TRANSCRIPTION_API_KEY")
	fetchFn := deps.FetchFn
	if fetchFn == nil {
		fetchFn = func(_ context.Context, req *http.Request) (*http.Response, error) {
			return http.DefaultClient.Do(req)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()
	body, contentType := buildTranscriptionForm(wav, env)
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, apiBase+"/audio/transcriptions", body)
	if err != nil {
		return TranscribeResult{Error: "Transcription request failed: " + err.Error()}
	}
	request.Header.Set("Content-Type", contentType)
	if apiKey != "" {
		request.Header.Set("Authorization", "Bearer "+apiKey)
	}
	response, err := fetchFn(ctx, request)
	if err != nil {
		return TranscribeResult{Error: "Transcription request failed: " + err.Error()}
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		data, _ := io.ReadAll(response.Body)
		text := string(data)
		if runes := []rune(text); len(runes) > 200 {
			text = string(runes[:200])
		}
		return TranscribeResult{Error: fmt.Sprintf("Transcription failed (%d): %s", response.StatusCode, text)}
	}
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return TranscribeResult{Error: "Transcription request failed: " + err.Error()}
	}
	var parsed struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return TranscribeResult{Error: "Transcription request failed: " + err.Error()}
	}
	return TranscribeResult{Text: strings.TrimSpace(parsed.Text)}
}

// TranscribeWav 转写一段 WAV：空录音直接返回空文本，超限拒绝，静音跳过，
// 显式配置了 BYO 端点才走远端，否则本地转写。
func TranscribeWav(deps VoiceTranscribeDeps, wav []byte) TranscribeResult {
	if len(wav) == 0 {
		return TranscribeResult{Text: ""}
	}
	maxBytes := deps.MaxBytes
	if maxBytes == 0 {
		maxBytes = MaxTranscriptionBytes
	}
	if len(wav) > maxBytes {
		return TranscribeResult{
			Error: fmt.Sprintf("Recording is too large to transcribe (limit %d MB). Record a shorter segment.",
				int(math.Round(float64(maxBytes)/(1024*1024)))),
		}
	}
	timeoutMs := deps.TimeoutMs
	if timeoutMs == 0 {
		timeoutMs = TranscriptionTimeoutMs
	}
	env := deps.Env
	silenceCheck := deps.VoiceIsSilent
	if silenceCheck == nil {
		silenceCheck = defaultVoiceIsSilent
	}
	if silenceCheck(wav) {
		return TranscribeResult{Text: ""}
	}
	// 显式 BYO 端点优先；否则始终本地转写。
	if strings.TrimSpace(envValue(env, "TNT_TRANSCRIPTION_API_BASE")) != "" {
		return transcribeRemote(deps, wav, env, timeoutMs)
	}
	return transcribeLocally(deps, wav, env, timeoutMs)
}
