// 截图/图片压缩：按 provider 的安全尺寸与编码大小限制缩放，必要时把 PNG 换成 JPEG；
// 带 EXIF 方向的 JPEG 先用 ImageMagick -auto-orient 转正，缺工具时返回方向说明。
//
// 来源：core/tools/imageCompression.ts
package tools

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ImageLimits 是图片压缩限制。
type ImageLimits struct {
	MaxWidth  int
	MaxHeight int
	// MaxBytes 限制 base64 负载大小，这是 provider 衡量的值。
	MaxBytes    float64
	JpegQuality int
}

// DefaultImageLimits 是参考实现的默认值：provider 安全的尺寸与编码大小。
var DefaultImageLimits = ImageLimits{
	MaxWidth:    2000,
	MaxHeight:   2000,
	MaxBytes:    4.5 * 1024 * 1024,
	JpegQuality: 80,
}

// CompressedImage 是压缩后的图片。
type CompressedImage struct {
	Buffer   []byte
	MimeType string
	Width    int
	Height   int
	Resized  bool
}

// OrientedImage 是方向纠正后的图片。
type OrientedImage struct {
	Buffer      []byte
	Orientation ExifOrientation
	// Corrected 为真表示像素已按方向标签重写。
	Corrected bool
	// Note 是像素无法纠正时给模型的说明。
	Note string
}

// ImageCommandRunner 对应 computerDriver 的 CommandRunner：不带 shell 运行二进制并返回 stdout。
type ImageCommandRunner interface {
	Run(file string, args []string, input []byte) ([]byte, error)
}

// imageExecRunner 是默认的 ImageCommandRunner。
type imageExecRunner struct{}

func (imageExecRunner) Run(file string, args []string, input []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, file, args...)
	if input != nil {
		command.Stdin = bytes.NewReader(input)
	}
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("%s failed: %s", filepath.Base(file), err.Error()))
		}
		return nil, util.NewTntError(util.TntErrorReasonUnspecified, fmt.Sprintf("%s failed: %s", filepath.Base(file), detail))
	}
	return stdout.Bytes(), nil
}

func imageCommandExists(command string) bool {
	_, err := exec.LookPath(command)
	return err == nil
}

// ImageCompressionDeps 允许替换命令执行器与命令探测（测试与跨平台集成用）。
var ImageCompressionDeps = struct {
	Runner     ImageCommandRunner
	HasCommand func(command string) bool
}{
	Runner:     imageExecRunner{},
	HasCommand: imageCommandExists,
}

// PngSize 从 PNG 头读取宽高，不需要额外二进制。
func PngSize(buffer []byte) (int, int, error) {
	isPNG := len(buffer) >= 24 &&
		bytes.Equal(buffer[0:8], []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}) &&
		string(buffer[12:16]) == "IHDR"
	if !isPNG {
		return 0, 0, util.NewTntError(util.TntErrorReasonUnspecified, "The screen capture did not return a PNG image.")
	}
	return int(binary.BigEndian.Uint32(buffer[16:20])), int(binary.BigEndian.Uint32(buffer[20:24])), nil
}

func base64Size(buffer []byte) float64 {
	return float64((len(buffer) + 2) / 3 * 4)
}

func fitWithin(width, height, maxWidth, maxHeight int) (int, int) {
	targetWidth := width
	targetHeight := height
	if targetWidth > maxWidth {
		targetHeight = int(math.Round(float64(targetHeight*maxWidth) / float64(targetWidth)))
		targetWidth = maxWidth
	}
	if targetHeight > maxHeight {
		targetWidth = int(math.Round(float64(targetWidth*maxHeight) / float64(targetHeight)))
		targetHeight = maxHeight
	}
	if targetWidth < 1 {
		targetWidth = 1
	}
	if targetHeight < 1 {
		targetHeight = 1
	}
	return targetWidth, targetHeight
}

func convertTool() string {
	if ImageCompressionDeps.HasCommand("magick") {
		return "magick"
	}
	if ImageCompressionDeps.HasCommand("convert") {
		return "convert"
	}
	return ""
}

func encodeImage(tool string, input []byte, targetWidth, targetHeight int, format string, quality *int) ([]byte, error) {
	args := []string{"png:-", "-resize", fmt.Sprintf("%dx%d", targetWidth, targetHeight)}
	if quality != nil {
		args = append(args, "-quality", fmt.Sprintf("%d", *quality))
	}
	args = append(args, format+":-")
	return ImageCompressionDeps.Runner.Run(tool, args, input)
}

// AutoOrientImage 在图片进入视觉模型前转正：方向 1 或非 JPEG 原样通过；带旋转的 JPEG
// 在 ImageMagick 存在时重写像素，否则保留原字节并给出模型需要应用的变换说明。
func AutoOrientImage(buffer []byte) (OrientedImage, error) {
	orientation := ReadExifOrientation(buffer)
	if orientation == 1 {
		return OrientedImage{Buffer: buffer, Orientation: orientation, Corrected: false}, nil
	}
	if tool := convertTool(); tool != "" {
		rotated, err := ImageCompressionDeps.Runner.Run(tool, []string{"jpeg:-", "-auto-orient", "-quality", "92", "jpeg:-"}, buffer)
		if err == nil && len(rotated) > 0 && ReadExifOrientation(rotated) == 1 && rotated[0] == 0xff && rotated[1] == 0xd8 {
			return OrientedImage{Buffer: rotated, Orientation: orientation, Corrected: true}, nil
		}
	}
	return OrientedImage{
		Buffer:      buffer,
		Orientation: orientation,
		Corrected:   false,
		Note:        ExifOrientationNote(orientation),
	}, nil
}

// CompressScreenshot 先缩小最长边，再仅在编码负载仍过大时把 PNG 换成 JPEG（文字在 PNG 中最清晰）。
func CompressScreenshot(buffer []byte, limits ...ImageLimits) (CompressedImage, error) {
	activeLimits := DefaultImageLimits
	if len(limits) > 0 {
		activeLimits = limits[0]
	}
	width, height, err := PngSize(buffer)
	if err != nil {
		return CompressedImage{}, err
	}
	fitsDimensions := width <= activeLimits.MaxWidth && height <= activeLimits.MaxHeight
	if fitsDimensions && base64Size(buffer) < activeLimits.MaxBytes {
		return CompressedImage{Buffer: buffer, MimeType: "image/png", Width: width, Height: height, Resized: false}, nil
	}

	tool := convertTool()
	targetWidth, targetHeight := fitWithin(width, height, activeLimits.MaxWidth, activeLimits.MaxHeight)
	if tool == "" {
		// 没有缩放工具时，只要低于模型管线硬上限仍可展示；否则说明需要安装什么。
		if base64Size(buffer) < 8*1024*1024 {
			return CompressedImage{Buffer: buffer, MimeType: "image/png", Width: width, Height: height, Resized: false}, nil
		}
		return CompressedImage{}, util.NewTntError(
			util.TntErrorReasonUnspecified,
			"The screenshot is too large to attach. Install ImageMagick (magick or convert) so it can be downscaled.",
		)
	}

	png := buffer
	if !fitsDimensions {
		encoded, err := encodeImage(tool, buffer, targetWidth, targetHeight, "png", nil)
		if err != nil {
			return CompressedImage{}, err
		}
		png = encoded
	}
	if base64Size(png) < activeLimits.MaxBytes {
		return CompressedImage{
			Buffer:   png,
			MimeType: "image/png",
			Width:    targetWidth,
			Height:   targetHeight,
			Resized:  !fitsDimensions,
		}, nil
	}

	smallest := png
	smallestIsPNG := true
	for _, quality := range []int{activeLimits.JpegQuality, 70, 55, 40} {
		qualityValue := quality
		jpeg, err := encodeImage(tool, png, targetWidth, targetHeight, "jpeg", &qualityValue)
		if err != nil {
			return CompressedImage{}, err
		}
		if base64Size(jpeg) < activeLimits.MaxBytes {
			return CompressedImage{
				Buffer:   jpeg,
				MimeType: "image/jpeg",
				Width:    targetWidth,
				Height:   targetHeight,
				Resized:  true,
			}, nil
		}
		if len(jpeg) < len(smallest) {
			smallest = jpeg
			smallestIsPNG = false
		}
	}

	if base64Size(smallest) >= 8*1024*1024 {
		return CompressedImage{}, util.NewTntError(
			util.TntErrorReasonUnspecified,
			"The screenshot could not be compressed enough to attach.",
		)
	}
	mimeType := "image/jpeg"
	if smallestIsPNG {
		mimeType = "image/png"
	}
	return CompressedImage{
		Buffer:   smallest,
		MimeType: mimeType,
		Width:    targetWidth,
		Height:   targetHeight,
		Resized:  true,
	}, nil
}
