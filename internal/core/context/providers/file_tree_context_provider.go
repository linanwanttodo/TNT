// 文件树上下文提供者：把工作区目录结构渲染成缩进文本交给模型。
//
// 来源：core/context/providers/FileTreeContextProvider.ts
package providers

import (
	"context"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	ctxpkg "github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// FileTreeContextProvider 提供文件树。
type FileTreeContextProvider struct {
	*ctxpkg.BaseContextProvider
}

var fileTreeDescription = core.ContextProviderDescription{
	Title:          "tree",
	DisplayTitle:   "File Tree",
	Description:    "Attach a representation of the file tree",
	Type:           core.ContextProviderTypeNormal,
	RenderInlineAs: "",
}

// NewFileTreeContextProvider 创建 tree 提供者。
func NewFileTreeContextProvider(options map[string]any) *FileTreeContextProvider {
	return &FileTreeContextProvider{
		BaseContextProvider: ctxpkg.NewBaseContextProvider(options, fileTreeDescription),
	}
}

// directoryNode 是文件树节点；子目录用 map 索引避免重复线性查找。
type directoryNode struct {
	name        string
	files       []string
	directories []*directoryNode
	dirIndex    map[string]*directoryNode
}

func newDirectoryNode(name string) *directoryNode {
	return &directoryNode{name: name, dirIndex: map[string]*directoryNode{}}
}

func (n *directoryNode) child(name string) *directoryNode {
	if existing, ok := n.dirIndex[name]; ok {
		return existing
	}
	child := newDirectoryNode(name)
	n.dirIndex[name] = child
	n.directories = append(n.directories, child)
	return child
}

// formatFileTree 先输出文件，再按加入顺序递归输出子目录。
func formatFileTree(tree *directoryNode, indentation string) string {
	var builder strings.Builder
	for _, file := range tree.files {
		builder.WriteString(indentation)
		builder.WriteString(file)
		builder.WriteString("\n")
	}
	for _, directory := range tree.directories {
		builder.WriteString(indentation)
		builder.WriteString(directory.name)
		builder.WriteString("/\n")
		builder.WriteString(formatFileTree(directory, indentation+"  "))
	}
	return builder.String()
}

// GetContextItems 遍历各工作区目录并合并成一段文件树文本。
func (p *FileTreeContextProvider) GetContextItems(ctx context.Context, query string, extras core.ContextProviderExtras) ([]core.ContextItem, error) {
	workspaceDirs, err := extras.IDE.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, err
	}
	trees := make([]string, 0, len(workspaceDirs))
	for _, workspaceDir := range workspaceDirs {
		root := newDirectoryNode(util.GetURIPathBasename(workspaceDir))
		uris, err := walkDir(ctx, extras.IDE, workspaceDir, &walkOptions{source: "get context items - file tree"})
		if err != nil {
			return nil, err
		}
		for _, uri := range uris {
			found, err := util.FindURIInDirs(uri, []string{workspaceDir})
			relative := util.GetURIPathBasename(uri)
			if err == nil {
				relative = found.RelativePathOrBasename
			}
			parts := strings.Split(relative, "/")
			current := root
			for _, part := range parts[:len(parts)-1] {
				current = current.child(part)
			}
			current.files = append(current.files, parts[len(parts)-1])
		}
		trees = append(trees, formatFileTree(root, ""))
	}
	return []core.ContextItem{{
		Content:     "Here is a file tree of the current workspace:\n\n" + strings.Join(trees, "\n\n"),
		Name:        "File Tree",
		Description: "File Tree",
	}}, nil
}
