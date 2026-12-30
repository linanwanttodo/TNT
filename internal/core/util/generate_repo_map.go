// 仓库地图生成：把每个文件的路径与符号签名拼成受上下文窗口限制的文本，
// 写入 repo_map.txt 并返回内容。
//
// 来源：core/util/generateRepoMap.ts
package util

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// RepoMapLLM 是生成仓库地图所需的最小模型能力。
type RepoMapLLM interface {
	CountTokens(text string) int
	ContextLength() int
	Model() string
}

// RepoMapOptions 是生成选项。
type RepoMapOptions struct {
	IncludeSignatures      bool
	DirURIs                []string
	OutputRelativeURIPaths bool
}

// SnippetsBatch 是 CodeSnippetsIndex.getPathsAndSignatures 的批次结果。
type SnippetsBatch struct {
	GroupedByURI    map[string][]string
	HasMoreSnippets bool
	HasMoreURIs     bool
}

// 以下变量是跨批次依赖的注入点；对应模块落盘后替换为真实调用。
//
// shortcut: batch 12（walkDir/CodeSnippetsIndex）与 batch 06（countTokens）未落盘，
// 用包级函数变量占位，测试可注入假实现。
var (
	walkDirsForRepoMap func(ctx context.Context, ide core.IDE, dirs []string) ([]string, error)

	getPathsAndSignaturesForRepoMap func(
		ctx context.Context,
		uris []string,
		uriOffset, uriBatchSize, snippetOffset, snippetBatchSize int,
	) (SnippetsBatch, error)

	pruneLinesFromTopForRepoMap func(prompt string, maxTokens int, modelName string) string

	repoMapFilePath = defaultRepoMapFilePath
)

func defaultRepoMapFilePath() string {
	return filepath.Join(GlobalDir(""), "cache", "utils", "repo_map.txt")
}

const (
	repoMapSnippetsBatchSize    = 100
	repoMapURIBatchSize         = 100
	repoMapMaxContextLengthRate = 0.5
)

const repoMapPreamble = "Below is a repository map. \n" +
	"For each file in the codebase, " +
	"this map contains the name of the file, and the signature for any " +
	"classes, methods, or functions in the file.\n\n"

type repoMapGenerator struct {
	llm                   RepoMapLLM
	ide                   core.IDE
	options               RepoMapOptions
	maxRepoMapTokens      int
	repoMapPath           string
	buffer                bytes.Buffer
	contentTokens         int
	dirs                  []string
	allURIs               []string
	pathsWithSnippets     map[string]struct{}
	uriForWriteOverrideFn func(uri string) string
}

func (g *repoMapGenerator) uriForWrite(uri string) string {
	if g.uriForWriteOverrideFn != nil {
		return g.uriForWriteOverrideFn(uri)
	}
	if g.options.OutputRelativeURIPaths {
		relative, _ := uriFindInDirs(uri, g.dirs)
		return relative
	}
	return uri
}

func (g *repoMapGenerator) writeToStream(content string) {
	tokens := g.llm.CountTokens(content)
	if g.contentTokens+tokens > g.maxRepoMapTokens {
		if pruneLinesFromTopForRepoMap != nil {
			content = pruneLinesFromTopForRepoMap(content, g.maxRepoMapTokens-g.contentTokens, g.llm.Model())
		} else {
			// 没有裁剪实现时按 token 比例做粗略截断，保证不超过上限。
			budget := g.maxRepoMapTokens - g.contentTokens
			if budget <= 0 {
				content = ""
			} else if tokens > 0 {
				runes := []rune(content)
				keep := len(runes) * budget / tokens
				if keep < len(runes) {
					content = string(runes[:keep])
				}
			}
		}
	}
	g.contentTokens += g.llm.CountTokens(content)
	g.buffer.WriteString(content)
}

func indentMultilineString(str string) string {
	lines := strings.Split(str, "\n")
	for i, line := range lines {
		lines[i] = "\t" + line
	}
	return strings.Join(lines, "\n")
}

func (g *repoMapGenerator) generate(ctx context.Context) (string, error) {
	if len(g.options.DirURIs) > 0 {
		g.dirs = g.options.DirURIs
	} else {
		dirs, err := g.ide.GetWorkspaceDirs(ctx)
		if err != nil {
			return "", err
		}
		g.dirs = dirs
	}

	if walkDirsForRepoMap == nil {
		return "", fmt.Errorf("generateRepoMap: walkDirs dependency is not wired")
	}
	allURIs, err := walkDirsForRepoMap(ctx, g.ide, g.dirs)
	if err != nil {
		return "", err
	}
	g.allURIs = allURIs

	g.writeToStream(repoMapPreamble)

	if g.options.IncludeSignatures {
		if getPathsAndSignaturesForRepoMap == nil {
			return "", fmt.Errorf("generateRepoMap: getPathsAndSignatures dependency is not wired")
		}
		snippetOffset := 0
		uriOffset := 0
		for {
			batch, err := getPathsAndSignaturesForRepoMap(
				ctx, g.allURIs, uriOffset, repoMapURIBatchSize, snippetOffset, repoMapSnippetsBatchSize,
			)
			if err != nil {
				return "", err
			}
			uris := make([]string, 0, len(batch.GroupedByURI))
			for uri := range batch.GroupedByURI {
				uris = append(uris, uri)
			}
			sort.Strings(uris)
			for _, uri := range uris {
				signatures := batch.GroupedByURI[uri]
				fileContent, err := g.ide.ReadFile(ctx, uri)
				if err != nil {
					message := err.Error()
					Logger.Error(fmt.Sprintf("Failed to read file:\n  Uri: %s\n  Error: %s", uri, message))
					continue
				}
				filtered := make([]string, 0, len(signatures))
				for _, signature := range signatures {
					if strings.TrimSpace(signature) != strings.TrimSpace(fileContent) {
						filtered = append(filtered, signature)
					}
				}
				if len(filtered) > 0 {
					g.pathsWithSnippets[uri] = struct{}{}
				}

				content := g.uriForWrite(uri) + ":\n"
				if len(signatures) > 0 {
					for _, signature := range signatures[:len(signatures)-1] {
						content += indentMultilineString(signature) + "\n\t...\n"
					}
					content += indentMultilineString(signatures[len(signatures)-1]) + "\n\n"
				}
				if content != "" {
					g.writeToStream(content)
				}
			}
			if g.contentTokens >= g.maxRepoMapTokens {
				break
			}
			if batch.HasMoreSnippets {
				snippetOffset += repoMapSnippetsBatchSize
			} else if batch.HasMoreURIs {
				snippetOffset = 0
				uriOffset += repoMapURIBatchSize
			} else {
				break
			}
		}

		var withoutSnippets []string
		for _, uri := range g.allURIs {
			if _, ok := g.pathsWithSnippets[uri]; !ok {
				withoutSnippets = append(withoutSnippets, g.uriForWrite(uri))
			}
		}
		if len(withoutSnippets) > 0 {
			g.writeToStream(strings.Join(withoutSnippets, "\n"))
		}
	} else {
		lines := make([]string, 0, len(g.allURIs))
		for _, uri := range g.allURIs {
			lines = append(lines, g.uriForWrite(uri))
		}
		g.writeToStream(strings.Join(lines, "\n"))
	}

	content := g.buffer.String()
	if err := os.MkdirAll(filepath.Dir(g.repoMapPath), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(g.repoMapPath, []byte(content), 0o644); err != nil {
		return "", err
	}
	if g.contentTokens >= g.maxRepoMapTokens {
		Logger.Debug("Full repo map was unable to be generated due to context window limitations")
	}
	return content, nil
}

// GenerateRepoMap 生成仓库地图；写入 repo_map.txt 并返回其内容。
func GenerateRepoMap(ctx context.Context, llm RepoMapLLM, ide core.IDE, options RepoMapOptions) (string, error) {
	generator := &repoMapGenerator{
		llm:               llm,
		ide:               ide,
		options:           options,
		maxRepoMapTokens:  int(float64(llm.ContextLength()) * repoMapMaxContextLengthRate),
		repoMapPath:       repoMapFilePath(),
		pathsWithSnippets: map[string]struct{}{},
	}
	return generator.generate(ctx)
}
