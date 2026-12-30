// 加载与代码就近放置的 rules.md 文件，并提供缓存/更新/删除接口。
// 来源：core/config/markdown/loadCodebaseRules.ts
package markdown

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// walkDirsFn 允许测试替换目录遍历（对应 TS 测试 mock walkDirs）。
var walkDirsFn = config.WalkDirs

// CodebaseRulesCache 缓存就近 rules.md 解析出的规则（单例）。
type CodebaseRulesCache struct {
	mu     sync.Mutex
	Rules  []core.RuleWithSource
	Errors []config.ConfigValidationError
}

var (
	codebaseRulesCacheOnce     sync.Once
	codebaseRulesCacheInstance *CodebaseRulesCache
)

// GetCodebaseRulesCacheInstance 返回单例缓存（对应 TS 的 CodebaseRulesCache.getInstance()）。
func GetCodebaseRulesCacheInstance() *CodebaseRulesCache {
	codebaseRulesCacheOnce.Do(func() {
		codebaseRulesCacheInstance = &CodebaseRulesCache{
			Rules:  []core.RuleWithSource{},
			Errors: []config.ConfigValidationError{},
		}
	})
	return codebaseRulesCacheInstance
}

// Refresh 重新加载全部就近规则。
func (c *CodebaseRulesCache) Refresh(ctx context.Context, ide core.IDE) {
	rules, errorsList := LoadCodebaseRules(ctx, ide)
	c.mu.Lock()
	c.Rules = rules
	c.Errors = errorsList
	c.mu.Unlock()
}

// Update 更新单个 rules.md 对应的规则。
func (c *CodebaseRulesCache) Update(ctx context.Context, ide core.IDE, uri string) error {
	content, err := ide.ReadFile(ctx, uri)
	if err != nil {
		return err
	}
	workspaceDirs, err := ide.GetWorkspaceDirs(ctx)
	if err != nil {
		return err
	}
	found, err := util.FindURIInDirs(uri, workspaceDirs)
	if err != nil {
		return err
	}
	if found.FoundInDir == nil {
		fmt.Fprintf(os.Stderr, "Failed to load codebase rule %s: URI not found in workspace\n", uri)
	}
	rule := markdownToRule(content, uri, found.RelativePathOrBasename)
	rule.Source = "colocated-markdown"
	rule.SourceFile = uri
	c.mu.Lock()
	matchIdx := -1
	for i, existing := range c.Rules {
		if existing.SourceFile == uri {
			matchIdx = i
			break
		}
	}
	if matchIdx == -1 {
		c.Rules = append(c.Rules, rule)
	} else {
		c.Rules[matchIdx] = rule
	}
	c.mu.Unlock()
	return nil
}

// Remove 删除某个文件对应的缓存规则。
func (c *CodebaseRulesCache) Remove(uri string) {
	c.mu.Lock()
	filtered := make([]core.RuleWithSource, 0, len(c.Rules))
	for _, rule := range c.Rules {
		if rule.SourceFile != uri {
			filtered = append(filtered, rule)
		}
	}
	c.Rules = filtered
	c.mu.Unlock()
}

// LoadCodebaseRules 扫描工作区并加载所有就近放置的 rules.md。
func LoadCodebaseRules(ctx context.Context, ide core.IDE) ([]core.RuleWithSource, []config.ConfigValidationError) {
	errorsList := []config.ConfigValidationError{}
	rules := []core.RuleWithSource{}

	allFiles, err := walkDirsFn(ctx, ide)
	if err != nil {
		errorsList = append(errorsList, config.ConfigValidationError{
			Fatal:   false,
			Message: fmt.Sprintf("Error loading colocated rule files: %v", err),
		})
		return rules, errorsList
	}

	for _, filePath := range allFiles {
		if util.GetURIPathBasename(filePath) != config.RulesMarkdownFilename {
			continue
		}
		content, readErr := ide.ReadFile(ctx, filePath)
		if readErr != nil {
			errorsList = append(errorsList, config.ConfigValidationError{
				Fatal:   false,
				Message: fmt.Sprintf("Failed to parse colocated rule file %s: %v", filePath, readErr),
			})
			continue
		}
		workspaceDirs, dirsErr := ide.GetWorkspaceDirs(ctx)
		if dirsErr != nil {
			errorsList = append(errorsList, config.ConfigValidationError{
				Fatal:   false,
				Message: fmt.Sprintf("Failed to parse colocated rule file %s: %v", filePath, dirsErr),
			})
			continue
		}
		found, findErr := util.FindURIInDirs(filePath, workspaceDirs)
		if findErr != nil {
			errorsList = append(errorsList, config.ConfigValidationError{
				Fatal:   false,
				Message: fmt.Sprintf("Failed to parse colocated rule file %s: %v", filePath, findErr),
			})
			continue
		}
		if found.FoundInDir == nil {
			fmt.Fprintf(os.Stderr, "Failed to load codebase rule %s: URI not found in workspace dirs\n", found.URI)
			continue
		}
		parentDir := ""
		if lastSlash := strings.LastIndex(found.RelativePathOrBasename, "/"); lastSlash >= 0 {
			parentDir = found.RelativePathOrBasename[:lastSlash]
		}
		rule := markdownToRule(content, found.URI, parentDir)
		rule.Source = "colocated-markdown"
		rule.SourceFile = filePath
		rules = append(rules, rule)
	}

	return rules, errorsList
}
