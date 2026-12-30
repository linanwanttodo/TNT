// 本地转写运行时不可用时的错误提示测试：要如实报错并指出可配置的远端转写。
package voice

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testSpeechWav() []byte {
	const sampleRate = 16000
	samples := make([]int16, sampleRate)
	for i := range samples {
		samples[i] = int16(8000 * (1 - 2*(i%2)))
	}
	dataLen := 44 + len(samples)*2
	data := make([]byte, 44)
	copy(data[0:4], "RIFF")
	binary.LittleEndian.PutUint32(data[4:8], uint32(dataLen-8))
	copy(data[8:12], "WAVE")
	copy(data[12:16], "fmt ")
	binary.LittleEndian.PutUint32(data[16:20], 16)
	binary.LittleEndian.PutUint16(data[20:22], 1)
	binary.LittleEndian.PutUint16(data[22:24], 1)
	binary.LittleEndian.PutUint32(data[24:28], sampleRate)
	binary.LittleEndian.PutUint32(data[28:32], sampleRate*2)
	binary.LittleEndian.PutUint16(data[32:34], 2)
	binary.LittleEndian.PutUint16(data[34:36], 16)
	copy(data[36:40], "data")
	binary.LittleEndian.PutUint32(data[40:44], uint32(len(samples)*2))
	var buf bytes.Buffer
	buf.Write(data)
	for _, sample := range samples {
		_ = binary.Write(&buf, binary.LittleEndian, sample)
	}
	return buf.Bytes()
}

func TestTranscribeLocalHintsRemoteWhenRuntimeUnavailable(t *testing.T) {
	global := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", global)
	modelDir := filepath.Join(global, "models", "voice", "whisper-tiny-int8")
	if err := os.MkdirAll(modelDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"tiny-encoder.int8.onnx", "tiny-decoder.int8.onnx", "tiny-tokens.txt"} {
		if err := os.WriteFile(filepath.Join(modelDir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	result := TranscribeLocal(testSpeechWav(), LocalTranscribeOptions{ModelID: "whisper-tiny-int8", Locale: "zh"})
	if result.Error == "" {
		t.Fatal("expected an error when the local runtime is unavailable")
	}
	if !strings.Contains(result.Error, "Local transcription failed") {
		t.Fatalf("error = %q, want Local transcription failed prefix", result.Error)
	}
	if !strings.Contains(result.Error, "TNT_TRANSCRIPTION_API_BASE") {
		t.Fatalf("error = %q, missing remote transcription hint", result.Error)
	}
}
