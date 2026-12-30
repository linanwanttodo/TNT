// 截图压缩与图片方向纠正测试。
//
// 来源：core/tools/imageCompression.vitest.ts
package tools

import (
	"bytes"
	"encoding/binary"
	"strconv"
	"strings"
	"testing"
)

func pngBuffer(width, height, size int) []byte {
	if size < 24 {
		size = 24
	}
	header := make([]byte, 24)
	copy(header[0:8], []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a})
	copy(header[12:16], "IHDR")
	binary.BigEndian.PutUint32(header[16:20], uint32(width))
	binary.BigEndian.PutUint32(header[20:24], uint32(height))
	return append(header, make([]byte, size-24)...)
}

type fakeCommandCall struct {
	file  string
	args  []string
	input []byte
}

type fakeImageRunner struct {
	calls     []fakeCommandCall
	pngBytes  int
	jpegBytes int
}

func (f *fakeImageRunner) Run(file string, args []string, input []byte) ([]byte, error) {
	f.calls = append(f.calls, fakeCommandCall{file: file, args: args, input: input})
	width, height := 0, 0
	for index, arg := range args {
		if arg == "-resize" && index+1 < len(args) {
			parts := strings.Split(args[index+1], "x")
			width, _ = strconv.Atoi(parts[0])
			if len(parts) > 1 {
				height, _ = strconv.Atoi(parts[1])
			}
		}
	}
	size := f.pngBytes
	if size == 0 {
		size = 24
	}
	isJPEG := false
	for _, arg := range args {
		if arg == "jpeg:-" {
			isJPEG = true
		}
	}
	if isJPEG {
		size = f.jpegBytes
		if size == 0 {
			size = 300
		}
	}
	return pngBuffer(width, height, size), nil
}

func withImageDeps(t *testing.T, runner ImageCommandRunner, hasCommand func(string) bool) {
	t.Helper()
	previous := ImageCompressionDeps
	ImageCompressionDeps.Runner = runner
	ImageCompressionDeps.HasCommand = hasCommand
	t.Cleanup(func() { ImageCompressionDeps = previous })
}

func TestCompressScreenshot(t *testing.T) {
	alwaysHas := func(string) bool { return true }

	t.Run("leaves an image that already fits untouched", func(t *testing.T) {
		runner := &fakeImageRunner{}
		withImageDeps(t, runner, alwaysHas)
		image := pngBuffer(1000, 800, 24)

		result, err := CompressScreenshot(image)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Width != 1000 || result.Height != 800 || result.MimeType != "image/png" || result.Resized {
			t.Fatalf("unexpected result %+v", result)
		}
		if &result.Buffer[0] != &image[0] {
			t.Fatal("expected original buffer to be reused")
		}
		if len(runner.calls) != 0 {
			t.Fatalf("expected no commands, got %d", len(runner.calls))
		}
	})

	t.Run("shrinks the longest edge and preserves the aspect ratio", func(t *testing.T) {
		runner := &fakeImageRunner{}
		withImageDeps(t, runner, alwaysHas)
		limits := DefaultImageLimits
		limits.MaxWidth = 200
		limits.MaxHeight = 200

		result, err := CompressScreenshot(pngBuffer(400, 200, 24), limits)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Width != 200 || result.Height != 100 || result.MimeType != "image/png" || !result.Resized {
			t.Fatalf("unexpected result %+v", result)
		}
		if len(runner.calls) == 0 {
			t.Fatal("expected a command")
		}
		call := runner.calls[0]
		if call.file != "magick" {
			t.Fatalf("expected magick, got %q", call.file)
		}
		expectedArgs := []string{"png:-", "-resize", "200x100", "png:-"}
		if len(call.args) != len(expectedArgs) {
			t.Fatalf("expected args %v, got %v", expectedArgs, call.args)
		}
		for index := range expectedArgs {
			if call.args[index] != expectedArgs[index] {
				t.Fatalf("expected args %v, got %v", expectedArgs, call.args)
			}
		}
		if call.input == nil {
			t.Fatal("expected input bytes")
		}
	})

	t.Run("clamps the taller edge too", func(t *testing.T) {
		runner := &fakeImageRunner{}
		withImageDeps(t, runner, alwaysHas)
		result, err := CompressScreenshot(pngBuffer(1000, 4000, 24), DefaultImageLimits)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Width != 500 || result.Height != 2000 {
			t.Fatalf("expected 500x2000, got %dx%d", result.Width, result.Height)
		}
	})

	t.Run("falls back to jpeg when the png is still over the payload cap", func(t *testing.T) {
		runner := &fakeImageRunner{pngBytes: 900, jpegBytes: 300}
		withImageDeps(t, runner, alwaysHas)
		limits := DefaultImageLimits
		limits.MaxWidth = 200
		limits.MaxBytes = 500

		result, err := CompressScreenshot(pngBuffer(400, 200, 24), limits)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.MimeType != "image/jpeg" || result.Width != 200 || result.Height != 100 || !result.Resized {
			t.Fatalf("unexpected result %+v", result)
		}
		var jpegArgs []string
		for _, call := range runner.calls {
			for _, arg := range call.args {
				if arg == "jpeg:-" {
					jpegArgs = call.args
				}
			}
		}
		if jpegArgs == nil {
			t.Fatal("expected a jpeg call")
		}
		foundQuality := false
		foundAmount := false
		for index, arg := range jpegArgs {
			if arg == "-quality" {
				foundQuality = true
				if index+1 < len(jpegArgs) && jpegArgs[index+1] == "80" {
					foundAmount = true
				}
			}
		}
		if !foundQuality || !foundAmount {
			t.Fatalf("expected -quality 80, got %v", jpegArgs)
		}
	})

	t.Run("uses convert when magick is not installed", func(t *testing.T) {
		runner := &fakeImageRunner{}
		withImageDeps(t, runner, func(name string) bool { return name == "convert" })
		limits := DefaultImageLimits
		limits.MaxWidth = 200
		limits.MaxHeight = 200
		if _, err := CompressScreenshot(pngBuffer(400, 200, 24), limits); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(runner.calls) == 0 || runner.calls[0].file != "convert" {
			t.Fatalf("expected convert, got %+v", runner.calls)
		}
	})

	t.Run("keeps a moderately large capture when no resizer is available", func(t *testing.T) {
		withImageDeps(t, &fakeImageRunner{}, func(string) bool { return false })
		limits := DefaultImageLimits
		limits.MaxWidth = 100
		result, err := CompressScreenshot(pngBuffer(4000, 3000, 24), limits)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Width != 4000 || result.Height != 3000 || result.Resized {
			t.Fatalf("unexpected result %+v", result)
		}
	})

	t.Run("names the missing tool when the capture is too large to attach", func(t *testing.T) {
		withImageDeps(t, &fakeImageRunner{}, func(string) bool { return false })
		limits := DefaultImageLimits
		limits.MaxWidth = 100
		_, err := CompressScreenshot(pngBuffer(4000, 3000, 7*1024*1024), limits)
		if err == nil || !strings.Contains(err.Error(), "ImageMagick") {
			t.Fatalf("expected ImageMagick error, got %v", err)
		}
	})

	t.Run("rejects bytes that are not a PNG", func(t *testing.T) {
		withImageDeps(t, &fakeImageRunner{}, alwaysHas)
		if _, err := CompressScreenshot(make([]byte, 30)); err == nil || !strings.Contains(err.Error(), "PNG") {
			t.Fatalf("expected PNG error, got %v", err)
		}
	})
}

func TestPngSize(t *testing.T) {
	width, height, err := PngSize(pngBuffer(1280, 720, 24))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if width != 1280 || height != 720 {
		t.Fatalf("expected 1280x720, got %dx%d", width, height)
	}
}

func orientedJPEG(orientation uint16) []byte {
	tiff := make([]byte, 26)
	copy(tiff[0:2], "MM")
	binary.BigEndian.PutUint16(tiff[2:4], 42)
	binary.BigEndian.PutUint32(tiff[4:8], 8)
	binary.BigEndian.PutUint16(tiff[8:10], 1)
	binary.BigEndian.PutUint16(tiff[10:12], 0x0112)
	binary.BigEndian.PutUint16(tiff[12:14], 3)
	binary.BigEndian.PutUint32(tiff[14:18], 1)
	binary.BigEndian.PutUint16(tiff[18:20], orientation)
	payload := append([]byte("Exif\x00\x00"), tiff...)
	segment := make([]byte, 4)
	segment[0] = 0xff
	segment[1] = 0xe1
	binary.BigEndian.PutUint16(segment[2:4], uint16(len(payload)+2))
	out := []byte{0xff, 0xd8}
	out = append(out, segment...)
	out = append(out, payload...)
	return append(out, 0xff, 0xd9)
}

func TestAutoOrientImage(t *testing.T) {
	alwaysHas := func(string) bool { return true }

	t.Run("leaves upright images alone without invoking a tool", func(t *testing.T) {
		runner := &fakeImageRunner{}
		withImageDeps(t, runner, alwaysHas)
		image := orientedJPEG(1)

		result, err := AutoOrientImage(image)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Orientation != 1 || result.Corrected || result.Note != "" {
			t.Fatalf("unexpected result %+v", result)
		}
		if !bytes.Equal(result.Buffer, image) {
			t.Fatal("expected original buffer")
		}
		if len(runner.calls) != 0 {
			t.Fatalf("expected no commands, got %d", len(runner.calls))
		}
	})

	t.Run("rewrites rotated JPEGs with ImageMagick -auto-orient", func(t *testing.T) {
		type callRecord struct {
			file string
			args []string
		}
		calls := []callRecord{}
		runner := imageRunnerFunc(func(file string, args []string, _ []byte) ([]byte, error) {
			calls = append(calls, callRecord{file: file, args: args})
			return orientedJPEG(1), nil
		})
		withImageDeps(t, runner, alwaysHas)
		image := orientedJPEG(6)

		result, err := AutoOrientImage(image)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !result.Corrected || result.Orientation != 6 {
			t.Fatalf("unexpected result %+v", result)
		}
		if len(calls) == 0 {
			t.Fatal("expected a command")
		}
		expected := []string{"magick", "jpeg:-", "-auto-orient", "-quality", "92", "jpeg:-"}
		actual := append([]string{calls[0].file}, calls[0].args...)
		if len(actual) != len(expected) {
			t.Fatalf("expected %v, got %v", expected, actual)
		}
		for index := range expected {
			if actual[index] != expected[index] {
				t.Fatalf("expected %v, got %v", expected, actual)
			}
		}
		if bytes.Equal(result.Buffer, image) {
			t.Fatal("expected rewritten buffer")
		}
	})

	t.Run("falls back to an orientation note when ImageMagick is missing", func(t *testing.T) {
		withImageDeps(t, &fakeImageRunner{}, func(string) bool { return false })
		image := orientedJPEG(6)

		result, err := AutoOrientImage(image)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Corrected || !bytes.Equal(result.Buffer, image) {
			t.Fatalf("unexpected result %+v", result)
		}
		if !strings.Contains(result.Note, "EXIF orientation is 6") {
			t.Fatalf("unexpected note %q", result.Note)
		}
	})

	t.Run("falls back to an orientation note when the tool fails", func(t *testing.T) {
		runner := imageRunnerFunc(func(string, []string, []byte) ([]byte, error) {
			return nil, errTest("not an image")
		})
		withImageDeps(t, runner, alwaysHas)
		image := orientedJPEG(8)

		result, err := AutoOrientImage(image)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Corrected || !strings.Contains(result.Note, "EXIF orientation is 8") {
			t.Fatalf("unexpected result %+v", result)
		}
	})

	t.Run("passes non-JPEG bytes through untouched", func(t *testing.T) {
		image := pngBuffer(10, 10, 24)
		result, err := AutoOrientImage(image)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result.Orientation != 1 || result.Corrected || !bytes.Equal(result.Buffer, image) {
			t.Fatalf("unexpected result %+v", result)
		}
	})
}

type imageRunnerFunc func(file string, args []string, input []byte) ([]byte, error)

func (f imageRunnerFunc) Run(file string, args []string, input []byte) ([]byte, error) {
	return f(file, args, input)
}

type errTest string

func (e errTest) Error() string { return string(e) }
