// 系统提示词分段工具：把拼接好的前缀切回各段、并说出两次构建之间哪一段动了。
// 这些工具不碰服务也不读设置，与 system_message.go 里的构造逻辑分开放。
//
// 来源：core/prompt/systemMessageSections.ts
package prompt

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// SectionKind 描述一段在会话运行期间可以怎么变：
// stable 只在发版时变；volatile 随用户操作变；diffable 是有上一版可比的 volatile，
// 变化可以写成增量而不是重写整个前缀。
type SectionKind string

const (
	SectionKindStable   SectionKind = "stable"
	SectionKindVolatile SectionKind = "volatile"
	SectionKindDiffable SectionKind = "diffable"
)

// SectionKinds 是合法的段类型（对应 TS 的 SECTION_KINDS）。
var SectionKinds = []SectionKind{SectionKindStable, SectionKindVolatile, SectionKindDiffable}

// SectionDefinition 是一段的定义：id、可变类型与构建函数。
type SectionDefinition struct {
	ID    string
	Kind  SectionKind
	Build func(input SystemMessageAssemblyInput) []SystemMessageSection
}

// CreateSectionRegistry 冻结一份段注册表，拒绝这张表长大后容易犯的三个错：
// 两个定义抢同一个 id、id 为空、没声明可变类型。
func CreateSectionRegistry(definitions []SectionDefinition) ([]SectionDefinition, error) {
	seen := map[string]struct{}{}
	for _, definition := range definitions {
		if definition.ID == "" {
			return nil, errors.New("A system message section definition has an empty id")
		}
		if _, duplicate := seen[definition.ID]; duplicate {
			return nil, fmt.Errorf("Duplicate system message section id: %s", definition.ID)
		}
		seen[definition.ID] = struct{}{}
		known := false
		for _, kind := range SectionKinds {
			if definition.Kind == kind {
				known = true
				break
			}
		}
		if !known {
			return nil, fmt.Errorf("System message section %s has an unknown kind: %s", definition.ID, string(definition.Kind))
		}
	}
	return append([]SectionDefinition{}, definitions...), nil
}

// SystemSectionMarker 是一段在前缀里的自我宣告。
type SystemSectionMarker struct {
	Name   string
	Marker string
}

// SystemSectionMarkers 是各段在前缀里宣告自己的标记：报告按这些宣告把前缀读回来，
// 而不是再维护一份“谁在哪”的清单。
var SystemSectionMarkers = []SystemSectionMarker{
	{Name: "planMode", Marker: `<context name="planMode">`},
	{Name: "promptProfile", Marker: `<context name="profile">`},
	{Name: "headless", Marker: "IMPORTANT: You are running in headless mode"},
	{Name: "jsonOutput", Marker: "IMPORTANT: You are operating in JSON output mode"},
	{Name: "outputStyle", Marker: `<context name="outputStyle"`},
	{Name: "fullMode", Marker: `<context name="fullMode">`},
	{Name: "userRules", Marker: `<context name="userRules">`},
	{Name: "environment", Marker: "Here is useful information about the environment you are running in:"},
}

// sectionSplit 是切开后的前缀：按文档顺序的名字与各段文本。
type sectionSplit struct {
	names []string
	parts map[string]string
}

func splitSystemMessageSections(text string) sectionSplit {
	type foundEntry struct {
		name   string
		marker int
	}
	found := []foundEntry{}
	for _, entry := range SystemSectionMarkers {
		at := strings.Index(text, entry.Marker)
		if at >= 0 {
			found = append(found, foundEntry{name: entry.Name, marker: at})
		}
	}
	sort.SliceStable(found, func(a, b int) bool { return found[a].marker < found[b].marker })

	split := sectionSplit{parts: map[string]string{}}
	if len(found) > 0 {
		split.parts["base"] = text[:found[0].marker]
	} else {
		split.parts["base"] = text
	}
	split.names = append(split.names, "base")
	for index, entry := range found {
		end := len(text)
		if index+1 < len(found) {
			end = found[index+1].marker
		}
		split.parts[entry.name] = text[entry.marker:end]
		split.names = append(split.names, entry.name)
	}
	return split
}

// SplitSystemMessageBySections 把前缀切回各段，按段名索引。
func SplitSystemMessageBySections(text string) map[string]string {
	return splitSystemMessageSections(text).parts
}

// DescribeSystemMessageTextChange 按文档顺序说出两次构建之间哪几段不同。
// prefixState 只能说明系统提示词动了，这里才告诉用户是他们自己的哪个文件动了。
// 两个文本相同时返回空串。
func DescribeSystemMessageTextChange(previous, current string) string {
	if previous == current {
		return ""
	}
	before := splitSystemMessageSections(previous)
	after := splitSystemMessageSections(current)
	moved := []string{}

	for _, name := range after.names {
		was, existed := before.parts[name]
		if !existed {
			moved = append(moved, name+" added")
		} else if strings.TrimSpace(was) != strings.TrimSpace(after.parts[name]) {
			moved = append(moved, name+" rewritten")
		}
	}
	for _, name := range before.names {
		if _, stillThere := after.parts[name]; !stillThere {
			moved = append(moved, name+" dropped")
		}
	}
	return strings.Join(moved, "; ")
}

// JoinSystemMessageSections 把各段文本按顺序拼成一个系统提示词。
func JoinSystemMessageSections(sections []SystemMessageSection) string {
	var builder strings.Builder
	for _, section := range sections {
		builder.WriteString(section.Text)
	}
	return builder.String()
}

// DescribeSystemMessageChange 按新构建的顺序说出两次构建之间哪几段动了：
// “systemMessage changed” 对用户毫无信息，“userRules rewritten” 才告诉他要停手的是哪个文件。
func DescribeSystemMessageChange(previous, next []SystemMessageSection) string {
	before := map[string]SystemMessageSection{}
	beforeNames := []string{}
	for _, section := range previous {
		if _, exists := before[section.Name]; !exists {
			beforeNames = append(beforeNames, section.Name)
		}
		before[section.Name] = section
	}
	after := map[string]struct{}{}
	for _, section := range next {
		after[section.Name] = struct{}{}
	}

	moved := []string{}
	for _, section := range next {
		was, existed := before[section.Name]
		if !existed {
			moved = append(moved, section.Name+" added")
		} else if was.Text != section.Text {
			moved = append(moved, section.Name+" rewritten")
		}
		delete(before, section.Name)
	}
	for _, name := range beforeNames {
		if _, stillThere := after[name]; !stillThere {
			moved = append(moved, name+" dropped")
		}
	}
	return strings.Join(moved, "; ")
}
