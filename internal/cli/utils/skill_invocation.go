// 技能调用输入的唯一构造点：斜杠处理器、裸 /name 分发和技能面板都向模型发同一句 prompt。
//
// 来源：extensions/cli/src/utils/skillInvocation.ts
package utils

import "fmt"

// BuildSkillInvocationInput 生成让模型通过 Skills 工具加载指定技能的输入文本。
func BuildSkillInvocationInput(name string) string {
	return fmt.Sprintf(`Load the skill using the **Skills** tool and then set the **skill_name** parameter to "%s".`, name)
}
