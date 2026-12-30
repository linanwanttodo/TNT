// 语音采集与转写测试：候选录音命令、PCM 电平、本地优先的转写路径与 BYO 端点。
//
// 来源：extensions/cli/src/voice/voice.test.ts
package voice

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
	}
}

func TestRecorderCandidates(t *testing.T) {
	t.Run("prefers ffmpeg with platform input and 16kHz mono output", func(t *testing.T) {
		darwin := RecorderCandidates("darwin")
		first := darwin[0]
		if first.Command != "ffmpeg" {
			t.Fatalf("want ffmpeg, got %s", first.Command)
		}
		args := first.Args("/tmp/x.wav")
		if !containsString(args, "avfoundation") {
			t.Errorf("darwin args missing avfoundation: %v", args)
		}
		if !containsString(args, "16000") {
			t.Errorf("darwin args missing 16000: %v", args)
		}
		linux := []string{}
		for _, candidate := range RecorderCandidates("linux") {
			linux = append(linux, candidate.Command)
		}
		if !containsString(linux, "arecord") {
			t.Errorf("linux candidates missing arecord: %v", linux)
		}
		windows := []string{}
		for _, candidate := range RecorderCandidates("win32") {
			windows = append(windows, candidate.Command)
		}
		if len(windows) != 1 || windows[0] != "ffmpeg" {
			t.Errorf("want [ffmpeg], got %v", windows)
		}
	})
}

func containsString(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func TestPcmLevel(t *testing.T) {
	t.Run("reports zero for silence and a higher level for louder PCM", func(t *testing.T) {
		silence := make([]byte, 400)
		if got := PcmLevel(silence); got != 0 {
			t.Fatalf("silence level = %v, want 0", got)
		}
		loud := make([]byte, 400)
		for i := 0; i < 200; i++ {
			loud[i*2] = 0x80
			loud[i*2+1] = 0x3e // 16000 little-endian
		}
		if got := PcmLevel(loud); got <= 0.5 {
			t.Fatalf("loud level = %v, want > 0.5", got)
		}
	})
}

func TestTranscribeWavLocalFirst(t *testing.T) {
	wav := []byte("fake")

	t.Run("points to the download command when no local model exists", func(t *testing.T) {
		result := TranscribeWav(VoiceTranscribeDeps{
			Env:             map[string]string{},
			ModelDownloaded: func(string) bool { return false },
		}, wav)
		if result.Error != VoiceLocalHint() {
			t.Errorf("error = %q, want %q", result.Error, VoiceLocalHint())
		}
		if !strings.Contains(result.Error, "tnt voice download sensevoice-small-int8") {
			t.Errorf("error missing download hint: %q", result.Error)
		}
		if !strings.Contains(result.Error, "239 MB") {
			t.Errorf("error missing size: %q", result.Error)
		}
	})

	t.Run("runs the selected local model with the UI locale", func(t *testing.T) {
		var calledWav []byte
		var calledOptions LocalTranscribeOptions
		result := TranscribeWav(VoiceTranscribeDeps{
			Env:             map[string]string{"TNT_VOICE_MODEL": "whisper-tiny-int8"},
			Locale:          "zh-CN",
			ModelDownloaded: func(string) bool { return true },
			LocalTranscribe: func(w []byte, options LocalTranscribeOptions) (TranscribeResult, error) {
				calledWav = w
				calledOptions = options
				return TranscribeResult{Text: "本地转写"}, nil
			},
		}, wav)
		if result.Text != "本地转写" {
			t.Errorf("text = %q, want 本地转写", result.Text)
		}
		if string(calledWav) != string(wav) {
			t.Errorf("wav = %q, want %q", calledWav, wav)
		}
		if calledOptions.ModelID != "whisper-tiny-int8" || calledOptions.Locale != "zh-CN" {
			t.Errorf("options = %+v", calledOptions)
		}
	})

	t.Run("skips the backend when the recording is silent", func(t *testing.T) {
		fetchCalled := false
		localCalled := false
		result := TranscribeWav(VoiceTranscribeDeps{
			Env: map[string]string{},
			FetchFn: func(context.Context, *http.Request) (*http.Response, error) {
				fetchCalled = true
				return jsonResponse(200, `{"text":"should not be called"}`), nil
			},
			LocalTranscribe: func([]byte, LocalTranscribeOptions) (TranscribeResult, error) {
				localCalled = true
				return TranscribeResult{Text: "local"}, nil
			},
			VoiceIsSilent: func([]byte) bool { return true },
		}, wav)
		if result.Text != "" {
			t.Errorf("text = %q, want empty", result.Text)
		}
		if fetchCalled {
			t.Error("fetchFn should not be called")
		}
		if localCalled {
			t.Error("localTranscribe should not be called")
		}
	})

	t.Run("never calls the cloud endpoint unless it is configured", func(t *testing.T) {
		fetchCalled := false
		result := TranscribeWav(VoiceTranscribeDeps{
			Env: map[string]string{},
			FetchFn: func(context.Context, *http.Request) (*http.Response, error) {
				fetchCalled = true
				return jsonResponse(200, `{"text":"hello"}`), nil
			},
			ModelDownloaded: func(string) bool { return true },
			LocalTranscribe: func([]byte, LocalTranscribeOptions) (TranscribeResult, error) {
				return TranscribeResult{Text: "local"}, nil
			},
		}, wav)
		if result.Text != "local" {
			t.Errorf("text = %q, want local", result.Text)
		}
		if fetchCalled {
			t.Error("fetchFn should not be called")
		}
	})

	t.Run("uses a user-configured BYO endpoint with its own key only", func(t *testing.T) {
		var seenURL string
		var seenAuthorization string
		var formModel string
		result := TranscribeWav(VoiceTranscribeDeps{
			Env: map[string]string{
				"TNT_TRANSCRIPTION_API_BASE": "https://stt.example.test/v1",
				"TNT_TRANSCRIPTION_API_KEY":  "byo-secret",
			},
			FetchFn: func(_ context.Context, req *http.Request) (*http.Response, error) {
				seenURL = req.URL.String()
				seenAuthorization = req.Header.Get("Authorization")
				body, _ := io.ReadAll(req.Body)
				for _, part := range strings.Split(string(body), "\r\n") {
					if strings.HasPrefix(part, "whisper-") {
						formModel = strings.TrimSpace(part)
					}
				}
				return jsonResponse(200, `{"text":"hello"}`), nil
			},
			ModelDownloaded: func(string) bool { return false },
		}, wav)
		if result.Text != "hello" {
			t.Errorf("text = %q, want hello (error %q)", result.Text, result.Error)
		}
		if seenURL != "https://stt.example.test/v1/audio/transcriptions" {
			t.Errorf("url = %q", seenURL)
		}
		if seenAuthorization != "Bearer byo-secret" {
			t.Errorf("authorization = %q", seenAuthorization)
		}
		if formModel != "whisper-1" {
			t.Errorf("form model = %q, want whisper-1", formModel)
		}
	})

	t.Run("rejects oversize recordings with a clear error", func(t *testing.T) {
		result := TranscribeWav(VoiceTranscribeDeps{
			Env:             map[string]string{},
			ModelDownloaded: func(string) bool { return false },
			MaxBytes:        3,
		}, wav)
		if !strings.Contains(result.Error, "too large") {
			t.Errorf("error = %q, want too large", result.Error)
		}
	})

	t.Run("times out a hung local transcription instead of hanging forever", func(t *testing.T) {
		blocker := make(chan struct{})
		t.Cleanup(func() { close(blocker) })
		result := TranscribeWav(VoiceTranscribeDeps{
			Env:             map[string]string{},
			ModelDownloaded: func(string) bool { return true },
			LocalTranscribe: func([]byte, LocalTranscribeOptions) (TranscribeResult, error) {
				<-blocker
				return TranscribeResult{}, nil
			},
			TimeoutMs: 20,
		}, wav)
		if !strings.Contains(result.Error, "timed out") {
			t.Errorf("error = %q, want timed out", result.Error)
		}
	})

	t.Run("surfaces a local transcription failure instead of falling back to the cloud", func(t *testing.T) {
		fetchCalled := false
		result := TranscribeWav(VoiceTranscribeDeps{
			Env: map[string]string{},
			FetchFn: func(context.Context, *http.Request) (*http.Response, error) {
				fetchCalled = true
				return jsonResponse(200, `{"text":"cloud"}`), nil
			},
			ModelDownloaded: func(string) bool { return true },
			LocalTranscribe: func([]byte, LocalTranscribeOptions) (TranscribeResult, error) {
				return TranscribeResult{}, errors.New("model load failed")
			},
		}, wav)
		if !strings.Contains(result.Error, "Local transcription failed") {
			t.Errorf("error = %q, want Local transcription failed", result.Error)
		}
		if fetchCalled {
			t.Error("fetchFn should not be called")
		}
	})

	t.Run("passes an abort signal (timeout) to the BYO transcription endpoint", func(t *testing.T) {
		hasDeadline := false
		result := TranscribeWav(VoiceTranscribeDeps{
			Env: map[string]string{"TNT_TRANSCRIPTION_API_BASE": "https://example.test/v1"},
			FetchFn: func(ctx context.Context, req *http.Request) (*http.Response, error) {
				_, hasDeadline = ctx.Deadline()
				return jsonResponse(200, `{"text":"hello"}`), nil
			},
		}, wav)
		if result.Text != "hello" {
			t.Errorf("text = %q, want hello", result.Text)
		}
		if !hasDeadline {
			t.Error("request context should carry a deadline")
		}
	})
}

func TestVoiceLocalHintFormat(t *testing.T) {
	hint := VoiceLocalHint()
	if !strings.Contains(hint, "tnt voice download sensevoice-small-int8") || !strings.Contains(hint, "239 MB") {
		t.Fatalf("unexpected hint: %q", hint)
	}
}
