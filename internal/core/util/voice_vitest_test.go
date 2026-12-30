// WAV 解码、静音检测与语音模型目录测试。
//
// 来源：core/util/voice.vitest.ts
package util

import (
	"encoding/base64"
	"encoding/binary"
	"math"
	"strings"
	"testing"
)

// makeWav 生成 16kHz 单声道 16-bit WAV，并在 data 前插入 LIST chunk。
func makeWav(samples []float32) []byte {
	data := make([]byte, len(samples)*2)
	for i, value := range samples {
		scaled := math.Round(float64(value) * 32767)
		clamped := int(math.Max(-32768, math.Min(32767, scaled)))
		binary.LittleEndian.PutUint16(data[i*2:], uint16(int16(clamped)))
	}
	list := []byte("LIST\x04\x00\x00\x00INFO")
	fmtChunk := make([]byte, 24)
	copy(fmtChunk[0:4], "fmt ")
	binary.LittleEndian.PutUint32(fmtChunk[4:], 16)
	binary.LittleEndian.PutUint16(fmtChunk[8:], 1)
	binary.LittleEndian.PutUint16(fmtChunk[10:], 1)
	binary.LittleEndian.PutUint32(fmtChunk[12:], 16000)
	binary.LittleEndian.PutUint32(fmtChunk[16:], 32000)
	binary.LittleEndian.PutUint16(fmtChunk[20:], 2)
	binary.LittleEndian.PutUint16(fmtChunk[22:], 16)
	header := make([]byte, 12)
	copy(header[0:4], "RIFF")
	binary.LittleEndian.PutUint32(header[4:], uint32(4+len(fmtChunk)+len(list)+8+len(data)))
	copy(header[8:12], "WAVE")
	dataHeader := make([]byte, 8)
	copy(dataHeader[0:4], "data")
	binary.LittleEndian.PutUint32(dataHeader[4:], uint32(len(data)))
	out := append([]byte{}, header...)
	out = append(out, fmtChunk...)
	out = append(out, list...)
	out = append(out, dataHeader...)
	out = append(out, data...)
	return out
}

func b64(bytes []byte) string { return base64.StdEncoding.EncodeToString(bytes) }

func TestDecodeWav(t *testing.T) {
	t.Run("reads 16-bit mono PCM past a non-standard chunk", func(t *testing.T) {
		decoded := DecodeWav(b64(makeWav([]float32{0, 0.5, -0.5, 0.25})))
		if decoded == nil {
			t.Fatal("want decoded wav")
		}
		if decoded.SampleRate != 16000 {
			t.Fatalf("want sample rate 16000, got %d", decoded.SampleRate)
		}
		if len(decoded.Samples) != 4 {
			t.Fatalf("want 4 samples, got %d", len(decoded.Samples))
		}
		if math.Abs(float64(decoded.Samples[1])-0.5) > 0.001 {
			t.Fatalf("want sample[1] ~0.5, got %v", decoded.Samples[1])
		}
	})

	t.Run("survives a truncated chunk header without reading past the end", func(t *testing.T) {
		wav := makeWav([]float32{0, 0.5, -0.5, 0.25})
		// LIST chunk 声明长度远大于文件。
		binary.LittleEndian.PutUint32(wav[36+4:], 0x7fffffff)
		if decoded := DecodeWav(b64(wav)); decoded != nil {
			t.Fatal("want nil for truncated chunk")
		}
	})

	t.Run("returns null for non-WAV input", func(t *testing.T) {
		if decoded := DecodeWav(b64([]byte("fake"))); decoded != nil {
			t.Fatal("want nil for fake input")
		}
		if stats := WavSpeechStats(b64([]byte("fake"))); stats != nil {
			t.Fatal("want nil stats for fake input")
		}
	})
}

func TestSilenceDetection(t *testing.T) {
	t.Run("flags digital silence and sub-threshold noise", func(t *testing.T) {
		silentStats := WavSpeechStats(b64(makeWav(make([]float32, 16000))))
		if silentStats == nil || !IsLikelySilent(*silentStats) {
			t.Fatal("want digital silence flagged")
		}
		quietSamples := make([]float32, 16000)
		for i := range quietSamples {
			quietSamples[i] = 0.0005
		}
		quietStats := WavSpeechStats(b64(makeWav(quietSamples)))
		if quietStats == nil || !IsLikelySilent(*quietStats) {
			t.Fatal("want sub-threshold noise flagged")
		}
	})

	t.Run("keeps speech-level audio", func(t *testing.T) {
		tone := make([]float32, 16000)
		for i := range tone {
			tone[i] = float32(0.1 * math.Sin(2*math.Pi*440*float64(i)/16000))
		}
		stats := WavSpeechStats(b64(makeWav(tone)))
		if stats == nil {
			t.Fatal("want stats")
		}
		if math.Abs(stats.DurationSeconds-1) > 0.01 {
			t.Fatalf("want ~1s duration, got %v", stats.DurationSeconds)
		}
		if IsLikelySilent(*stats) {
			t.Fatal("want speech-level audio kept")
		}
	})

	t.Run("flags clips shorter than the minimum duration", func(t *testing.T) {
		if !IsLikelySilent(SpeechStats{DurationSeconds: 0.1, RMS: 0.2}) {
			t.Fatal("want short clip flagged")
		}
	})
}

func TestVoiceModelCatalog(t *testing.T) {
	t.Run("labels each entry with its real model family", func(t *testing.T) {
		models := ListVoiceModels()
		var recommended string
		for _, model := range models {
			if strings.Contains(model.Label, "SenseVoice") || strings.Contains(model.Label, "Nemotron 3.5") {
				t.Fatalf("unexpected model label %q", model.Label)
			}
			if model.Recommended {
				recommended = model.ID
			}
		}
		if recommended != "Xenova/whisper-base" {
			t.Fatalf("want recommended Xenova/whisper-base, got %q", recommended)
		}
	})
}
