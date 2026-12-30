// 纯内存附件辅助：URIs、引用收集与 MIME 查表。无文件系统/加密调用，
// 以便 GUI 打包产物也能引入本模块；仅节点的存储实现位于 attachment_store.go。
//
// 来源：core/attachments/attachmentRef.ts
package attachments

import (
	"reflect"
	"regexp"
	"strings"
)

const attachmentURIScheme = "tnt-attachment://"

var attachmentHashPattern = regexp.MustCompile(`^[a-f0-9]{64}$`)
var attachmentURIPattern = regexp.MustCompile(`tnt-attachment://([a-f0-9]{64})`)

// IsAttachmentHash 报告 value 是否为 64 位小写十六进制 sha256。
func IsAttachmentHash(value string) bool {
	return attachmentHashPattern.MatchString(value)
}

// AttachmentURI 由内容哈希构造 tnt-attachment:// URI。
func AttachmentURI(hash string) string {
	return attachmentURIScheme + hash
}

// ParseAttachmentURI 从 URI 中解析内容哈希；不是合法附件 URI 时返回空串。
func ParseAttachmentURI(uri string) string {
	if !strings.HasPrefix(uri, attachmentURIScheme) {
		return ""
	}
	hash := strings.TrimSpace(uri[len(attachmentURIScheme):])
	if attachmentHashPattern.MatchString(hash) {
		return hash
	}
	return ""
}

// CollectAttachmentRefs 深度遍历任意 JSON（会话历史、编辑器状态等），
// 收集其中引用的所有附件哈希，确保 prune 不会删掉仍在使用的内容。
func CollectAttachmentRefs(value any) map[string]struct{} {
	found := map[string]struct{}{}
	seen := map[any]bool{}
	walkAttachmentRefs(value, found, seen)
	return found
}

func walkAttachmentRefs(node any, found map[string]struct{}, seen map[any]bool) {
	if text, ok := node.(string); ok {
		for _, match := range attachmentURIPattern.FindAllStringSubmatch(text, -1) {
			found[match[1]] = struct{}{}
		}
		return
	}
	if node == nil {
		return
	}
	rv := reflect.ValueOf(node)
	for rv.Kind() == reflect.Interface || rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Map:
		// JS 用对象身份防环；Go 侧用底层指针近似同样的语义。
		key := rv.Pointer()
		if seen[key] {
			return
		}
		seen[key] = true
		iter := rv.MapRange()
		for iter.Next() {
			keyValue := iter.Key()
			if keyValue.Kind() == reflect.String && keyValue.String() == "attachment" {
				if ref := extractAttachmentRefField(iter.Value()); ref != "" {
					found[ref] = struct{}{}
				}
			}
			walkAttachmentRefs(iter.Value().Interface(), found, seen)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < rv.Len(); i++ {
			walkAttachmentRefs(rv.Index(i).Interface(), found, seen)
		}
	case reflect.Struct:
		// 结构体形态的 AttachmentRef（例如 ChatMessage 内的字段）。
		if ref := extractAttachmentRefFromStruct(rv); ref != "" {
			found[ref] = struct{}{}
		}
		for i := 0; i < rv.NumField(); i++ {
			if !rv.Type().Field(i).IsExported() {
				continue
			}
			walkAttachmentRefs(rv.Field(i).Interface(), found, seen)
		}
	}
}

func extractAttachmentRefField(attachment reflect.Value) string {
	for attachment.Kind() == reflect.Interface || attachment.Kind() == reflect.Pointer {
		if attachment.IsNil() {
			return ""
		}
		attachment = attachment.Elem()
	}
	switch attachment.Kind() {
	case reflect.Map:
		if refValue := attachment.MapIndex(reflect.ValueOf("ref")); refValue.IsValid() {
			if ref, ok := refValue.Interface().(string); ok && attachmentHashPattern.MatchString(ref) {
				return ref
			}
		}
	case reflect.Struct:
		return extractAttachmentRefFromStruct(attachment)
	}
	return ""
}

func extractAttachmentRefFromStruct(value reflect.Value) string {
	refField := value.FieldByName("Ref")
	if !refField.IsValid() || refField.Kind() != reflect.String {
		return ""
	}
	ref := refField.String()
	if attachmentHashPattern.MatchString(ref) {
		return ref
	}
	return ""
}

var extToMIME = map[string]string{
	"png":  "image/png",
	"jpg":  "image/jpeg",
	"jpeg": "image/jpeg",
	"gif":  "image/gif",
	"webp": "image/webp",
	"bmp":  "image/bmp",
	"svg":  "image/svg+xml",
	"tiff": "image/tiff",
	"tif":  "image/tiff",
	"avif": "image/avif",
	"heic": "image/heic",
	"heif": "image/heif",
	"pdf":  "application/pdf",
	"json": "application/json",
	"zip":  "application/zip",
	"gz":   "application/gzip",
	"txt":  "text/plain",
	"md":   "text/markdown",
	"csv":  "text/csv",
	"html": "text/html",
	"htm":  "text/html",
	"wav":  "audio/wav",
	"mp3":  "audio/mpeg",
	"ogg":  "audio/ogg",
	"mp4":  "video/mp4",
	"webm": "video/webm",
	"ts":   "text/typescript",
	"tsx":  "text/typescript",
	"js":   "text/javascript",
	"jsx":  "text/javascript",
	"py":   "text/x-python",
	"rs":   "text/rust",
	"go":   "text/x-go",
	"java": "text/x-java",
	"c":    "text/x-c",
	"h":    "text/x-c",
	"cpp":  "text/x-c++",
	"sh":   "application/x-sh",
	"yaml": "application/yaml",
	"yml":  "application/yaml",
	"toml": "application/toml",
	"xml":  "application/xml",
}

// MimeForExtension 根据扩展名（可带前导点）返回 MIME 类型。
func MimeForExtension(ext string) string {
	normalized := strings.TrimPrefix(strings.ToLower(ext), ".")
	if mime, ok := extToMIME[normalized]; ok {
		return mime
	}
	return "application/octet-stream"
}
