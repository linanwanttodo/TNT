// CLI 语音转写入口：优先本地模型（选中的 sherpa-onnx 模型在本机运行），
// 本地不可用或失败时，若显式配置了远端端点（TNT_TRANSCRIPTION_API_BASE，
// 按需 TNT_TRANSCRIPTION_API_KEY）则走远端，绝不复用聊天模型的凭据。
//
// 远端地址与密钥只从环境变量读取，默认不内置任何线上地址。设置方式：
//   - BareZen-Link（TNT 服务端）：TNT_TRANSCRIPTION_API_BASE=http://<host>:8787
//     或 https://<host>:8443（裸源或完整 /link-pair/v0/voice/transcribe 路径），
//     请求体为原始 WAV 字节，服务端不需要鉴权（需要时再设 TNT_TRANSCRIPTION_API_KEY）。
//   - Whisper 兼容端点：TNT_TRANSCRIPTION_API_BASE=https://api.example.com/v1，
//     走 multipart /audio/transcriptions。
//
// 来源：extensions/cli/src/voice/transcribe.ts
package voice

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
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

// voiceServerPath 是 BareZen-Link 服务端的语音转写路由。
const voiceServerPath = "/link-pair/v0/voice/transcribe"

// transcriptionEndpoint 根据 BASE 判定远端协议：裸源（无路径）或含 /link-pair/
// 时是 TNT 服务端，以原始 WAV 请求体 POST；带路径（如 /v1）时是 Whisper 兼容端点。
func transcriptionEndpoint(apiBase string) (endpoint string, tntServer bool) {
	base := strings.TrimSuffix(strings.TrimSpace(apiBase), "/")
	if strings.Contains(base, "/link-pair/") {
		if strings.HasSuffix(base, voiceServerPath) {
			return base, true
		}
		return base + voiceServerPath, true
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Path == "" || parsed.Path == "/" {
		return base + voiceServerPath, true
	}
	return base + "/audio/transcriptions", false
}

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
	return i18n.T("voice.localHint", map[string]any{"model": id, "sizeMb": sizeMb})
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
			return TranscribeResult{Error: i18n.T("voice.localFailed", map[string]any{"message": out.err.Error()})}
		}
		return out.result
	case <-timer.C:
		return TranscribeResult{Error: i18n.T("voice.localTimedOut", map[string]any{"ms": timeoutMs})}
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
	apiBase := strings.TrimSpace(envValue(env, "TNT_TRANSCRIPTION_API_BASE"))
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
	endpoint, tntServer := transcriptionEndpoint(apiBase)
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()
	var body io.Reader
	var contentType string
	if tntServer {
		// BareZen-Link 直接读请求体作为 WAV 字节。
		body = bytes.NewReader(wav)
		contentType = "audio/wav"
	} else {
		var buf *bytes.Buffer
		buf, contentType = buildTranscriptionForm(wav, env)
		body = buf
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return TranscribeResult{Error: i18n.T("voice.requestFailed", map[string]any{"message": err.Error()})}
	}
	request.Header.Set("Content-Type", contentType)
	if apiKey != "" {
		request.Header.Set("Authorization", "Bearer "+apiKey)
	}
	response, err := fetchFn(ctx, request)
	if err != nil {
		return TranscribeResult{Error: i18n.T("voice.requestFailed", map[string]any{"message": err.Error()})}
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return TranscribeResult{Error: i18n.T("voice.requestFailed", map[string]any{"message": err.Error()})}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		text := string(data)
		// 服务端错误体为 {"error": "..."}，优先展示其中的消息。
		var serverErr struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(data, &serverErr) == nil && serverErr.Error != "" {
			text = serverErr.Error
		}
		if runes := []rune(text); len(runes) > 200 {
			text = string(runes[:200])
		}
		return TranscribeResult{Error: i18n.T("voice.transcriptionFailed", map[string]any{"status": response.StatusCode, "message": text})}
	}
	var parsed struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return TranscribeResult{Error: i18n.T("voice.requestFailed", map[string]any{"message": err.Error()})}
	}
	return TranscribeResult{Text: strings.TrimSpace(parsed.Text)}
}

// TranscribeWav 转写一段 WAV：空录音直接返回空文本，超限拒绝，静音跳过，
// 优先本地转写，失败或本地模型缺失且配置了远端端点时回退远端。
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
			Error: i18n.T("voice.tooLarge", map[string]any{"limit": int(math.Round(float64(maxBytes) / (1024 * 1024)))}),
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
	// 本地优先；本地不可用或失败时，配置了远端端点才回退到远端。
	local := transcribeLocally(deps, wav, env, timeoutMs)
	if local.Error == "" {
		return local
	}
	if strings.TrimSpace(envValue(env, "TNT_TRANSCRIPTION_API_BASE")) == "" {
		return local
	}
	remote := transcribeRemote(deps, wav, env, timeoutMs)
	if remote.Error != "" {
		return TranscribeResult{Error: i18n.T("voice.remoteFallback", map[string]any{"local": local.Error, "remote": remote.Error})}
	}
	return remote
}
