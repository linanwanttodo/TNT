// 斜杠命令注册表：合并多个命令贡献（首个占用者获胜）、按界面筛选、
// 补全排序与斜杠输入解析。
//
// 来源：core/commands/registry/registry.ts
package registry

import (
	"strings"
	"unicode"
)

// CommandContribution 是一个来源贡献的命令，顺序即名字认领顺序。
type CommandContribution struct {
	Source   CommandSource
	Commands []CommandDescriptor
}

// CommandConflict 表示一个名字（或别名）被多个命令争用。首次认领获胜，
// 后来的记录在此而非静默遮蔽，宿主可在 /help 或设置里提示冲突。
type CommandConflict struct {
	// Name 是被争用的名字或别名（小写）。
	Name   string              `json:"name"`
	Winner CommandDescriptor   `json:"winner"`
	Losers []CommandDescriptor `json:"losers"`
}

// CommandRegistry 是合并后的命令注册表。
type CommandRegistry struct {
	// Commands 是按认领顺序排列的全部已注册命令。
	Commands []CommandDescriptor
	// Conflicts 是名字/别名冲突列表。
	Conflicts []CommandConflict
	owners    map[string]int
}

// Get 把名字或别名（大小写不敏感、可带前导 `/`）解析为命令。
func (r *CommandRegistry) Get(name string) (CommandDescriptor, bool) {
	index, ok := r.owners[strings.ToLower(strings.TrimPrefix(name, "/"))]
	if !ok {
		return CommandDescriptor{}, false
	}
	return r.Commands[index], true
}

// ListForSurface 返回某界面上提供的命令：无 surfaces 限制的加上列出该界面的。
// 包含隐藏命令；补全过滤由 FilterCommands 负责。
func (r *CommandRegistry) ListForSurface(surface CommandSurface) []CommandDescriptor {
	result := make([]CommandDescriptor, 0, len(r.Commands))
	for _, command := range r.Commands {
		if command.Surfaces == nil {
			result = append(result, command)
			continue
		}
		for _, candidate := range command.Surfaces {
			if candidate == surface {
				result = append(result, command)
				break
			}
		}
	}
	return result
}

// CreateCommandRegistry 按给定顺序合并贡献（宿主按优先级从高到低传入：
// builtin → prompt → rule → local → skill → plugin），顺序内首个名字认领获胜。
// 名字与别名共用一个命名空间且小写比较；命令名或任一小写别名已被认领的
// 描述符整体被拒绝（记录到 Conflicts），确保已注册命令完整拥有它宣称的每个名字。
func CreateCommandRegistry(contributions []CommandContribution) *CommandRegistry {
	commands := []CommandDescriptor{}
	owners := map[string]int{}
	conflictsByName := map[string]int{}
	conflicts := []CommandConflict{}

	for _, contribution := range contributions {
		for _, descriptor := range contribution.Commands {
			claimedSet := map[string]struct{}{}
			claimed := []string{}
			addClaim := func(name string) {
				lowered := strings.ToLower(name)
				if _, seen := claimedSet[lowered]; seen {
					return
				}
				claimedSet[lowered] = struct{}{}
				claimed = append(claimed, lowered)
			}
			addClaim(descriptor.Name)
			for _, alias := range descriptor.Aliases {
				addClaim(alias)
			}

			contested := []string{}
			for _, name := range claimed {
				if _, exists := owners[name]; exists {
					contested = append(contested, name)
				}
			}

			if len(contested) > 0 {
				for _, name := range contested {
					if index, exists := conflictsByName[name]; exists {
						conflicts[index].Losers = append(conflicts[index].Losers, descriptor)
						continue
					}
					conflictsByName[name] = len(conflicts)
					conflicts = append(conflicts, CommandConflict{
						Name:   name,
						Winner: commands[owners[name]],
						Losers: []CommandDescriptor{descriptor},
					})
				}
				continue
			}

			commandIndex := len(commands)
			for _, name := range claimed {
				owners[name] = commandIndex
			}
			commands = append(commands, descriptor)
		}
	}

	return &CommandRegistry{
		Commands:  commands,
		Conflicts: conflicts,
		owners:    owners,
	}
}

// FilterCommands 为补全查询给描述符排序：大小写不敏感匹配名字与别名，
// 顺序为名字前缀 → 别名前缀 → 名字子串 → 别名子串，组内保持输入顺序。
// 隐藏命令永不补全；空查询（或裸 `/`）按输入顺序列出全部。
func FilterCommands(descriptors []CommandDescriptor, query string, limit *int) []CommandDescriptor {
	needle := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(query, "/")))
	visible := make([]CommandDescriptor, 0, len(descriptors))
	for _, descriptor := range descriptors {
		if !descriptor.Hidden {
			visible = append(visible, descriptor)
		}
	}
	if needle == "" {
		return applyLimit(visible, limit)
	}

	groups := [4][]CommandDescriptor{}
	for _, descriptor := range visible {
		name := strings.ToLower(descriptor.Name)
		aliasPrefix := false
		aliasSubstring := false
		for _, alias := range descriptor.Aliases {
			lowered := strings.ToLower(alias)
			if strings.HasPrefix(lowered, needle) {
				aliasPrefix = true
			}
			if strings.Contains(lowered, needle) {
				aliasSubstring = true
			}
		}
		switch {
		case strings.HasPrefix(name, needle):
			groups[0] = append(groups[0], descriptor)
		case aliasPrefix:
			groups[1] = append(groups[1], descriptor)
		case strings.Contains(name, needle):
			groups[2] = append(groups[2], descriptor)
		case aliasSubstring:
			groups[3] = append(groups[3], descriptor)
		}
	}
	ranked := make([]CommandDescriptor, 0, len(visible))
	for _, group := range groups {
		ranked = append(ranked, group...)
	}
	return applyLimit(ranked, limit)
}

func applyLimit(items []CommandDescriptor, limit *int) []CommandDescriptor {
	if limit == nil || *limit >= len(items) {
		return items
	}
	if *limit < 0 {
		return items[:0]
	}
	return items[:*limit]
}

// ParsedSlashInput 是解析后的斜杠输入。
type ParsedSlashInput struct {
	// Name 是按输入原样保留的命令名（无前导 `/`）。
	Name string `json:"name"`
	// NormalizedName 是小写的 name，用于注册表查找。
	NormalizedName string `json:"normalizedName"`
	// Args 是解析引号后的参数；`/title "my session"` 是一个参数。
	Args []string `json:"args"`
	// RawArgs 是命令名之后未解析的剩余部分（去掉前导空白）。
	RawArgs string `json:"rawArgs"`
}

// ParseSlashInput 解析可能的斜杠命令。只有输入最开头的 `/` 才算数，
// 前导空白或前置文本视为普通输入返回 nil；没有名字的裸 `/` 同样返回 nil。
// 名字截止于首个空白或 `/`，所以 `/usr/bin` 解析为 name=usr、rawArgs=/bin。
// 解析本身不判断是否为命令，由分发层查表决定，未命中则按普通文本给模型。
func ParseSlashInput(input string) *ParsedSlashInput {
	if !strings.HasPrefix(input, "/") {
		return nil
	}
	rest := input[1:]
	nameEnd := strings.IndexFunc(rest, func(r rune) bool {
		return unicode.IsSpace(r) || r == '/'
	})
	// IndexFunc 返回字节偏移；用它切分即可（UTF-8 边界安全）。
	name := rest
	if nameEnd != -1 {
		name = rest[:nameEnd]
	}
	if name == "" {
		return nil
	}
	rawArgs := ""
	if nameEnd != -1 {
		rawArgs = rest[nameEnd:]
	}
	rawArgs = strings.TrimLeftFunc(rawArgs, unicode.IsSpace)

	return &ParsedSlashInput{
		Name:           name,
		NormalizedName: strings.ToLower(name),
		Args:           tokenizeArgs(rawArgs),
		RawArgs:        rawArgs,
	}
}

// tokenizeArgs 按空白切分参数，处理单双引号。反斜杠只在双引号内处理，
// 且只转义 `"` 与 `\` 本身；单引号内一切按字面；引号外的反斜杠原样保留，
// 让 Windows 路径 `C:\path\file` 能通过解析。未闭合引号把剩余输入全部并入参数。
func tokenizeArgs(rawArgs string) []string {
	args := []string{}
	current := strings.Builder{}
	hasCurrent := false
	var quote rune

	runes := []rune(rawArgs)
	for i := 0; i < len(runes); i++ {
		char := runes[i]

		if quote == '\'' {
			if char == '\'' {
				quote = 0
			} else {
				current.WriteRune(char)
			}
			continue
		}

		if quote == '"' {
			if char == '"' {
				quote = 0
			} else if char == '\\' && i+1 < len(runes) && (runes[i+1] == '"' || runes[i+1] == '\\') {
				i++
				current.WriteRune(runes[i])
			} else {
				current.WriteRune(char)
			}
			continue
		}

		if char == '"' || char == '\'' {
			quote = char
			hasCurrent = true
		} else if unicode.IsSpace(char) {
			if hasCurrent {
				args = append(args, current.String())
				current.Reset()
				hasCurrent = false
			}
		} else {
			current.WriteRune(char)
			hasCurrent = true
		}
	}
	if hasCurrent {
		args = append(args, current.String())
	}
	return args
}
