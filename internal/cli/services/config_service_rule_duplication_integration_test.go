// 规则不重复集成测试：包标识符规则进入注入包，字符串规则进入 additional.rules。
// 来源：extensions/cli/src/services/ConfigService.ruleDuplication.integration.test.ts
package services

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/commands"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func TestConfigServiceRuleDuplication(t *testing.T) {
	t.Run("does not duplicate rules when using --rule flag", func(t *testing.T) {
		service := coreservices.NewConfigService()
		result := service.GetAdditionalBlocksFromOptions(&commands.BaseCommandOptions{Rule: []string{"nate/spanish"}}, nil)
		if len(result.PackageIdentifiers) != 1 {
			t.Fatalf("package identifiers = %+v", result.PackageIdentifiers)
		}
		rules, _ := result.Additional["rules"].([]any)
		if len(rules) != 0 {
			t.Fatalf("additional rules = %+v", rules)
		}
	})

	t.Run("merges command-line string rules with existing config rules", func(t *testing.T) {
		service := coreservices.NewConfigService()
		result := service.GetAdditionalBlocksFromOptions(&commands.BaseCommandOptions{Rule: []string{"nate/spanish", "direct-rule"}}, nil)
		if len(result.PackageIdentifiers) != 1 {
			t.Fatalf("package identifiers = %+v", result.PackageIdentifiers)
		}
		rules, _ := result.Additional["rules"].([]any)
		if len(rules) != 1 || rules[0] != "direct-rule" {
			t.Fatalf("additional rules = %+v", rules)
		}
	})

	t.Run("processes package identifiers for hub rules", func(t *testing.T) {
		service := coreservices.NewConfigService()
		result := service.GetAdditionalBlocksFromOptions(&commands.BaseCommandOptions{Rule: []string{"nate/spanish"}}, nil)
		if len(result.PackageIdentifiers) != 1 {
			t.Fatalf("package identifiers = %+v", result.PackageIdentifiers)
		}
		rules, _ := result.Additional["rules"].([]any)
		if len(rules) != 0 {
			t.Fatalf("additional rules = %+v", rules)
		}
	})
}
