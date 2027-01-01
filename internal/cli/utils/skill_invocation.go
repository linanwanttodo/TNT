// 技能调用输入的唯一构造点：斜杠处理器、裸 /name 分发和输入框的 skill: 上下文都向模型发同一句 prompt。
//
// 来源：extensions/cli/src/utils/skillInvocation.ts
package utils

import (
	"fmt"
	"strings"

	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

// SkillContextPrefix 是输入框里引用一条技能上下文的 token 前缀。
const SkillContextPrefix = "skill:"

// BuildSkillInvocationInput 生成让模型通过 Skills 工具加载指定技能的输入文本。
func BuildSkillInvocationInput(name string) string {
	return fmt.Sprintf(`Load the skill using the **Skills** tool and then set the **skill_name** parameter to "%s".`, name)
}

// ExpandSkillContexts 把消息里的 `skill:<name>` token 换成对应的技能调用指令；
// 未知或已停用的技能名原样保留，用户能看到自己打的内容。
func ExpandSkillContexts(message string) string {
	if !strings.Contains(message, SkillContextPrefix) {
		return message
	}
	enabled := map[string]bool{}
	for _, skill := range coreutils.LoadMarkdownSkills().Skills {
		if skill.Enabled == nil || *skill.Enabled {
			enabled[strings.ToLower(strings.TrimSpace(skill.Name))] = true
		}
	}
	if len(enabled) == 0 {
		return message
	}
	parts := strings.SplitAfter(message, " ")
	for i, part := range parts {
		separator := ""
		token := part
		if strings.HasSuffix(token, " ") {
			separator = " "
			token = strings.TrimSuffix(token, " ")
		}
		name, ok := strings.CutPrefix(token, SkillContextPrefix)
		if !ok || !enabled[strings.ToLower(strings.TrimSpace(name))] {
			continue
		}
		parts[i] = BuildSkillInvocationInput(name) + separator
	}
	return strings.Join(parts, "")
}
