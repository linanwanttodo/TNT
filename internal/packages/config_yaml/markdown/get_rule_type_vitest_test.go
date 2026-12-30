// 来源：packages/config-yaml/src/markdown/getRuleType.vitest.ts
package markdown

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

func TestGetRuleType(t *testing.T) {
	rule := func(mutate func(*schemas.RuleObject)) schemas.RuleObject {
		r := schemas.RuleObject{Rule: "Some rule content"}
		mutate(&r)
		return r
	}

	cases := []struct {
		name string
		rule schemas.RuleObject
		want RuleType
	}{
		{"no special properties", schemas.RuleObject{Rule: "Some rule content"}, RuleTypeAlways},
		{"alwaysApply true", rule(func(r *schemas.RuleObject) { r.AlwaysApply = boolPtr(true) }), RuleTypeAlways},
		{"alwaysApply undefined", rule(func(r *schemas.RuleObject) {}), RuleTypeAlways},
		{"globs array", rule(func(r *schemas.RuleObject) { r.Globs = []any{"*.ts"} }), RuleTypeAutoAttached},
		{"regex string", rule(func(r *schemas.RuleObject) { r.Regex = "useEffect" }), RuleTypeAutoAttached},
		{"globs and regex", rule(func(r *schemas.RuleObject) { r.Globs = []any{"*.tsx"}; r.Regex = "useState" }), RuleTypeAutoAttached},
		{"prioritize auto attached", rule(func(r *schemas.RuleObject) {
			r.Globs = []any{"*.ts"}
			r.Description = stringPtr("Some description")
			r.AlwaysApply = boolPtr(false)
		}), RuleTypeAutoAttached},
		{"string globs", rule(func(r *schemas.RuleObject) { r.Globs = "*.js" }), RuleTypeAutoAttached},
		{"array regex", rule(func(r *schemas.RuleObject) { r.Regex = []any{"pattern1", "pattern2"} }), RuleTypeAutoAttached},
		{"agent requested", rule(func(r *schemas.RuleObject) {
			r.Description = stringPtr("Helpful for testing")
			r.AlwaysApply = boolPtr(false)
		}), RuleTypeAgentRequested},
		{"description alwaysApply true", rule(func(r *schemas.RuleObject) {
			r.Description = stringPtr("Helpful for testing")
			r.AlwaysApply = boolPtr(true)
		}), RuleTypeAlways},
		{"description alwaysApply undefined", rule(func(r *schemas.RuleObject) { r.Description = stringPtr("Helpful for testing") }), RuleTypeAlways},
		{"manual", rule(func(r *schemas.RuleObject) { r.AlwaysApply = boolPtr(false) }), RuleTypeManual},
		{"manual not when description", rule(func(r *schemas.RuleObject) {
			r.Description = stringPtr("Some description")
			r.AlwaysApply = boolPtr(false)
		}), RuleTypeAgentRequested},
		{"empty rule object", schemas.RuleObject{}, RuleTypeAlways},
		{"empty string globs", rule(func(r *schemas.RuleObject) { r.Globs = "" }), RuleTypeAlways},
		{"empty array globs", rule(func(r *schemas.RuleObject) { r.Globs = []any{} }), RuleTypeAlways},
		{"empty string regex", rule(func(r *schemas.RuleObject) { r.Regex = "" }), RuleTypeAlways},
		{"empty array regex", rule(func(r *schemas.RuleObject) { r.Regex = []any{} }), RuleTypeAlways},
		{"empty description", rule(func(r *schemas.RuleObject) { r.Description = stringPtr(""); r.AlwaysApply = boolPtr(false) }), RuleTypeManual},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := GetRuleType(tc.rule); got != tc.want {
				t.Fatalf("GetRuleType = %q, want %q", got, tc.want)
			}
		})
	}
}
