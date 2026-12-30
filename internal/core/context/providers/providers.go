// 上下文提供者注册表：按名称查提供者并集中导出全部内置提供者。
//
// 来源：core/context/providers/index.ts
package providers

import (
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/context/providers/jiraissuescontextprovider"
	"github.com/linanwanttodo/TNT/internal/core/context/retrieval"
)

// ContextProviderConstructor 按选项构造一个上下文提供者实例。
type ContextProviderConstructor func(options map[string]any) core.IContextProvider

// ContextProviderClass 对应 TS 里的提供者类：静态 description 加构造器。
type ContextProviderClass struct {
	Description core.ContextProviderDescription
	New         ContextProviderConstructor
}

func providerClass(description core.ContextProviderDescription, newProvider ContextProviderConstructor) ContextProviderClass {
	return ContextProviderClass{Description: description, New: newProvider}
}

// Providers 是全部内置提供者，顺序与 TS 保持一致。
// 注释中提到的 CodeOutlineContextProvider / CodeHighlightsContextProvider 因缺陷暂不包含。
var Providers = []ContextProviderClass{
	providerClass(fileDescription, func(options map[string]any) core.IContextProvider { return NewFileContextProvider(options) }),
	providerClass(diffDescription, func(options map[string]any) core.IContextProvider { return NewDiffContextProvider(options) }),
	providerClass(fileTreeDescription, func(options map[string]any) core.IContextProvider { return NewFileTreeContextProvider(options) }),
	providerClass(githubIssuesDescription, func(options map[string]any) core.IContextProvider { return NewGitHubIssuesContextProvider(options) }),
	providerClass(googleDescription, func(options map[string]any) core.IContextProvider { return NewGoogleContextProvider(options) }),
	providerClass(terminalDescription, func(options map[string]any) core.IContextProvider { return NewTerminalContextProvider(options) }),
	providerClass(debugDescription, func(options map[string]any) core.IContextProvider { return NewDebugLocalsProvider(options) }),
	providerClass(openFilesDescription, func(options map[string]any) core.IContextProvider { return NewOpenFilesContextProvider(options) }),
	providerClass(httpDescription, func(options map[string]any) core.IContextProvider { return NewHttpContextProvider(options) }),
	providerClass(searchDescription, func(options map[string]any) core.IContextProvider { return NewSearchContextProvider(options) }),
	providerClass(osDescription, func(options map[string]any) core.IContextProvider { return NewOSContextProvider(options) }),
	providerClass(problemsDescription, func(options map[string]any) core.IContextProvider { return NewProblemsContextProvider(options) }),
	providerClass(folderDescription, func(options map[string]any) core.IContextProvider { return NewFolderContextProvider(options) }),
	providerClass(docsDescription, func(options map[string]any) core.IContextProvider { return NewDocsContextProvider(options) }),
	providerClass(gitLabMRDescription, func(options map[string]any) core.IContextProvider {
		return NewGitLabMergeRequestContextProvider(options)
	}),
	providerClass(jiraissuescontextprovider.Description, func(options map[string]any) core.IContextProvider {
		return jiraissuescontextprovider.NewJiraIssuesContextProvider(options)
	}),
	providerClass(postgresDescription, func(options map[string]any) core.IContextProvider { return NewPostgresContextProvider(options) }),
	providerClass(databaseDescription, func(options map[string]any) core.IContextProvider { return NewDatabaseContextProvider(options) }),
	providerClass(codebaseDescription, func(options map[string]any) core.IContextProvider { return NewCodebaseContextProvider(options) }),
	providerClass(codeDescription, func(options map[string]any) core.IContextProvider { return NewCodeContextProvider(options) }),
	providerClass(currentFileDescription, func(options map[string]any) core.IContextProvider { return NewCurrentFileContextProvider(options) }),
	providerClass(urlDescription, func(options map[string]any) core.IContextProvider { return NewURLContextProvider(options) }),
	providerClass(repoMapDescription, func(options map[string]any) core.IContextProvider { return NewRepoMapContextProvider(options) }),
	providerClass(discordDescription, func(options map[string]any) core.IContextProvider { return NewDiscordContextProvider(options) }),
	providerClass(greptileDescription, func(options map[string]any) core.IContextProvider { return NewGreptileContextProvider(options) }),
	providerClass(mcpDescription, func(options map[string]any) core.IContextProvider { return NewMCPContextProvider(options) }),
	providerClass(gitCommitDescription, func(options map[string]any) core.IContextProvider { return NewGitCommitContextProvider(options) }),
	providerClass(clipboardDescription, func(options map[string]any) core.IContextProvider { return NewClipboardContextProvider(options) }),
	providerClass(rulesDescription, func(options map[string]any) core.IContextProvider { return NewRulesContextProvider(options) }),
}

// ContextProviderClassFromName 按标题查提供者；空条目（未初始化）直接跳过。
func ContextProviderClassFromName(name core.ContextProviderName) *ContextProviderClass {
	for i := range Providers {
		if Providers[i].Description.Title == name && name != "" {
			return &Providers[i]
		}
	}
	return nil
}

func init() {
	// codebase 提供者的检索入口现在由真实的 retrieval 包提供。
	RetrieveContextItemsFromEmbeddings = retrieval.RetrieveContextItemsFromEmbeddings
}
