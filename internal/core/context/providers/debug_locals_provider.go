// 调试器上下文提供者：返回暂停线程的局部变量与顶层调用栈源码。
//
// 来源：core/context/providers/DebugLocalsProvider.ts
package providers

import (
	"context"
	"fmt"
	"strconv"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
)

// DebugLocalsProvider 提供调试局部变量。
type DebugLocalsProvider struct {
	*ctxpkg.BaseContextProvider
}

var debugDescription = core.ContextProviderDescription{
	Title:          "debugger",
	DisplayTitle:   "Debugger",
	Description:    "Local variables",
	Type:           core.ContextProviderTypeSubmenu,
	RenderInlineAs: "",
}

// NewDebugLocalsProvider 创建调试器提供者。
func NewDebugLocalsProvider(options map[string]any) *DebugLocalsProvider {
	return &DebugLocalsProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, debugDescription),
	}
}

// GetContextItems 按 query 中的线程号返回局部变量与调用栈。
func (p *DebugLocalsProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	threadIndex, _ := strconv.Atoi(providerTrimSpace(query))
	localVariables, err := extras.IDE.GetDebugLocals(ctx, threadIndex)
	if err != nil {
		return nil, err
	}
	threadName := ""
	threads, err := extras.IDE.GetAvailableThreads(ctx)
	if err != nil {
		return nil, err
	}
	for _, thread := range threads {
		if thread.ID == threadIndex {
			threadName = thread.Name
			break
		}
	}
	stackDepth := 3
	if value, ok := p.Options["stackDepth"]; ok {
		if parsed, ok := providerToInt(value); ok && parsed != 0 {
			stackDepth = parsed
		}
	}
	callStacksSources, err := extras.IDE.GetTopLevelCallStackSources(ctx, threadIndex, stackDepth)
	if err != nil {
		return nil, err
	}
	callStackContents := ""
	for index, source := range callStacksSources {
		callStackContents = fmt.Sprintf("%s\n\ncall stack %d\n```\n%s\n```", callStackContents, index, source)
	}
	content := fmt.Sprintf(
		"This is a paused thread: %s\nCurrent local variable contents: \n%s.\nCurrent top level call stacks: %s",
		threadName, localVariables, callStackContents,
	)
	return []core.ContextItem{{
		Description: "The value, name and possibly type of the local variables",
		Content:     content,
		Name:        "Debugger",
	}}, nil
}

// LoadSubmenuItems 列出可用的调试线程。
func (p *DebugLocalsProvider) LoadSubmenuItems(ctx context.Context, args core.LoadSubmenuItemsArgs) ([]core.ContextSubmenuItem, error) {
	threads, err := args.IDE.GetAvailableThreads(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]core.ContextSubmenuItem, 0, len(threads))
	for _, thread := range threads {
		id := strconv.Itoa(thread.ID)
		items = append(items, core.ContextSubmenuItem{
			ID:          id,
			Title:       thread.Name,
			Description: id,
		})
	}
	return items, nil
}
