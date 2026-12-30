// 技能调用输入构造函数的小测试。
//
// 来源：extensions/cli/src/utils/skillInvocation.ts
package utils

import "testing"

func TestBuildSkillInvocationInput(t *testing.T) {
	want := `Load the skill using the **Skills** tool and then set the **skill_name** parameter to "git-helper".`
	if got := BuildSkillInvocationInput("git-helper"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
