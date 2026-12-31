// 附件引用与消费者所需内容之间的桥接：
// - materializeMessages：发送前把引用物化为可发送内容；
// - externalizeHistoryAttachments：持久化前把内联 base64 转成引用；
// - rehydrateEditorStateAttachments：加载时把编辑器状态 URI 还原为 data URL。
//
// 默认按路径引用附件，只有缺少 Read 工具（inlineImages）或图片超过 Read 工具
// 3 MB 内联上限时才内联 base64。本模块保持浏览器安全（不引入 fs/crypto）；
// 仅节点的 attachment_store.go 在导入时把自己注册为后端。缺少字节时降级为
// 占位文本或原样保留 URI，绝不抛异常。
//
// 来源：core/attachments/materialize.ts
package attachments

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// ReadToolInlineImageLimitBytes 对应 CLI Read 工具的内联图片上限（3 MB）。
const ReadToolInlineImageLimitBytes = 3 * 1024 * 1024

// AttachmentStoreBackend 是节点侧附件存储实现的纯逻辑接口。
type AttachmentStoreBackend interface {
	// FilePathIfExists 返回已存/被引用文件的绝对路径；不存在时返回 nil。
	FilePathIfExists(ref core.AttachmentRef) *string
	// ReadAsDataURL 返回文件字节的 data URL；缺失时返回 nil。
	ReadAsDataURL(ref core.AttachmentRef) *string
	// PutDataURL 存入 data URL 并返回引用；非 data URL 返回 nil。
	PutDataURL(dataURL string) *core.AttachmentRef
}

var attachmentBackend AttachmentStoreBackend

// SetAttachmentStoreBackend 设置（或清空）附件存储后端。
func SetAttachmentStoreBackend(next AttachmentStoreBackend) {
	attachmentBackend = next
}

func formatSize(bytes int) string {
	if bytes < 1024 {
		return fmt.Sprintf("%d B", bytes)
	}
	if bytes < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(bytes)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(bytes)/(1024*1024))
}

func attachmentDisplayName(ref core.AttachmentRef) string {
	if ref.Name != "" {
		return ref.Name
	}
	if ref.Path != "" {
		return filepath.Base(ref.Path)
	}
	if ref.Ref != "" {
		return ref.Ref
	}
	return "attachment"
}

// resolveFilePath 把引用解析成用于展示的路径；有后端时文件必须存在，
// 无后端（浏览器）时直接信任 path 引用，哈希引用无从定位。
func resolveFilePath(ref core.AttachmentRef) *string {
	if attachmentBackend != nil {
		return attachmentBackend.FilePathIfExists(ref)
	}
	if ref.Path != "" {
		path := ref.Path
		return &path
	}
	return nil
}

// MaterializePart 把单个附件片段物化为可发送内容。
func MaterializePart(part core.MessagePart, inlineImages bool) core.MessagePart {
	if part.Type != "attachment" || part.Attachment == nil {
		return part
	}
	ref := *part.Attachment

	if ref.Kind == "image" {
		// 仅在调用方要求（无 Read 工具）或图片超过 Read 工具 3 MB 上限时内联。
		shouldInline := inlineImages || ref.Size > ReadToolInlineImageLimitBytes
		if shouldInline {
			var dataURL *string
			if attachmentBackend != nil {
				dataURL = attachmentBackend.ReadAsDataURL(ref)
			}
			if dataURL == nil || *dataURL == "" {
				return core.MessagePart{
					Type: "text",
					Text: fmt.Sprintf("[Image attachment unavailable: %s]", attachmentDisplayName(ref)),
				}
			}
			return core.MessagePart{Type: "imageUrl", ImageURL: &core.ImageURLPart{URL: *dataURL}}
		}
		filePath := resolveFilePath(ref)
		if filePath == nil {
			return core.MessagePart{
				Type: "text",
				Text: fmt.Sprintf("[Image attachment unavailable: %s]", attachmentDisplayName(ref)),
			}
		}
		return core.MessagePart{Type: "text", Text: fmt.Sprintf("[Image: %s]", *filePath)}
	}

	filePath := resolveFilePath(ref)
	if filePath == nil {
		return core.MessagePart{
			Type: "text",
			Text: fmt.Sprintf("[File attachment unavailable: %s]", attachmentDisplayName(ref)),
		}
	}
	name := attachmentDisplayName(ref)
	if name != "" && name != filepath.Base(*filePath) {
		return core.MessagePart{
			Type: "text",
			Text: fmt.Sprintf("[File: %s (%s, %s)]", name, *filePath, formatSize(ref.Size)),
		}
	}
	return core.MessagePart{Type: "text", Text: fmt.Sprintf("[File: %s]", *filePath)}
}

func messageHasAttachment(message core.ChatMessage) bool {
	for _, part := range messageParts(message.Content) {
		if part.Type == "attachment" {
			return true
		}
	}
	return false
}

// messageParts 把消息内容规整为 MessagePart 切片；不支持的类型返回 nil。
func messageParts(content any) []core.MessagePart {
	switch typed := content.(type) {
	case []core.MessagePart:
		return typed
	case []any:
		parts := make([]core.MessagePart, 0, len(typed))
		for _, item := range typed {
			switch part := item.(type) {
			case core.MessagePart:
				parts = append(parts, part)
			case *core.MessagePart:
				if part != nil {
					parts = append(parts, *part)
				}
			case map[string]any:
				parts = append(parts, messagePartFromMap(part))
			}
		}
		return parts
	default:
		return nil
	}
}

func messagePartFromMap(part map[string]any) core.MessagePart {
	result := core.MessagePart{}
	if value, ok := part["type"].(string); ok {
		result.Type = value
	}
	if value, ok := part["text"].(string); ok {
		result.Text = value
	}
	if imageURL, ok := part["imageUrl"].(map[string]any); ok {
		if u, ok := imageURL["url"].(string); ok {
			result.ImageURL = &core.ImageURLPart{URL: u}
		}
	}
	if attachment, ok := part["attachment"].(map[string]any); ok {
		ref := &core.AttachmentRef{}
		ref.Kind, _ = attachment["kind"].(string)
		ref.Ref, _ = attachment["ref"].(string)
		ref.Path, _ = attachment["path"].(string)
		ref.Mime, _ = attachment["mime"].(string)
		ref.Name, _ = attachment["name"].(string)
		if size, ok := attachment["size"].(float64); ok {
			ref.Size = int(size)
		}
		result.Attachment = ref
	}
	return result
}

// ShouldInlineImages 判断本次请求是否必须内联图片：只有模型能看图且未提供
// Read 工具时才内联。调用方传入此决定，不假设 Read 工具一定存在。
func ShouldInlineImages(tools []any, supportsImages bool) bool {
	if !supportsImages {
		return false
	}
	for _, tool := range tools {
		name := toolName(tool)
		if name == "Read" || name == "read" || name == "read_file" {
			return false
		}
	}
	return true
}

func toolName(tool any) string {
	switch typed := tool.(type) {
	case map[string]any:
		if fn, ok := typed["function"].(map[string]any); ok {
			if name, ok := fn["name"].(string); ok && name != "" {
				return name
			}
		}
		if name, ok := typed["name"].(string); ok {
			return name
		}
	case core.Tool:
		return typed.Function.Name
	case *core.Tool:
		if typed != nil {
			return typed.Function.Name
		}
		return ""
	}
	// 后备：反射读取 Function.Name / Name 字段，兼容自定义工具结构体。
	rv := reflect.ValueOf(tool)
	if rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return ""
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return ""
	}
	if fn := rv.FieldByName("Function"); fn.IsValid() {
		if fn.Kind() == reflect.Pointer {
			if fn.IsNil() {
				fn = reflect.Value{}
			} else {
				fn = fn.Elem()
			}
		}
		if fn.IsValid() && fn.Kind() == reflect.Struct {
			if name := fn.FieldByName("Name"); name.IsValid() && name.Kind() == reflect.String {
				return name.String()
			}
		}
	}
	if name := rv.FieldByName("Name"); name.IsValid() && name.Kind() == reflect.String {
		return name.String()
	}
	return ""
}

// MaterializeMessages 用可发送内容替换附件分片：默认把图片与文件换成路径引用，
// 调用方在无 Read 工具时通过 InlineImages 让图片以 data URL 内联；超过 3 MB 的
// 图片在两种模式下都自动内联。缺失文件降级为占位文本。无需物化时原样返回入参。
func MaterializeMessages(messages []core.ChatMessage, opts *MaterializeOptions) []core.ChatMessage {
	hasAttachment := false
	for _, message := range messages {
		if messageHasAttachment(message) {
			hasAttachment = true
			break
		}
	}
	if !hasAttachment {
		return messages
	}
	inlineImages := opts != nil && opts.InlineImages
	result := make([]core.ChatMessage, len(messages))
	copy(result, messages)
	for i, message := range result {
		if !messageHasAttachment(message) {
			continue
		}
		parts := messageParts(message.Content)
		materialized := make([]core.MessagePart, len(parts))
		for j, part := range parts {
			materialized[j] = MaterializePart(part, inlineImages)
		}
		message.Content = materialized
		result[i] = message
	}
	return result
}

// MaterializeOptions 是 MaterializeMessages 的可选参数。
type MaterializeOptions struct {
	InlineImages bool
}

func deepCloneValue(value any) any {
	if value == nil {
		return nil
	}
	rv := reflect.ValueOf(value)
	return deepCloneReflect(rv).Interface()
}

func deepCloneReflect(rv reflect.Value) reflect.Value {
	if !rv.IsValid() {
		return rv
	}
	switch rv.Kind() {
	case reflect.Interface:
		if rv.IsNil() {
			return rv
		}
		cloned := deepCloneReflect(rv.Elem())
		out := reflect.New(rv.Type()).Elem()
		out.Set(cloned)
		return out
	case reflect.Pointer:
		if rv.IsNil() {
			return reflect.Zero(rv.Type())
		}
		out := reflect.New(rv.Type().Elem())
		out.Elem().Set(deepCloneReflect(rv.Elem()))
		return out
	case reflect.Slice:
		if rv.IsNil() {
			return reflect.Zero(rv.Type())
		}
		out := reflect.MakeSlice(rv.Type(), rv.Len(), rv.Len())
		for i := 0; i < rv.Len(); i++ {
			out.Index(i).Set(deepCloneReflect(rv.Index(i)))
		}
		return out
	case reflect.Map:
		if rv.IsNil() {
			return reflect.Zero(rv.Type())
		}
		out := reflect.MakeMapWithSize(rv.Type(), rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			out.SetMapIndex(iter.Key(), deepCloneReflect(iter.Value()))
		}
		return out
	case reflect.Struct:
		out := reflect.New(rv.Type()).Elem()
		out.Set(rv)
		for i := 0; i < rv.NumField(); i++ {
			if !rv.Type().Field(i).IsExported() {
				continue
			}
			out.Field(i).Set(deepCloneReflect(rv.Field(i)))
		}
		return out
	default:
		return rv
	}
}

func cloneHistory(history []core.ChatHistoryItem) []core.ChatHistoryItem {
	if history == nil {
		return nil
	}
	cloned, _ := deepCloneValue(history).([]core.ChatHistoryItem)
	return cloned
}

// rewriteEditorImageSrcs 遍历编辑器状态树，通过 rewrite 改写 image 节点 src。
func rewriteEditorImageSrcs(node any, rewrite func(string) string) {
	if node == nil {
		return
	}
	switch typed := node.(type) {
	case map[string]any:
		if typed["type"] == "image" {
			if attrs, ok := typed["attrs"].(map[string]any); ok {
				if src, ok := attrs["src"].(string); ok {
					attrs["src"] = rewrite(src)
				}
			}
		}
		for _, item := range typed {
			rewriteEditorImageSrcs(item, rewrite)
		}
	case []any:
		for _, item := range typed {
			rewriteEditorImageSrcs(item, rewrite)
		}
	}
}

// ExternalizeHistoryAttachments 返回历史的副本：内联 base64 图片搬入附件存储
// （消息 imageUrl data URL 变附件分片，编辑器状态 src 变 tnt-attachment:// URI）。
// 不修改入参；无法存储的分片（超限或浏览器无后端）保持内联。
func ExternalizeHistoryAttachments(history []core.ChatHistoryItem) []core.ChatHistoryItem {
	copyHistory := cloneHistory(history)
	if attachmentBackend == nil {
		return copyHistory
	}
	store := attachmentBackend
	for i := range copyHistory {
		item := &copyHistory[i]
		if parts := messageParts(item.Message.Content); parts != nil {
			changed := false
			for j := range parts {
				part := parts[j]
				if part.Type != "imageUrl" || part.ImageURL == nil || !strings.HasPrefix(part.ImageURL.URL, "data:") {
					continue
				}
				ref := safePutDataURL(store, part.ImageURL.URL)
				if ref != nil {
					parts[j] = core.MessagePart{Type: "attachment", Attachment: ref}
					changed = true
				}
			}
			if changed {
				item.Message.Content = parts
			}
		}
		if item.EditorState != nil {
			rewriteEditorImageSrcs(item.EditorState, func(src string) string {
				if !strings.HasPrefix(src, "data:") {
					return src
				}
				ref := safePutDataURL(store, src)
				if ref != nil && ref.Ref != "" {
					return AttachmentURI(ref.Ref)
				}
				return src
			})
		}
	}
	return copyHistory
}

func safePutDataURL(store AttachmentStoreBackend, dataURL string) (ref *core.AttachmentRef) {
	defer func() {
		if r := recover(); r != nil {
			ref = nil
		}
	}()
	return store.PutDataURL(dataURL)
}

// RehydrateEditorStateAttachments 返回历史的副本：编辑器状态里的
// tnt-attachment:// 图片 src 还原成 data URL 以便渲染；缺文件或无后端则保留 URI。
// 消息分片保持引用（发送时再物化）。
func RehydrateEditorStateAttachments(history []core.ChatHistoryItem) []core.ChatHistoryItem {
	copyHistory := cloneHistory(history)
	if attachmentBackend == nil {
		return copyHistory
	}
	store := attachmentBackend
	for i := range copyHistory {
		item := &copyHistory[i]
		if item.EditorState == nil {
			continue
		}
		rewriteEditorImageSrcs(item.EditorState, func(src string) string {
			hash := ParseAttachmentURI(src)
			if hash == "" {
				return src
			}
			dataURL := store.ReadAsDataURL(core.AttachmentRef{
				Kind: "image",
				Ref:  hash,
				Mime: "",
				Size: 0,
			})
			if dataURL == nil {
				return src
			}
			return *dataURL
		})
	}
	return copyHistory
}
