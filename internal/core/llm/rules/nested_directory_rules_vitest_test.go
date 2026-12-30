// 文件用途：嵌套目录规则应用测试（目录归属 + 相对规则文件的 glob 匹配）。
// 来源：core/llm/rules/nestedDirectoryRules.vitest.ts
package rules

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestNestedDirectoryRulesApplication(t *testing.T) {
	nestedFolderRule := core.RuleWithSource{
		RuleMetadata: core.RuleMetadata{
			Name:       "Nested Folder Rule",
			Source:     "rules-block",
			SourceFile: "manual-testing-sandbox/nested-folder/rules.md",
		},
		Rule: "HELLO WORLD THIS IS A RULE",
	}
	globalRule := core.RuleWithSource{
		RuleMetadata: core.RuleMetadata{
			Name:       "Global Rule",
			Source:     "rules-block",
			SourceFile: ".tnt/rules.md",
		},
		Rule: "SOLID Design Principles - Coding Agent Guidelines",
	}

	t.Run("should apply nested directory rules to files in that directory", func(t *testing.T) {
		nestedFileContext := ruleFileContext("nested1", "manual-testing-sandbox/nested-folder/hellonested.py", `print("Hello nested")`, "hellonested.py", "Nested file")
		got := GetApplicableRules(nil, []core.RuleWithSource{nestedFolderRule, globalRule}, []core.ContextItemWithID{nestedFileContext}, nil)
		if len(got) != 2 || !containsRuleName(got, "Global Rule") || !containsRuleName(got, "Nested Folder Rule") {
			t.Fatalf("got %v", ruleNames(got))
		}
	})

	t.Run("should also work with file references in messages", func(t *testing.T) {
		messageWithNestedFile := core.ChatMessage{
			Role:    "user",
			Content: "Can you explain this file?\n```python manual-testing-sandbox/nested-folder/hellonested.py\nprint(\"Hello nested\")\n```",
		}
		got := GetApplicableRules(&messageWithNestedFile, []core.RuleWithSource{nestedFolderRule, globalRule}, nil, nil)
		if len(got) != 2 || !containsRuleName(got, "Global Rule") || !containsRuleName(got, "Nested Folder Rule") {
			t.Fatalf("got %v", ruleNames(got))
		}
	})

	t.Run("should NOT apply nested directory rules to files outside that directory", func(t *testing.T) {
		outsideFileContext := ruleFileContext("outside1", "src/utils/helper.ts", "export const helper = () => {...}", "helper.ts", "Helper file")
		got := GetApplicableRules(nil, []core.RuleWithSource{nestedFolderRule, globalRule}, []core.ContextItemWithID{outsideFileContext}, nil)
		if !containsRuleName(got, "Global Rule") || containsRuleName(got, "Nested Folder Rule") {
			t.Fatalf("got %v", ruleNames(got))
		}
	})

	t.Run("should apply glob patterns relative to rules.md location", func(t *testing.T) {
		srcPythonRule := core.RuleWithSource{
			RuleMetadata: core.RuleMetadata{
				Name:       "Src Python Rule",
				Globs:      "**/*.py",
				Source:     "rules-block",
				SourceFile: "src/rules.md",
			},
			Rule: "Follow Python best practices for src directory",
		}
		utilsPythonRule := core.RuleWithSource{
			RuleMetadata: core.RuleMetadata{
				Name:       "Utils Python Rule",
				Globs:      "**/*.py",
				Source:     "rules-block",
				SourceFile: "utils/rules.md",
			},
			Rule: "Follow Python best practices for utils directory",
		}
		srcFile := ruleFileContext("python1", "src/pythonfile.py", `print("Hello")`, "pythonfile.py", "Python file in src")
		utilsFile := ruleFileContext("python2", "utils/pythonfile.py", `print("Hello")`, "pythonfile.py", "Python file in utils")
		manualFile := ruleFileContext("python3", "manual-testing-sandbox/pythonfile.py", `print("Hello")`, "pythonfile.py", "Python file in manual-testing-sandbox")

		got := GetApplicableRules(nil, []core.RuleWithSource{srcPythonRule, utilsPythonRule}, []core.ContextItemWithID{srcFile}, nil)
		if !containsRuleName(got, "Src Python Rule") || containsRuleName(got, "Utils Python Rule") {
			t.Fatalf("src file: got %v", ruleNames(got))
		}

		got = GetApplicableRules(nil, []core.RuleWithSource{srcPythonRule, utilsPythonRule}, []core.ContextItemWithID{utilsFile}, nil)
		if containsRuleName(got, "Src Python Rule") || !containsRuleName(got, "Utils Python Rule") {
			t.Fatalf("utils file: got %v", ruleNames(got))
		}

		got = GetApplicableRules(nil, []core.RuleWithSource{srcPythonRule, utilsPythonRule}, []core.ContextItemWithID{manualFile}, nil)
		if containsRuleName(got, "Src Python Rule") || containsRuleName(got, "Utils Python Rule") {
			t.Fatalf("manual file: got %v", ruleNames(got))
		}
	})
}
