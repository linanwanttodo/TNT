// 提示词画像的 i18n 文案测试：每个可选画像在所有 locale 下都有可读文案。
//
// 来源：extensions/cli/src/agent/promptProfiles.test.ts
package agent_test

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/prompt"
)

func TestPromptProfileI18n(t *testing.T) {
	for _, profile := range prompt.PromptProfiles {
		description := i18n.T("profile.desc."+profile, nil)
		if strings.Contains(description, "profile.desc.") {
			t.Errorf("profile %q missing copy: %q", profile, description)
		}
		if description == "" {
			t.Errorf("profile %q has empty copy", profile)
		}
	}
}
