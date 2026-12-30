// 自评权限工具可达性：声明 evaluateToolCallPolicy 的工具必须出现在权限层读取的注册表里。
// 来源：extensions/cli/src/permissions/dynamicPolicyReachability.test.ts
//
// 移植说明：TS 递归扫描 core/tools/*.ts 的结构化声明；Go 侧扫描 internal/core/tools
// 下的非测试 .go 文件（含 definitions 子目录），按 `Name: "..."` 取工具名。
package permissions

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/tools"
)

type declaringTool struct {
	file     string
	toolName string
}

var goToolNamePattern = regexp.MustCompile(`(?m)^\s*Name:\s*"([^"]+)"`)

func declaringPolicyTools(t *testing.T) []declaringTool {
	t.Helper()
	root := filepath.Join("..", "..", "core", "tools")
	found := []declaringTool{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		text := string(data)
		if !strings.Contains(text, "EvaluateToolCallPolicy") {
			return nil
		}
		for _, match := range goToolNamePattern.FindAllStringSubmatch(text, -1) {
			found = append(found, declaringTool{file: path, toolName: match[1]})
		}
		return nil
	})
	if err != nil {
		t.Fatalf("scan tools dir: %v", err)
	}
	return found
}

func TestDynamicPolicyReachabilityDeclarantsReachable(t *testing.T) {
	declarants := declaringPolicyTools(t)
	if len(declarants) == 0 {
		t.Fatal("scan must find at least one tool declaring EvaluateToolCallPolicy")
	}
	registry := map[string]struct{}{}
	for _, tool := range tools.AllBuiltInTools() {
		if tool != nil {
			registry[tool.Name] = struct{}{}
		}
	}
	unreachable := []string{}
	for _, declarant := range declarants {
		if _, ok := registry[declarant.toolName]; !ok {
			unreachable = append(unreachable, declarant.toolName+" ("+declarant.file+")")
		}
	}
	if len(unreachable) != 0 {
		t.Fatalf("tools declaring their own policy are unreachable: %v", unreachable)
	}
}
