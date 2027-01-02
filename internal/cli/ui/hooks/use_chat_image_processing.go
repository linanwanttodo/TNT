// 单张图片占位符的处理：方向校正、超大跳过、写入附件仓库并只把引用
// 放进消息（会话文件里塞 base64 会把转录撑爆）。
//
// 来源：extensions/cli/src/ui/hooks/useChat.imageProcessing.ts
package hooks

import (
	"errors"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/attachments"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// imageMaxSizeBytes 是处理后图片的上限（10MB）。
const imageMaxSizeBytes = 10 * 1024 * 1024

// processedImage 是处理后的图片缓冲与元信息。
type processedImage struct {
	buffer          []byte
	isJpeg          bool
	orientationNote string
}

// fallbackWithoutSharp 对应没有 Sharp 时的回退路径：只按 EXIF 方向校正，
// 不做 JPEG 重编码与缩放。
func fallbackWithoutSharp(imageBuffer []byte) processedImage {
	oriented, err := tools.AutoOrientImage(imageBuffer)
	if err != nil {
		util.Logger.Warn("Failed to process image, using original:", err)
		return processedImage{buffer: imageBuffer}
	}
	if oriented.Corrected {
		return processedImage{buffer: oriented.Buffer, isJpeg: true}
	}
	return processedImage{buffer: imageBuffer, isJpeg: false, orientationNote: oriented.Note}
}

// processImageWithSharp 处理图片为 JPEG 并缩放。Go 侧没有可选的 Sharp，
// 直接走方向校正回退（与 TS 中 Sharp 不可用时的行为一致）。
func processImageWithSharp(imageBuffer []byte, _ ...float64) processedImage {
	util.Logger.Debug("Sharp not available, using original image buffer", nil)
	return fallbackWithoutSharp(imageBuffer)
}

// detectImageFormat 从缓冲头部识别图片格式；未知默认 image/png。
func detectImageFormat(buffer []byte) string {
	if len(buffer) < 4 {
		return "image/png"
	}
	signature := buffer[:4]
	if signature[0] == 0xff && signature[1] == 0xd8 && signature[2] == 0xff {
		return "image/jpeg"
	}
	if signature[0] == 0x89 && signature[1] == 0x50 && signature[2] == 0x4e && signature[3] == 0x47 {
		return "image/png"
	}
	if signature[0] == 0x47 && signature[1] == 0x49 && signature[2] == 0x46 && signature[3] == 0x38 {
		return "image/gif"
	}
	if signature[0] == 0x52 && signature[1] == 0x49 && len(buffer) >= 12 {
		webpSig := buffer[8:12]
		if webpSig[0] == 0x57 && webpSig[1] == 0x45 && webpSig[2] == 0x42 && webpSig[3] == 0x50 {
			return "image/webp"
		}
	}
	return "image/png"
}

// mbLabel 对应 JS 的 (bytes / 1024 / 1024).toFixed(1)。
func mbLabel(size int) string {
	return fmt.Sprintf("%.1f", float64(size)/1024/1024)
}

func largeImageMessage(size int) string {
	return i18n.T("uiHooks.largeImageSkipped", map[string]any{"size": mbLabel(size)})
}

// ProcessImagePlaceholder 处理一个图片占位符，把文本与附件部件追加到 messageParts，
// 返回剩余待处理的文本内容。
func ProcessImagePlaceholder(
	placeholder string,
	originalImageBuffer []byte,
	textContent string,
	messageParts *[]core.MessagePart,
) string {
	util.Logger.Debug(fmt.Sprintf("Processing image placeholder: %s, original size: %d bytes", placeholder, len(originalImageBuffer)), nil)

	processResult := processImageWithSharp(originalImageBuffer)
	processedImageBuffer := processResult.buffer

	if len(processedImageBuffer) > imageMaxSizeBytes {
		util.Logger.Warn(fmt.Sprintf("Processed image is still too large (%dMB). Skipping image.", int(roundMB(len(processedImageBuffer)))), nil)
		return strings.ReplaceAll(textContent, placeholder, largeImageMessage(len(processedImageBuffer)))
	}

	mimeType := detectImageFormat(processedImageBuffer)
	if processResult.isJpeg {
		mimeType = "image/jpeg"
	}
	attachment, err := attachments.PutAttachment(processedImageBuffer, attachments.PutAttachmentOptions{Mime: mimeType})
	if err != nil {
		var tooLarge *attachments.AttachmentTooLargeError
		if errors.As(err, &tooLarge) {
			return strings.ReplaceAll(textContent, placeholder, largeImageMessage(len(processedImageBuffer)))
		}
		util.Logger.Error(fmt.Sprintf("Failed to process image %s:", placeholder), err)
		return strings.ReplaceAll(textContent, placeholder,
			i18n.T("uiHooks.imageProcessingFailed", map[string]any{"size": mbLabel(len(originalImageBuffer)), "message": err.Error()}))
	}
	util.Logger.Debug(fmt.Sprintf("Image stored as attachment (%s, %d bytes)", mimeType, len(processedImageBuffer)), nil)

	parts := strings.Split(textContent, placeholder)
	if len(parts) > 1 {
		if parts[0] != "" {
			*messageParts = append(*messageParts, core.MessagePart{Type: "text", Text: parts[0]})
		}
		attachmentRef := attachment
		*messageParts = append(*messageParts, core.MessagePart{Type: "attachment", Attachment: &attachmentRef})
		if processResult.orientationNote != "" {
			*messageParts = append(*messageParts, core.MessagePart{Type: "text", Text: "\n" + processResult.orientationNote + "\n"})
		}
		return strings.Join(parts[1:], placeholder)
	}

	return textContent
}

// roundMB 对应 JS 的 Math.round(bytes / 1024 / 1024)。
func roundMB(size int) float64 {
	mb := float64(size) / 1024 / 1024
	if mb < 0 {
		return -float64(int(-mb + 0.5))
	}
	return float64(int(mb + 0.5))
}
