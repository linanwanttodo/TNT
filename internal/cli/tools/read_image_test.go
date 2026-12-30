// 文件用途：Read 读图片测试：返回图片内容、超大图片拒绝、文本保持文本、EXIF 方向说明与自动旋转。
//
// 来源：extensions/cli/src/tools/readImage.test.ts
package tools_test

import (
	"encoding/base64"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

type t247ImageRunner struct {
	output []byte
}

func (r t247ImageRunner) Run(_ string, _ []string, _ []byte) ([]byte, error) {
	return r.output, nil
}

func t247OrientedJpeg(orientation uint16) []byte {
	tiff := make([]byte, 26)
	copy(tiff, "MM")
	binary.BigEndian.PutUint16(tiff[2:], 42)
	binary.BigEndian.PutUint32(tiff[4:], 8)
	binary.BigEndian.PutUint16(tiff[8:], 1)
	binary.BigEndian.PutUint16(tiff[10:], 0x0112)
	binary.BigEndian.PutUint16(tiff[12:], 3)
	binary.BigEndian.PutUint32(tiff[14:], 1)
	binary.BigEndian.PutUint16(tiff[18:], orientation)
	payload := append([]byte("Exif\x00\x00"), tiff...)
	segment := make([]byte, 4)
	segment[0] = 0xff
	segment[1] = 0xe1
	binary.BigEndian.PutUint16(segment[2:], uint16(len(payload)+2))
	out := []byte{0xff, 0xd8}
	out = append(out, segment...)
	out = append(out, payload...)
	out = append(out, 0xff, 0xd9)
	return out
}

func t247Png(width, height int) []byte {
	buffer := make([]byte, 24)
	copy(buffer, []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a})
	copy(buffer[12:], "IHDR")
	binary.BigEndian.PutUint32(buffer[16:], uint32(width))
	binary.BigEndian.PutUint32(buffer[20:], uint32(height))
	return buffer
}

func TestT247ReadImage(t *testing.T) {
	previousRunner := tools.ImageCompressionDeps.Runner
	previousHasCommand := tools.ImageCompressionDeps.HasCommand
	t.Cleanup(func() {
		tools.ImageCompressionDeps.Runner = previousRunner
		tools.ImageCompressionDeps.HasCommand = previousHasCommand
	})

	t.Run("returns the bytes as image content instead of text", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(dir, "shot.png")
		bytes := t247Png(800, 600)
		if err := os.WriteFile(file, bytes, 0o644); err != nil {
			t.Fatal(err)
		}
		result, err := t247ReadText(t, map[string]any{"filepath": file})
		if err != nil {
			t.Fatal(err)
		}
		_ = result
		read := t247FindTool(t, "Read")
		raw, err := read.Run(map[string]any{"filepath": file}, &tools.ToolRunContext{ParallelToolCallCount: 1})
		if err != nil {
			t.Fatal(err)
		}
		structured, ok := raw.(tools.ToolResult)
		if !ok {
			t.Fatalf("expected a structured ToolResult, got %#v", raw)
		}
		want := base64.StdEncoding.EncodeToString(bytes)
		if len(structured.Images) != 1 || structured.Images[0].MimeType != "image/png" || structured.Images[0].Data != want {
			t.Fatalf("images = %#v", structured.Images)
		}
		if !strings.Contains(structured.Content, "image/png") {
			t.Fatalf("content = %q", structured.Content)
		}
	})

	t.Run("refuses an image too large for an inline request", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(dir, "huge.png")
		if err := os.WriteFile(file, make([]byte, 3*1024*1024+1), 0o644); err != nil {
			t.Fatal(err)
		}
		result, err := t247ReadText(t, map[string]any{"filepath": file})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(result, "too large") {
			t.Fatalf("result %q does not mention too large", result)
		}
		if !strings.Contains(result, "3.0 MB") && !strings.Contains(result, "3 MB") {
			t.Fatalf("result %q does not mention 3 MB", result)
		}
	})

	t.Run("keeps text files as text", func(t *testing.T) {
		dir := t.TempDir()
		file := filepath.Join(dir, "note.txt")
		if err := os.WriteFile(file, []byte("hello\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		result, err := t247ReadText(t, map[string]any{"filepath": file})
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(result, "hello") {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("describes EXIF orientation when no image processor is available", func(t *testing.T) {
		tools.ImageCompressionDeps.HasCommand = func(string) bool { return false }
		dir := t.TempDir()
		file := filepath.Join(dir, "rotated.jpg")
		bytes := t247OrientedJpeg(6)
		if err := os.WriteFile(file, bytes, 0o644); err != nil {
			t.Fatal(err)
		}
		read := t247FindTool(t, "Read")
		raw, err := read.Run(map[string]any{"filepath": file}, &tools.ToolRunContext{ParallelToolCallCount: 1})
		if err != nil {
			t.Fatal(err)
		}
		structured, ok := raw.(tools.ToolResult)
		if !ok {
			t.Fatalf("expected a structured ToolResult, got %#v", raw)
		}
		want := base64.StdEncoding.EncodeToString(bytes)
		if len(structured.Images) != 1 || structured.Images[0].MimeType != "image/jpeg" || structured.Images[0].Data != want {
			t.Fatalf("images = %#v", structured.Images)
		}
		if !strings.Contains(structured.Content, "EXIF orientation is 6") {
			t.Fatalf("content = %q", structured.Content)
		}
	})

	t.Run("auto-orients a rotated JPEG before returning the bytes", func(t *testing.T) {
		upright := t247OrientedJpeg(1)
		tools.ImageCompressionDeps.HasCommand = func(string) bool { return true }
		tools.ImageCompressionDeps.Runner = t247ImageRunner{output: upright}
		dir := t.TempDir()
		file := filepath.Join(dir, "rotated.jpg")
		if err := os.WriteFile(file, t247OrientedJpeg(6), 0o644); err != nil {
			t.Fatal(err)
		}
		read := t247FindTool(t, "Read")
		raw, err := read.Run(map[string]any{"filepath": file}, &tools.ToolRunContext{ParallelToolCallCount: 1})
		if err != nil {
			t.Fatal(err)
		}
		structured, ok := raw.(tools.ToolResult)
		if !ok {
			t.Fatalf("expected a structured ToolResult, got %#v", raw)
		}
		want := base64.StdEncoding.EncodeToString(upright)
		if len(structured.Images) != 1 || structured.Images[0].MimeType != "image/jpeg" || structured.Images[0].Data != want {
			t.Fatalf("images = %#v", structured.Images)
		}
		if !strings.Contains(structured.Content, "Auto-oriented from EXIF orientation 6") {
			t.Fatalf("content = %q", structured.Content)
		}
	})
}
