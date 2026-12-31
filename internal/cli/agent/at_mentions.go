// 提示词里的 `@path` 提及展开：把用户提到的文件/目录/图片变成模型直接可读的上下文。
// 不展开的话模型只看到字面 token，会为已经点名的东西再花一轮 Read。
//
// 来源：extensions/cli/src/agent/atMentions.ts
package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/attachments"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	maxMentionLines   = 2000
	maxMentionChars   = 100000
	maxTotalChars     = 250000
	maxMentions       = 8
	maxListingEntries = 1000
)

// 尾随的散文标点不属于路径；行号范围属于。
var trailingPunctuation = regexp.MustCompile(`[.,;:!?)"'\]]+$`)

// 行号范围前缀必须非贪婪，`a:1:2` 这类带冒号的路径才会整段留在 raw 里。
var lineSpecPattern = regexp.MustCompile(`^(.+?):(\d+)(?:-(\d+))?$`)

// 提及必须以行首或空白开头，`user@host` 与 `git@github.com:x/y` 因此不算路径。
var mentionPattern = regexp.MustCompile(`(?:^|\s)@([^\s]+)`)

var imageExtensions = map[string]struct{}{
	".png":  {},
	".jpg":  {},
	".jpeg": {},
	".gif":  {},
	".webp": {},
	".bmp":  {},
}

// IsImageFilePath 报告路径是否是图片；图片只做引用，永远不当文本读进上下文。
func IsImageFilePath(filePath string) bool {
	_, ok := imageExtensions[strings.ToLower(filepath.Ext(filePath))]
	return ok
}

// ContentWithAttachments 把附件引用追加到消息内容上，不改动原有文本。
func ContentWithAttachments(content core.MessageContent, refs []core.AttachmentRef) core.MessageContent {
	if len(refs) == 0 {
		return content
	}
	parts := make([]core.MessagePart, 0, len(refs))
	for _, ref := range refs {
		attachment := ref
		parts = append(parts, core.MessagePart{Type: "attachment", Attachment: &attachment})
	}
	switch value := content.(type) {
	case nil:
		return parts
	case string:
		if value == "" {
			return parts
		}
		return append([]core.MessagePart{{Type: "text", Text: value}}, parts...)
	case []core.MessagePart:
		return append(append([]core.MessagePart{}, value...), parts...)
	default:
		return parts
	}
}

// ExpandedMentions 是一次展开的结果。
type ExpandedMentions struct {
	ContextItems []core.ContextItemWithID
	// Attachments 是图片提及，只带路径引用，不复制字节。
	Attachments []core.AttachmentRef
	// Notes 是未能附上的提及及原因；它们仍留在提示词里，让模型可以自行搜索或读范围。
	Notes []string
}

type parsedLineSpec struct {
	raw       string
	lineRange string
}

func parseLineSpec(token string) parsedLineSpec {
	match := lineSpecPattern.FindStringSubmatch(token)
	if match == nil {
		return parsedLineSpec{raw: trailingPunctuation.ReplaceAllString(token, "")}
	}
	start, _ := strconv.Atoi(match[2])
	end := start
	if match[3] != "" {
		end, _ = strconv.Atoi(match[3])
	}
	if end < start {
		end = start
	}
	return parsedLineSpec{raw: match[1], lineRange: fmt.Sprintf("%d-%d", start, end)}
}

func findMentions(input string) []string {
	found := []string{}
	seen := map[string]struct{}{}
	for _, match := range mentionPattern.FindAllStringSubmatch(input, -1) {
		token := match[1]
		if token == "" {
			continue
		}
		if _, ok := seen[token]; ok {
			continue
		}
		seen[token] = struct{}{}
		found = append(found, token)
	}
	return found
}

// displayName 生成给模型看的名字：Windows 上空路径分隔符会变成 `\`，所以统一走 ToDisplayPath。
func displayName(cwd, resolved, lineRange string) string {
	relative := ""
	if rel, err := filepath.Rel(cwd, resolved); err == nil && rel != "." {
		relative = util.ToDisplayPath(rel)
	}
	if relative == "" {
		relative = util.ToDisplayPath(filepath.Base(resolved))
	}
	if lineRange != "" {
		return relative + ":" + lineRange
	}
	return relative
}

func contextItem(name, description, content, resolved string) core.ContextItemWithID {
	return core.ContextItemWithID{
		ID: core.ContextItemID{ProviderTitle: "file", ItemID: resolved},
		ContextItem: core.ContextItem{
			Name:        name,
			Description: description,
			Content:     content,
			URI:         &core.ContextItemUri{Type: "file", Value: resolved},
		},
	}
}

// resolveFrom 把非绝对路径按 cwd 解析，绝对路径只做 Clean。
func resolveFrom(cwd, raw string) string {
	if filepath.IsAbs(raw) {
		return filepath.Clean(raw)
	}
	if cwd == "" {
		if wd, err := os.Getwd(); err == nil {
			cwd = wd
		}
	}
	return filepath.Clean(filepath.Join(cwd, raw))
}

// formatThousands 复现 JS Number.toLocaleString('en') 的千分位；提示文案里的数字拼写要对齐。
func formatThousands(n int) string {
	digits := strconv.Itoa(n)
	if len(digits) <= 3 {
		return digits
	}
	var b strings.Builder
	lead := len(digits) % 3
	if lead > 0 {
		b.WriteString(digits[:lead])
		if len(digits) > lead {
			b.WriteByte(',')
		}
	}
	for i := lead; i < len(digits); i += 3 {
		if i > lead {
			b.WriteByte(',')
		}
		b.WriteString(digits[i : i+3])
	}
	return b.String()
}

// truncateChars 按字符（不是字节）截断，避免在多字节字符中间切开。
func truncateChars(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

// ExpandMentions 展开 input 里的 `@path` 提及。cwd 为空时取 ctx 里的工作区根。
//
// alreadyAttached 是界面在此前已经挂到消息上的条目：从 `@` 补全挑中的文件会以附件
// 形式到达而 `@path` 文本仍留在提示词里，再展开一次就会为同一份文件付两次钱。
// 附件把文件写成 `file://` uri，所以两种拼写都参与比较。
func ExpandMentions(ctx context.Context, input, cwd string, alreadyAttached []core.ContextItemWithID) ExpandedMentions {
	if ctx == nil {
		ctx = context.Background()
	}
	if cwd == "" {
		cwd = util.WorkspaceRoot(ctx)
	}
	result := ExpandedMentions{
		ContextItems: []core.ContextItemWithID{},
		Attachments:  []core.AttachmentRef{},
		Notes:        []string{},
	}
	attached := make(map[string]struct{}, len(alreadyAttached))
	for _, item := range alreadyAttached {
		value := item.Name
		if item.URI != nil {
			value = item.URI.Value
		}
		if strings.HasPrefix(value, "file://") {
			value = resolveFrom("", strings.TrimPrefix(value, "file://"))
		}
		attached[value] = struct{}{}
	}
	usedChars := 0
	for _, item := range alreadyAttached {
		usedChars += len(item.Content)
	}

	for index, token := range findMentions(input) {
		if index >= maxMentions {
			result.Notes = append(result.Notes, fmt.Sprintf(
				"@%s: not attached, more than %d mentions in one prompt", token, maxMentions))
			continue
		}
		spec := parseLineSpec(token)
		absolute := resolveFrom(cwd, spec.raw)

		stat, err := os.Stat(absolute)
		if err != nil {
			result.Notes = append(result.Notes, fmt.Sprintf("@%s: not found at %s", token, absolute))
			continue
		}
		if _, ok := attached[absolute]; ok {
			continue
		}
		room := maxTotalChars - usedChars
		if room <= 0 {
			result.Notes = append(result.Notes, fmt.Sprintf(
				"@%s: not attached, the context gathered from earlier mentions already fills %s characters",
				token, formatThousands(maxTotalChars)))
			continue
		}

		if stat.IsDir() {
			entries, _ := os.ReadDir(absolute)
			names := make([]string, 0, len(entries))
			for _, entry := range entries {
				names = append(names, entry.Name())
			}
			if len(names) > maxListingEntries {
				names = names[:maxListingEntries]
			}
			listing := truncateChars(strings.Join(names, "\n"), room)
			usedChars += len(listing)
			result.ContextItems = append(result.ContextItems, contextItem(
				displayName(cwd, absolute, "")+"/",
				fmt.Sprintf("%d entries", len(names)),
				listing,
				absolute,
			))
			continue
		}

		if spec.lineRange == "" && IsImageFilePath(absolute) {
			// 图片只引用原位置：不复制进附件仓，也不把二进制塞进上下文条目。
			ref, refErr := attachments.AttachmentRefForPath(absolute)
			if refErr != nil {
				result.Notes = append(result.Notes, fmt.Sprintf("@%s: image not attached, %s", token, refErr.Error()))
			} else if ref.Kind == "" {
				result.Notes = append(result.Notes, fmt.Sprintf("@%s: image could not be attached", token))
			} else {
				result.Attachments = append(result.Attachments, ref)
			}
			continue
		}

		data, readErr := os.ReadFile(absolute)
		if readErr != nil {
			result.Notes = append(result.Notes, fmt.Sprintf("@%s: not found at %s", token, absolute))
			continue
		}
		content := string(data)
		if strings.ContainsRune(content, '\x00') {
			result.Notes = append(result.Notes, fmt.Sprintf("@%s: binary file, not attached", token))
			continue
		}

		allLines := strings.Split(content, "\n")
		selected := allLines
		note := ""
		if spec.lineRange != "" {
			bounds := strings.SplitN(spec.lineRange, "-", 2)
			from, _ := strconv.Atoi(bounds[0])
			to, _ := strconv.Atoi(bounds[1])
			start := from - 1
			if start < 0 {
				start = 0
			}
			if start > len(allLines) {
				start = len(allLines)
			}
			end := to
			if end > len(allLines) {
				end = len(allLines)
			}
			if end < start {
				end = start
			}
			selected = allLines[start:end]
			if len(selected) == 0 {
				result.Notes = append(result.Notes, fmt.Sprintf(
					"@%s: lines %s are past the end of a %d-line file", token, spec.lineRange, len(allLines)))
				continue
			}
		} else if len(allLines) > maxMentionLines {
			selected = allLines[:maxMentionLines]
			note = fmt.Sprintf(" first %d of %d lines", maxMentionLines, len(allLines))
		}

		excerpt := strings.Join(selected, "\n")
		if len([]rune(excerpt)) > maxMentionChars {
			excerpt = truncateChars(excerpt, maxMentionChars)
			note = fmt.Sprintf("%s truncated at %s characters", note, formatThousands(maxMentionChars))
		}
		if len([]rune(excerpt)) > room {
			excerpt = truncateChars(excerpt, room)
			note = fmt.Sprintf("%s cut at the %s-character budget for this prompt", note, formatThousands(maxTotalChars))
		}
		usedChars += len(excerpt)

		// 提及本身就是一次读取：整份内容都展示时此后可直接编辑；只展示行段或截断内容
		// 时算部分视图，修改前必须显式 Read。时间戳让之后的外部改动可见。
		if spec.lineRange != "" || note != "" {
			tools.MarkFilePartialView(absolute)
		} else {
			tools.MarkFileAsSeen(absolute)
		}

		result.ContextItems = append(result.ContextItems, contextItem(
			displayName(cwd, absolute, spec.lineRange),
			fmt.Sprintf("%d lines%s", len(selected), note),
			excerpt,
			absolute,
		))
	}

	if len(result.Notes) > 0 {
		// 用户原文一字不改；模型得到的只是旁边多一条“哪些提及没能附上”的报告。
		result.ContextItems = append(result.ContextItems, core.ContextItemWithID{
			ID: core.ContextItemID{ProviderTitle: "file", ItemID: "unattached-mentions"},
			ContextItem: core.ContextItem{
				Name:        "unattached mentions",
				Description: fmt.Sprintf("%d mentioned paths were not attached", len(result.Notes)),
				Content:     strings.Join(result.Notes, "\n"),
			},
		})
	}

	return result
}
