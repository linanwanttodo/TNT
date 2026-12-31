// 光标处的斜杠命令树解析：已完成的路径段遍历命令树，最后一个 token 是待补全前缀，
// 带自由参数叶子会关闭面板。支持任意层级。
//
// 来源：extensions/cli/src/ui/slashCommandParser.ts
package ui

import (
	"sort"
	"strings"
)

// SlashParse 是斜杠解析结果。
type SlashParse struct {
	// Leaf 是光标位于其参数内时已完成的叶子命令。
	Leaf *SlashCommand
	// Filter 是待补全的前缀 token。
	Filter string
	// Level 是当前层级的命令。
	Level []SlashCommand
	// Path 是已完成的父路径，用于层级标签和运行叶子。
	Path []string
	// Active 表示面板是否应显示。
	Active bool
	// TrailingSpace 表示文本以分隔符结尾，下一段是子命令。
	TrailingSpace bool
}

func asCommands(subcommands []SlashCommand) []SlashCommand {
	out := make([]SlashCommand, 0, len(subcommands))
	for _, child := range subcommands {
		out = append(out, SlashCommand{
			Name:        child.Name,
			Description: child.Description,
			Category:    "system",
		})
	}
	return out
}

func matchesCommand(command SlashCommand, token string) bool {
	return strings.EqualFold(command.Name, token)
}

func inactiveSlashParse() SlashParse {
	return SlashParse{
		Active:        false,
		Level:         []SlashCommand{},
		Filter:        "",
		Path:          []string{},
		Leaf:          nil,
		TrailingSpace: false,
	}
}

// ParseSlashInput 在给定光标位置解析斜杠输入。
func ParseSlashInput(text string, cursor int, commands []SlashCommand) SlashParse {
	inactive := inactiveSlashParse()

	beforeCursor := strings.TrimLeft(sliceRunes(text, 0, cursor), " \t\r\n\v\f")
	if !strings.HasPrefix(beforeCursor, "/") {
		return inactive
	}

	body := beforeCursor[1:]
	trailingSpace := len(body) > 0 && isSpaceByte(body[len(body)-1])
	fields := strings.Fields(body)
	parts := append([]string{}, fields...)
	partial := ""
	if trailingSpace {
		partial = ""
	} else if len(parts) > 0 {
		partial = parts[len(parts)-1]
		parts = parts[:len(parts)-1]
	}
	completedParts := parts

	level := commands
	var leaf *SlashCommand

	for _, part := range completedParts {
		var found *SlashCommand
		for i := range level {
			if matchesCommand(level[i], part) {
				found = &level[i]
				break
			}
		}
		if found == nil {
			// 叶子命令的自由参数：不显示面板。
			return inactive
		}
		leaf = found
		level = asCommands(found.Subcommands)
		if len(level) == 0 {
			// 命令接收自由参数；面板属于命令本身，而不是后面的文本。
			return inactive
		}
	}

	// 精确的无参数叶子在补全时保留自己的行；带尾随空格时读者已进入其子级。
	var exact *SlashCommand
	for i := range level {
		if matchesCommand(level[i], partial) {
			exact = &level[i]
			break
		}
	}
	if exact != nil && !trailingSpace && sameCommandSlice(level, commands) && len(partial) > 0 {
		return SlashParse{
			Active:        true,
			Level:         level,
			Filter:        partial,
			Path:          completedParts,
			Leaf:          nil,
			TrailingSpace: trailingSpace,
		}
	}

	resultLeaf := leaf
	if !trailingSpace {
		resultLeaf = nil
	}
	return SlashParse{
		Active:        true,
		Level:         level,
		Filter:        partial,
		Path:          completedParts,
		Leaf:          resultLeaf,
		TrailingSpace: trailingSpace,
	}
}

func isSpaceByte(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\v' || b == '\f'
}

func sliceRunes(s string, start, end int) string {
	runes := []rune(s)
	if start < 0 {
		start = 0
	}
	if end > len(runes) {
		end = len(runes)
	}
	if start >= end {
		return ""
	}
	return string(runes[start:end])
}

// sameCommandSlice 判断两个切片是否是同一个底层数组（TS 的 level === commands）。
func sameCommandSlice(a, b []SlashCommand) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 {
		return true
	}
	return &a[0] == &b[0]
}

// FilterSlashLevel 按名称或描述过滤当前层级，前缀命中优先。
func FilterSlashLevel(commands []SlashCommand, filter string) []SlashCommand {
	needle := strings.ToLower(filter)
	out := make([]SlashCommand, 0, len(commands))
	for _, command := range commands {
		if strings.Contains(strings.ToLower(command.Name), needle) ||
			strings.Contains(strings.ToLower(command.Description), needle) {
			out = append(out, command)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		aStarts := strings.HasPrefix(strings.ToLower(out[i].Name), needle)
		bStarts := strings.HasPrefix(strings.ToLower(out[j].Name), needle)
		if aStarts && !bStarts {
			return true
		}
		if !aStarts && bStarts {
			return false
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}
