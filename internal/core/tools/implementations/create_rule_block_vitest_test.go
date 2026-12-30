// 创建 rule 块实现测试：frontmatter 字段与文件名清洗。
// 来源：core/tools/implementations/createRuleBlock.vitest.ts
package implementations

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	configmarkdown "github.com/linanwanttodo/TNT/internal/packages/config_yaml/markdown"
)

type createRuleTestIDE struct {
	core.IDE
	workspaceDirs []string
	writePaths    []string
	writeContents []string
	openPaths     []string
}

func (f *createRuleTestIDE) GetWorkspaceDirs(context.Context) ([]string, error) {
	return f.workspaceDirs, nil
}

func (f *createRuleTestIDE) WriteFile(_ context.Context, path, contents string) error {
	f.writePaths = append(f.writePaths, path)
	f.writeContents = append(f.writeContents, contents)
	return nil
}

func (f *createRuleTestIDE) OpenFile(_ context.Context, path string) error {
	f.openPaths = append(f.openPaths, path)
	return nil
}

func TestCreateRuleBlockImpl(t *testing.T) {
	cases := []struct {
		name            string
		args            map[string]any
		wantFrontmatter map[string]any
		wantMarkdown    string
		wantPath        string
	}{
		{
			name: "creates a rule with glob pattern",
			args: map[string]any{
				"name":        "TypeScript Rule",
				"rule":        "Use interfaces for object shapes",
				"description": "Always use interfaces",
				"alwaysApply": true,
				"globs":       "**/*.{ts,tsx}",
			},
			wantFrontmatter: map[string]any{
				"alwaysApply": true,
				"description": "Always use interfaces",
				"globs":       "**/*.{ts,tsx}",
			},
			wantMarkdown: "Use interfaces for object shapes",
		},
		{
			name: "sanitizes rule name for filename",
			args: map[string]any{
				"name":        "Special Ch@racters & Spaces",
				"rule":        "Handle special characters",
				"description": "Test rule",
				"alwaysApply": false,
			},
			wantPath: "/.tnt/rules/special-chracters-spaces.md",
		},
		{
			name: "creates a rule with description pattern",
			args: map[string]any{
				"name":        "Description Test",
				"rule":        "This is the rule content",
				"description": "This is a detailed explanation of the rule",
				"alwaysApply": true,
			},
			wantFrontmatter: map[string]any{
				"alwaysApply": true,
				"description": "This is a detailed explanation of the rule",
			},
			wantMarkdown: "This is the rule content",
		},
		{
			name: "includes both globs and description in frontmatter",
			args: map[string]any{
				"name":        "Complete Rule",
				"rule":        "Follow this standard",
				"description": "This rule enforces our team standards",
				"alwaysApply": false,
				"globs":       "**/*.js",
			},
			wantFrontmatter: map[string]any{
				"alwaysApply": false,
				"description": "This rule enforces our team standards",
				"globs":       "**/*.js",
			},
			wantMarkdown: "Follow this standard",
		},
		{
			name: "creates a rule with alwaysApply set to false",
			args: map[string]any{
				"name":        "Conditional Rule",
				"rule":        "This rule should not always be applied",
				"description": "Optional rule",
				"alwaysApply": false,
			},
			wantFrontmatter: map[string]any{
				"alwaysApply": false,
				"description": "Optional rule",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ide := &createRuleTestIDE{workspaceDirs: []string{"/"}}
			extras := core.ToolExtras{IDE: ide}
			if _, err := CreateRuleBlockImpl(context.Background(), tc.args, extras); err != nil {
				t.Fatalf("CreateRuleBlockImpl error: %v", err)
			}
			if len(ide.writePaths) == 0 || len(ide.writeContents) == 0 {
				t.Fatalf("WriteFile was not called")
			}
			if tc.wantPath != "" && ide.writePaths[0] != tc.wantPath {
				t.Fatalf("path = %q, want %q", ide.writePaths[0], tc.wantPath)
			}
			if tc.wantFrontmatter == nil {
				return
			}
			frontmatter, markdown := configmarkdown.ParseMarkdownRule(ide.writeContents[0])
			if !reflect.DeepEqual(map[string]any(frontmatter), tc.wantFrontmatter) {
				t.Fatalf("frontmatter = %#v, want %#v", frontmatter, tc.wantFrontmatter)
			}
			if tc.wantMarkdown != "" && !strings.Contains(markdown, tc.wantMarkdown) {
				t.Fatalf("markdown %q does not contain %q", markdown, tc.wantMarkdown)
			}
		})
	}
}
