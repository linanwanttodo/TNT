// 基于本地文件系统的 IDE 实现：让 core.IDE 在没有编辑器宿主时可用。
//
// 来源：core/util/filesystem.ts
package util

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
)

// FileSystemIde 是只依赖工作区目录的 core.IDE 实现（对应 TS 类 FileSystemIde）。
type FileSystemIde struct {
	workspaceDir string
	ideType      string
}

// NewFileSystemIde 创建文件系统 IDE；ideType 为空时取 "vscode"。
func NewFileSystemIde(workspaceDir, ideType string) *FileSystemIde {
	if ideType == "" {
		ideType = "vscode"
	}
	return &FileSystemIde{workspaceDir: workspaceDir, ideType: ideType}
}

// fileURItoPath 把 file:// URI 转成本地路径；无法解析时返回错误。
func fileURItoPath(fileURI string) (string, error) {
	if !strings.HasPrefix(fileURI, "file://") {
		if strings.Contains(fileURI, "://") {
			return "", fmt.Errorf("unsupported URI scheme: %s", fileURI)
		}
		return filepath.FromSlash(fileURI), nil
	}
	parsed, err := url.Parse(fileURI)
	if err != nil {
		return "", err
	}
	if parsed.Scheme != "" && parsed.Scheme != "file" {
		return "", fmt.Errorf("unsupported URI scheme: %s", parsed.Scheme)
	}
	p, err := fileURLToPath(parsed)
	if err != nil {
		return "", err
	}
	if p == "" {
		p = fileURI
	}
	return p, nil
}

func (f *FileSystemIde) ReadSecrets(ctx context.Context, keys []string) (map[string]string, error) {
	return map[string]string{}, nil
}

func (f *FileSystemIde) WriteSecrets(ctx context.Context, secrets map[string]string) error {
	return nil
}

func (f *FileSystemIde) ShowToast(ctx context.Context, toastType string, message string, otherParams ...any) (any, error) {
	return nil, nil
}

func (f *FileSystemIde) FileExists(ctx context.Context, fileURI string) (bool, error) {
	filepath, err := fileURItoPath(fileURI)
	if err != nil {
		return false, nil
	}
	_, statErr := os.Stat(filepath)
	return statErr == nil, nil
}

func (f *FileSystemIde) GotoDefinition(ctx context.Context, location core.Location) ([]core.RangeInFile, error) {
	return []core.RangeInFile{}, nil
}

func (f *FileSystemIde) GotoTypeDefinition(ctx context.Context, location core.Location) ([]core.RangeInFile, error) {
	return []core.RangeInFile{}, nil
}

func (f *FileSystemIde) GetSignatureHelp(ctx context.Context, location core.Location) (*core.SignatureHelp, error) {
	return nil, nil
}

func (f *FileSystemIde) GetReferences(ctx context.Context, location core.Location) ([]core.RangeInFile, error) {
	return []core.RangeInFile{}, nil
}

func (f *FileSystemIde) GetDocumentSymbols(ctx context.Context, textDocumentIdentifier string) ([]core.DocumentSymbol, error) {
	return []core.DocumentSymbol{}, nil
}

func (f *FileSystemIde) OnDidChangeActiveTextEditor(callback func(fileURI string)) {}

func (f *FileSystemIde) IsWorkspaceRemote(ctx context.Context) (bool, error) {
	return false, nil
}

func (f *FileSystemIde) GetIdeSettings(ctx context.Context) (core.IdeSettings, error) {
	return core.IdeSettings{
		UserToken:                 "",
		ContinueTestEnvironment:   "none",
		PauseCodebaseIndexOnStart: false,
	}, nil
}

func (f *FileSystemIde) GetFileStats(ctx context.Context, fileURIs []string) (core.FileStatsMap, error) {
	result := core.FileStatsMap{}
	for _, uri := range fileURIs {
		filepath, err := fileURItoPath(uri)
		if err != nil {
			Logger.Error(fmt.Sprintf("Error getting last modified time for %s: %v", uri, err))
			continue
		}
		stats, err := os.Stat(filepath)
		if err != nil {
			Logger.Error(fmt.Sprintf("Error getting last modified time for %s: %v", uri, err))
			continue
		}
		result[uri] = core.FileStats{
			LastModified: stats.ModTime().UnixMilli(),
			Size:         stats.Size(),
		}
	}
	return result, nil
}

func (f *FileSystemIde) GetGitRootPath(ctx context.Context, dir string) (string, error) {
	return dir, nil
}

func (f *FileSystemIde) ListDir(ctx context.Context, dir string) ([][2]any, error) {
	filepath, err := fileURItoPath(dir)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath)
	if err != nil {
		return nil, err
	}
	result := make([][2]any, 0, len(entries))
	for _, entry := range entries {
		fileType := core.FileTypeFile
		if entry.IsDir() {
			fileType = core.FileTypeDirectory
		} else if entry.Type()&os.ModeSymlink != 0 {
			fileType = core.FileTypeSymbolicLink
		}
		result = append(result, [2]any{entry.Name(), fileType})
	}
	return result, nil
}

func (f *FileSystemIde) GetRepoName(ctx context.Context, dir string) (string, error) {
	return "", nil
}

func (f *FileSystemIde) GetTags(ctx context.Context, artifactID string) ([]core.IndexTag, error) {
	dirs, err := f.GetWorkspaceDirs(ctx)
	if err != nil {
		return nil, err
	}
	directory := ""
	if len(dirs) > 0 {
		directory = dirs[0]
	}
	branch, err := f.GetBranch(ctx, directory)
	if err != nil {
		return nil, err
	}
	return []core.IndexTag{{
		BranchAndDir: core.BranchAndDir{Branch: branch, Directory: directory},
		ArtifactID:   artifactID,
	}}, nil
}

func (f *FileSystemIde) GetIdeInfo(ctx context.Context) (core.IdeInfo, error) {
	return core.IdeInfo{
		IdeType:          f.ideType,
		Name:             "na",
		Version:          "0.1",
		RemoteName:       "na",
		ExtensionVersion: "na",
		IsPrerelease:     false,
	}, nil
}

func (f *FileSystemIde) ReadRangeInFile(ctx context.Context, fileURI string, rng core.Range) (string, error) {
	return "", nil
}

func (f *FileSystemIde) IsTelemetryEnabled(ctx context.Context) (bool, error) {
	return true, nil
}

func (f *FileSystemIde) GetUniqueID(ctx context.Context) (string, error) {
	return "NOT_UNIQUE", nil
}

func (f *FileSystemIde) GetDiff(ctx context.Context, includeUnstaged bool) ([]string, error) {
	return []string{}, nil
}

func (f *FileSystemIde) GetClipboardContent(ctx context.Context) (core.ClipboardContent, error) {
	return core.ClipboardContent{
		Text:     "",
		CopiedAt: time.Now().UTC().Format("2006-01-02T15:04:05.000Z"),
	}, nil
}

func (f *FileSystemIde) GetTerminalContents(ctx context.Context) (string, error) {
	return "", nil
}

func (f *FileSystemIde) GetDebugLocals(ctx context.Context, threadIndex int) (string, error) {
	return "", nil
}

func (f *FileSystemIde) GetTopLevelCallStackSources(ctx context.Context, threadIndex, stackDepth int) ([]string, error) {
	return []string{}, nil
}

func (f *FileSystemIde) GetAvailableThreads(ctx context.Context) ([]core.Thread, error) {
	return []core.Thread{}, nil
}

func (f *FileSystemIde) ShowLines(ctx context.Context, fileURI string, startLine, endLine int) error {
	return nil
}

func (f *FileSystemIde) GetWorkspaceDirs(ctx context.Context) ([]string, error) {
	return []string{f.workspaceDir}, nil
}

func (f *FileSystemIde) WriteFile(ctx context.Context, path, contents string) error {
	filepath, err := fileURItoPath(path)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath, []byte(contents), 0o644)
}

func (f *FileSystemIde) RemoveFile(ctx context.Context, path string) error {
	filepath, err := fileURItoPath(path)
	if err != nil {
		return err
	}
	return os.Remove(filepath)
}

func (f *FileSystemIde) ShowVirtualFile(ctx context.Context, title, contents string) error {
	return nil
}

func (f *FileSystemIde) OpenFile(ctx context.Context, path string) error {
	return nil
}

func (f *FileSystemIde) OpenURL(ctx context.Context, url string) error {
	return nil
}

func (f *FileSystemIde) RunCommand(ctx context.Context, command string, options *core.TerminalOptions) error {
	return nil
}

func (f *FileSystemIde) SaveFile(ctx context.Context, fileURI string) error {
	return nil
}

func (f *FileSystemIde) ReadFile(ctx context.Context, fileURI string) (string, error) {
	filepath, err := fileURItoPath(fileURI)
	if err != nil {
		return "", err
	}
	contents, err := os.ReadFile(filepath)
	if err != nil {
		return "", err
	}
	return string(contents), nil
}

func (f *FileSystemIde) GetCurrentFile(ctx context.Context) (*core.CurrentFile, error) {
	return nil, nil
}

func (f *FileSystemIde) GetBranch(ctx context.Context, dir string) (string, error) {
	return "", nil
}

func (f *FileSystemIde) GetOpenFiles(ctx context.Context) ([]string, error) {
	return []string{}, nil
}

func (f *FileSystemIde) GetPinnedFiles(ctx context.Context) ([]string, error) {
	return []string{}, nil
}

func (f *FileSystemIde) GetSearchResults(ctx context.Context, query string, maxResults int) (string, error) {
	return "", nil
}

func (f *FileSystemIde) GetFileResults(ctx context.Context, pattern string, maxResults int) ([]string, error) {
	return []string{}, nil
}

func (f *FileSystemIde) GetProblems(ctx context.Context, fileURI string) ([]core.Problem, error) {
	return []core.Problem{}, nil
}

func (f *FileSystemIde) Subprocess(ctx context.Context, command, cwd string) ([2]string, error) {
	return [2]string{"", ""}, nil
}
