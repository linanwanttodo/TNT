// 文件用途：Archive 工具：不解包即可列出 zip/tar/tar.gz 条目；extract 文本条目内联返回，
// 二进制条目写入工作区外的临时目录并返回路径。
//
// 来源：core/tools/archive.ts
package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"
)

const (
	maxArchiveBytes  = 256 * 1024 * 1024
	maxEntryBytes    = 25 * 1024 * 1024
	maxListedEntries = 500
)

func formatArchiveSize(bytes int) string {
	if bytes < 1024 {
		return fmt.Sprintf("%d B", bytes)
	}
	if bytes < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(bytes)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(bytes)/(1024*1024))
}

// asText 判断内容是否为文本：前 8192 字节无 NUL、合法 UTF-8、控制字符占比不超过 10%。
func asText(buffer []byte) (string, bool) {
	head := buffer
	if len(head) > 8192 {
		head = head[:8192]
	}
	for _, b := range head {
		if b == 0 {
			return "", false
		}
	}
	if !utf8.Valid(buffer) {
		return "", false
	}
	text := string(buffer)
	runes := []rune(text)
	limit := len(runes)
	if limit > 4096 {
		limit = 4096
	}
	control := 0
	for i := 0; i < limit; i++ {
		code := runes[i]
		if code < 0x20 && code != 0x09 && code != 0x0a && code != 0x0d {
			control++
		}
	}
	denominator := limit
	if denominator < 1 {
		denominator = 1
	}
	if float64(control)/float64(denominator) > 0.1 {
		return "", false
	}
	return text, true
}

var (
	archiveTempMu    sync.Mutex
	sessionTempDir   string
	tempEntryCounter int
)

func extractArchiveToTemp(entryName string, data []byte) (string, error) {
	archiveTempMu.Lock()
	defer archiveTempMu.Unlock()
	if sessionTempDir == "" {
		dir, err := os.MkdirTemp("", "tnt-archive-")
		if err != nil {
			return "", err
		}
		sessionTempDir = dir
	}
	tempEntryCounter++
	dir := filepath.Join(sessionTempDir, fmt.Sprintf("%d", tempEntryCounter))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	target := filepath.Join(dir, SafeTempEntryName(entryName))
	if err := os.WriteFile(target, data, 0o644); err != nil {
		return "", err
	}
	return target, nil
}

// ArchiveTool 是 Archive 工具定义。
var ArchiveTool = &Tool{
	Name:        "Archive",
	DisplayName: "Archive",
	Description: `Inspect a zip, tar or tar.gz archive without unpacking it into the workspace.
action="list" (default) lists the entries with their sizes. action="extract" reads one entry named by entry: text comes back inline, while a binary entry is written to a temporary directory outside the workspace and its path is returned so Read or Bash can use it. Directories are listed, never extracted; entries are never written into the project.`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"filepath"},
		Properties: map[string]ParameterSchema{
			"filepath": {
				Type:        "string",
				Description: "Path to a .zip, .tar or .tar.gz archive",
			},
			"action": {
				Type:        "string",
				Enum:        []string{"list", "extract"},
				Description: `What to do: "list" entries (default) or "extract" one entry`,
			},
			"entry": {
				Type:        "string",
				Description: `Entry path to extract when action is "extract" (copy it from the list; exact match)`,
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySignal,
	Preprocess: func(args map[string]any) (PreprocessToolCallResult, error) {
		filepath := ""
		if v, ok := args["filepath"].(string); ok {
			filepath = v
		} else if v, ok := args["filepath"]; ok && v != nil {
			filepath = fmt.Sprint(v)
		}
		if err := throwIfFileIsSecurityConcern(filepath); err != nil {
			return PreprocessToolCallResult{}, err
		}
		action := "list"
		if args["action"] == "extract" {
			action = "extract"
		}
		updated := make(map[string]any, len(args)+1)
		for k, v := range args {
			updated[k] = v
		}
		updated["filepath"] = filepath
		updated["action"] = action
		entry := ""
		if v, ok := args["entry"]; ok && v != nil {
			entry = fmt.Sprint(v)
		}
		content := "Will list entries in " + formatToolArgument(filepath)
		if action == "extract" {
			content = fmt.Sprintf("Will extract %s from %s", formatToolArgument(entry), formatToolArgument(filepath))
		}
		return PreprocessToolCallResult{
			Args:    updated,
			Preview: []ToolCallPreview{{Type: "text", Content: content}},
		}, nil
	},
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		if runCtx != nil {
			if err := ThrowIfAborted(runCtx.Signal); err != nil {
				return nil, err
			}
		}
		filepath, _ := args["filepath"].(string)
		action, _ := args["action"].(string)
		entryName, _ := args["entry"].(string)
		if err := throwIfFileIsSecurityConcern(filepath); err != nil {
			return formatToolError(
				fmt.Sprintf("reading archive %s failed", filepath),
				err.Error(),
				"check the path and that the archive is a valid zip or tar file",
			), nil
		}
		stat, err := os.Stat(filepath)
		if err != nil {
			return formatToolError(
				fmt.Sprintf("archive does not exist: %s", filepath),
				"there is nothing at that path to read",
				"check the path, or find the archive with Glob",
			), nil
		}
		if stat.IsDir() {
			return formatToolError(
				fmt.Sprintf("%s is not a file", filepath),
				"Archive reads a single archive file, not a directory",
				"pass the path of the .zip, .tar or .tar.gz file",
			), nil
		}
		if stat.Size() > maxArchiveBytes {
			return formatToolError(
				fmt.Sprintf("archive is too large to read: %s (%s)", filepath, formatArchiveSize(int(stat.Size()))),
				fmt.Sprintf("Archive keeps whole archives under %s in memory", formatArchiveSize(maxArchiveBytes)),
				"extract the entries you need with `unzip -p` or `tar -xOf` in Bash",
			), nil
		}
		buffer, err := os.ReadFile(filepath)
		if err != nil {
			return formatToolError(
				fmt.Sprintf("reading archive %s failed", filepath),
				err.Error(),
				"check the path and that the archive is a valid zip or tar file",
			), nil
		}
		format := DetectArchiveFormat(filepath, buffer)
		if format == "" {
			return formatToolError(
				fmt.Sprintf("unsupported archive format: %s", filepath),
				"Archive reads zip, tar and tar.gz files; other formats or unknown extensions are refused rather than guessed",
				"inspect it with `file` in Bash, or extract it with the matching CLI tool",
			), nil
		}
		if action == "extract" {
			if entryName == "" {
				return formatToolError(
					`action="extract" needs an entry path`,
					"an archive can hold many files, so one has to be named",
					`call Archive with action="list" first, then pass an entry from that list`,
				), nil
			}
			data, extractErr := ExtractArchiveEntry(buffer, format, entryName, true, maxEntryBytes)
			if extractErr != nil {
				if archiveErr, ok := extractErr.(*ArchiveError); ok {
					nextStep := archiveErr.Hint
					if nextStep == "" {
						nextStep = `call Archive with action="list" to see the exact entry paths`
					}
					return formatToolError(
						fmt.Sprintf("cannot extract %q from %s: %s", entryName, filepath, archiveErr.Message),
						archiveErr.Message,
						nextStep,
					), nil
				}
				return nil, extractErr
			}
			if len(data) > maxEntryBytes {
				return formatToolError(
					fmt.Sprintf("entry %q is too large to extract (%s)", entryName, formatArchiveSize(len(data))),
					fmt.Sprintf("Archive keeps an extracted entry under %s", formatArchiveSize(maxEntryBytes)),
					"extract it with `unzip -p` or `tar -xOf` in Bash and inspect only the part you need",
				), nil
			}
			if text, ok := asText(data); ok {
				maxChars := inlineToolResultMaxChars()
				runes := []rune(text)
				if len(runes) > maxChars {
					omitted := len(runes) - maxChars
					return fmt.Sprintf(
						"Extracted %s from %s (%s, text truncated):\n%s\n\n[Truncated: %d character(s) omitted to stay within the %s-character limit. Extract it with unzip -p in Bash for the full text.]",
						entryName, filepath, formatArchiveSize(len(data)),
						string(runes[:maxChars]), omitted, formatWithCommas(maxChars),
					), nil
				}
				return fmt.Sprintf("Extracted %s from %s (%s):\n%s", entryName, filepath, formatArchiveSize(len(data)), text), nil
			}
			saved, saveErr := extractArchiveToTemp(entryName, data)
			if saveErr != nil {
				return formatToolError(
					fmt.Sprintf("reading archive %s failed", filepath),
					saveErr.Error(),
					"check the path and that the archive is a valid zip or tar file",
				), nil
			}
			return fmt.Sprintf("Extracted %s from %s (%s, binary) to %s. The workspace was not modified; Read an image or text copy at that path, or inspect it with Bash.",
				entryName, filepath, formatArchiveSize(len(data)), saved), nil
		}
		entries, listErr := ListArchiveEntries(buffer, format)
		if listErr != nil {
			if archiveErr, ok := listErr.(*ArchiveError); ok {
				nextStep := archiveErr.Hint
				if nextStep == "" {
					nextStep = "check the archive opens with the matching CLI tool in Bash"
				}
				return formatToolError(
					fmt.Sprintf("cannot read %s: %s", filepath, archiveErr.Message),
					archiveErr.Message,
					nextStep,
				), nil
			}
			return formatToolError(
				fmt.Sprintf("reading archive %s failed", filepath),
				fmt.Sprint(listErr),
				"check the path and that the archive is a valid zip or tar file",
			), nil
		}
		shown := entries
		if len(shown) > maxListedEntries {
			shown = shown[:maxListedEntries]
		}
		lines := make([]string, 0, len(shown))
		for _, entry := range shown {
			if entry.Directory {
				lines = append(lines, fmt.Sprintf("%s (dir)", entry.Name))
				continue
			}
			compressed := ""
			if entry.CompressedSize != 0 {
				compressed = fmt.Sprintf(", %s compressed", formatArchiveSize(entry.CompressedSize))
			}
			lines = append(lines, fmt.Sprintf("%s (%s%s)", entry.Name, formatArchiveSize(entry.Size), compressed))
		}
		omitted := ""
		if len(entries) > len(shown) {
			omitted = fmt.Sprintf("\n\n[Truncated: %d more entries not listed. Use Bash (unzip -l / tar -tzf) for the full listing.]", len(entries)-len(shown))
		}
		body := strings.Join(lines, "\n")
		return fmt.Sprintf("Entries in %s (%s, %d total):\n%s%s", filepath, format, len(entries), body, omitted), nil
	},
}

// formatWithCommas 按 JS toLocaleString 的方式分组千分位。
func formatWithCommas(value int) string {
	text := fmt.Sprintf("%d", value)
	negative := strings.HasPrefix(text, "-")
	if negative {
		text = text[1:]
	}
	var b strings.Builder
	for i, r := range text {
		if i > 0 && (len(text)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if negative {
		return "-" + b.String()
	}
	return b.String()
}
