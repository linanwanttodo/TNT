// 会话导出：把聊天历史转成 Markdown，并写入输出目录后通过 IDE 打开。
//
// 来源：core/util/historyUtils.ts
package util

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
)

// getOffsetDatetime 把本地时间平移到 UTC 字段等于本地墙钟时间。
func getOffsetDatetime(date time.Time) time.Time {
	_, offset := date.Zone()
	return date.Add(time.Duration(offset) * time.Second).UTC()
}

// asBasicISOString 输出去掉 "-"、":" 与毫秒的 ISO 时间戳（如 20261230T123456）。
func asBasicISOString(date time.Time) string {
	return date.UTC().Format("20060102T150405")
}

var codeBlockFencePattern = regexp.MustCompile("```((.*?\\.(\\w+))\\s*.*)\n")

// reformatCodeBlocks 给 user 消息的代码块补上语言注释头。
func reformatCodeBlocks(msgText string) string {
	reformatted := codeBlockFencePattern.ReplaceAllStringFunc(msgText, func(match string) string {
		groups := codeBlockFencePattern.FindStringSubmatch(match)
		if groups == nil {
			return match
		}
		metadata, filename, extension := groups[1], groups[2], groups[3]
		lang := LanguageForFilepath(filename)
		return "```" + extension + "\n" + lang.SingleLineComment + " " + metadata + "\n"
	})
	return strings.ReplaceAll(reformatted, "```\n```", "```\n\n```")
}

// blockquote 给每一行加上 "> " 前缀。
func blockquote(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = "> " + line
	}
	return strings.Join(lines, "\n")
}

// ToMarkDown 把聊天历史导出为 Markdown 文本；timeArg 省略时取当前时间。
func ToMarkDown(history []core.ChatMessage, timeArg ...time.Time) string {
	exportedAt := time.Now()
	if len(timeArg) > 0 {
		exportedAt = timeArg[0]
	}
	content := fmt.Sprintf(
		"### [TNT](https://github.com/linanwanttodo/TNT) session transcript\n Exported: %s",
		exportedAt.Format("2006-01-02 15:04:05"),
	)
	for _, msg := range history {
		msgText := RenderChatMessage(msg)
		if msgText == "" {
			continue
		}
		if msg.Role == "user" && strings.Contains(msgText, "```") {
			msgText = reformatCodeBlocks(msgText)
		}
		msgText = blockquote(msgText)
		roleLabel := "_Assistant_"
		if msg.Role == "user" {
			roleLabel = "_User_"
		}
		content += "\n\n#### " + roleLabel + "\n\n" + msgText
	}
	return content
}

func fileURLToLocalPath(fileURL string) (string, error) {
	parsed, err := url.Parse(fileURL)
	if err != nil {
		return "", err
	}
	if parsed.Scheme == "" {
		return fileURL, nil
	}
	return filepath.FromSlash(parsed.Path), nil
}

func localPathToFileURL(localPath string) string {
	absolute, err := filepath.Abs(localPath)
	if err != nil {
		absolute = localPath
	}
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(absolute)}).String()
}

// ShareSession 把历史写入 <outputDir>/<时间戳>_session.md 并通过 IDE 打开；返回文件 URL。
func ShareSession(ctx context.Context, ide core.IDE, history []core.ChatMessage, outputDir string) (string, error) {
	now := time.Now()
	content := ToMarkDown(history, now)

	if outputDir == "" {
		outputDir = historyGlobalPath()
	} else if strings.HasPrefix(outputDir, "~") {
		home, err := os.UserHomeDir()
		if err == nil {
			outputDir = home + strings.TrimPrefix(outputDir, "~")
		}
	} else if strings.HasPrefix(outputDir, "./") || strings.HasPrefix(outputDir, ".\\") || outputDir == "." {
		workspaceDirs, err := ide.GetWorkspaceDirs(ctx)
		if err != nil {
			return "", err
		}
		workspaceDirectory := ""
		if len(workspaceDirs) > 0 {
			workspaceDirectory = workspaceDirs[0]
		}
		if workspaceDirectory != "" {
			if localPath, err := fileURLToLocalPath(workspaceDirectory); err == nil {
				workspaceDirectory = localPath
			}
		}
		outputDir = workspaceDirectory + strings.TrimPrefix(outputDir, ".")
	}

	if _, err := os.Stat(outputDir); err != nil {
		if err := os.MkdirAll(outputDir, 0o755); err != nil {
			return "", err
		}
	}

	dtString := asBasicISOString(getOffsetDatetime(now))
	outPath := filepath.Join(outputDir, dtString+"_session.md")
	fileURL := localPathToFileURL(outPath)
	if err := ide.WriteFile(ctx, fileURL, content); err != nil {
		return "", err
	}
	if err := ide.OpenFile(ctx, fileURL); err != nil {
		return "", err
	}
	return fileURL, nil
}
