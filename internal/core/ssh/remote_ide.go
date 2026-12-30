// 文件用途：经会话共享 master 的独立 ssh 通道执行远端文件操作（读、写、stat、
// 列目录、glob、搜索）。脚本是 POSIX sh，每个路径参数都在本地引用后再交给
// OpenSSH 拼接远端 shell 命令。
// 来源：core/ssh/remoteIde.ts
package ssh

import (
	"context"
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// DefaultMaxReadBytes 是远端读取的默认上限。
const DefaultMaxReadBytes = 2 * 1024 * 1024

// SshIdeOptions 是 NewSshIde 的参数。
type SshIdeOptions struct {
	Master       *SshMaster
	RemoteRoot   string
	MaxReadBytes int
	MaxResults   int
}

type RemoteResult struct {
	Code   *int
	Stdout string
	Stderr string
}

// CheckRemotePath 拒绝含控制字符的远端路径。
func CheckRemotePath(value string) (string, error) {
	if controlCharRe.MatchString(value) {
		return "", &SshDestinationError{Message: "Remote paths with control characters are not allowed."}
	}
	return value, nil
}

// EnsureRemotePathWithinRoot 规范化远端路径并拒绝任何越出工作区根的结果：
// 相对路径按根解析，绝对路径只有指向根内部时才接受。
func ensureRemotePathWithinRoot(remoteRoot, target string) (string, error) {
	checked, err := CheckRemotePath(target)
	if err != nil {
		return "", err
	}
	root := posixResolve("/", remoteRoot)
	normalizedRoot := root
	if root != "/" {
		normalizedRoot = strings.TrimRight(root, "/")
		if normalizedRoot == "" {
			normalizedRoot = "/"
		}
	}
	normalized := posixResolve(normalizedRoot, checked)
	relative, relErr := relPosix(normalizedRoot, normalized)
	if relErr != nil || relative == ".." || strings.HasPrefix(relative, "../") || strings.HasPrefix(relative, "/") {
		return "", &SshDestinationError{
			Message: fmt.Sprintf("Remote path %s is outside the SSH workspace root %s.", target, normalizedRoot),
		}
	}
	return normalized, nil
}

// posixResolve 等价于 path.posix.resolve，但不读进程 cwd（路径均已绝对）。
func posixResolve(base, target string) string {
	if strings.HasPrefix(target, "/") {
		return path.Clean(target)
	}
	return path.Clean(path.Join(base, target))
}

func relPosix(base, target string) (string, error) {
	rel, err := filepath.Rel(filepath.FromSlash(base), filepath.FromSlash(target))
	if err != nil {
		return "", err
	}
	return filepath.ToSlash(rel), nil
}

func shQuote(value string) (string, error) {
	if strings.ContainsRune(value, '\x00') {
		return "", &SshDestinationError{Message: "Remote commands cannot contain NUL bytes."}
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'", nil
}

const readScript = `
p=$1
limit=$2
if [ ! -e "$p" ]; then printf 'tnt:missing' >&2; exit 3; fi
if [ -d "$p" ]; then printf 'tnt:directory' >&2; exit 4; fi
size=$(wc -c < "$p" 2>/dev/null | tr -d ' ')
if [ -n "$size" ] && [ "$size" -gt "$limit" ]; then printf 'tnt:too-large %s' "$size" >&2; exit 5; fi
cat -- "$p"
`

const writeScript = `
target=$1
if [ -d "$target" ]; then printf 'tnt:is-a-directory' >&2; exit 6; fi
dir=$(dirname -- "$target")
mkdir -p -- "$dir" || exit 1
tmp=$(mktemp "$dir/.tnt-write.XXXXXX") || exit 1
if ! cat > "$tmp"; then rm -f -- "$tmp"; exit 1; fi
mode=""
if [ -e "$target" ]; then
  mode=$(stat -c %a -- "$target" 2>/dev/null || stat -f %Lp -- "$target" 2>/dev/null || true)
fi
if [ -n "$mode" ]; then chmod "$mode" -- "$tmp" 2>/dev/null || true; else chmod 0644 -- "$tmp"; fi
if ! mv -f -- "$tmp" "$target"; then rm -f -- "$tmp"; exit 1; fi
`

const statsScript = `
for f in "$@"; do
  if [ -f "$f" ]; then kind=f; elif [ -d "$f" ]; then kind=d; elif [ -L "$f" ]; then kind=l; else continue; fi
  size=$(wc -c < "$f" 2>/dev/null | tr -d ' ')
  mtime=$(stat -c %Y -- "$f" 2>/dev/null || stat -f %m -- "$f" 2>/dev/null || printf 0)
  printf '%s\t%s\t%s\t%s\n' "$f" "$kind" "$size" "$mtime"
done
`

const listDirScript = `
dir=$1
if [ ! -d "$dir" ]; then printf 'tnt:missing' >&2; exit 3; fi
for entry in "$dir"/* "$dir"/.[!.]* "$dir"/..?*; do
  if [ ! -e "$entry" ] && [ ! -L "$entry" ]; then continue; fi
  name=${entry##*/}
  if [ -L "$entry" ]; then kind=l; elif [ -d "$entry" ]; then kind=d; else kind=f; fi
  printf '%s\t%s\n' "$name" "$kind"
done
`

const globScript = `
cd -- "$1" || exit 3
pattern=$2
limit=$3
if command -v rg >/dev/null 2>&1; then
  rg --files --glob="$pattern" -- . 2>/dev/null | head -n "$limit"
else
  find . -type f 2>/dev/null | sed 's#^\./##' | head -n "$limit"
fi
`

const searchScript = `
cd -- "$1" || exit 3
pattern=$2
limit=$3
file_pattern=$4
if command -v rg >/dev/null 2>&1; then
  if [ -n "$file_pattern" ]; then
    rg -n --no-heading --color never --glob="$file_pattern" -e "$pattern" -- . 2>/dev/null | head -n "$limit"
  else
    rg -n --no-heading --color never -e "$pattern" -- . 2>/dev/null | head -n "$limit"
  fi
else
  if [ -n "$file_pattern" ]; then
    grep -rn --include="$file_pattern" -e "$pattern" -- . 2>/dev/null | head -n "$limit"
  else
    grep -rn -e "$pattern" -- . 2>/dev/null | head -n "$limit"
  fi
fi
`

// globToRegExp 把远端 glob 转成正则以匹配相对路径。
func globToRegExp(pattern string) *regexp.Regexp {
	var out strings.Builder
	out.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		ch := pattern[i]
		switch {
		case ch == '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				if i+2 < len(pattern) && pattern[i+2] == '/' {
					out.WriteString("(?:.*/)?")
					i += 2
				} else {
					out.WriteString(".*")
					i++
				}
			} else {
				out.WriteString("[^/]*")
			}
		case ch == '?':
			out.WriteString("[^/]")
		case strings.ContainsRune(`\^$+?.()|{}[]`, rune(ch)):
			out.WriteString(`\`)
			out.WriteByte(ch)
		default:
			out.WriteByte(ch)
		}
	}
	out.WriteString("$")
	re, err := regexp.Compile(out.String())
	if err != nil {
		return regexp.MustCompile(`^\Q` + pattern + `\E$`)
	}
	return re
}

func matchesRemoteGlob(rel, pattern string) bool {
	candidate := rel
	if !strings.Contains(pattern, "/") {
		candidate = path.Base(rel)
	}
	return globToRegExp(pattern).MatchString(candidate)
}

func fileTypeFor(kind string) core.FileType {
	switch kind {
	case "d":
		return core.FileTypeDirectory
	case "l":
		return core.FileTypeSymbolicLink
	default:
		return core.FileTypeFile
	}
}

// sshFileURLToPath 把 file:// URI 转回路径。
func sshFileURLToPath(fileURI string) (string, error) {
	parsed, err := url.Parse(fileURI)
	if err != nil {
		return "", err
	}
	if parsed.Scheme == "" || parsed.Scheme == "file" {
		p := parsed.Path
		if p == "" {
			p = fileURI
		}
		return filepath.FromSlash(p), nil
	}
	return "", fmt.Errorf("unsupported URI scheme: %s", parsed.Scheme)
}

// SshIde 复用 tools 的本地文件系统 IDE 骨架（core.IDE 的其余方法由基类提供），
// 覆盖文件相关方法走远端通道。
type SshIde struct {
	*util.FileSystemIde
	Master            *SshMaster
	RemoteRoot        string
	maxReadBytes      int
	defaultMaxResults int
}

// NewSshIde 创建远端 IDE。
func NewSshIde(options SshIdeOptions) *SshIde {
	maxRead := options.MaxReadBytes
	if maxRead == 0 {
		maxRead = DefaultMaxReadBytes
	}
	maxResults := options.MaxResults
	if maxResults == 0 {
		maxResults = 1000
	}
	return &SshIde{
		FileSystemIde:     util.NewFileSystemIde(options.RemoteRoot, "cli"),
		Master:            options.Master,
		RemoteRoot:        options.RemoteRoot,
		maxReadBytes:      maxRead,
		defaultMaxResults: maxResults,
	}
}

type remoteRunOptions struct {
	input    []byte
	maxBytes int
	timeout  int
}

func (ide *SshIde) runScript(script string, args []string, options remoteRunOptions) (SshRunResult, error) {
	quotedScript, err := shQuote(script)
	if err != nil {
		return SshRunResult{}, err
	}
	var command strings.Builder
	command.WriteString("sh -c ")
	command.WriteString(quotedScript)
	command.WriteString(" sh")
	for _, arg := range args {
		quoted, err := shQuote(arg)
		if err != nil {
			return SshRunResult{}, err
		}
		command.WriteString(" ")
		command.WriteString(quoted)
	}
	return ide.Master.Channel(command.String(), SshChannelOptions{
		TimeoutMs: options.timeout,
		Input:     options.input,
		MaxBytes:  options.maxBytes,
	}), nil
}

func codeText(result SshRunResult) string {
	if result.Code == nil {
		return "null"
	}
	return strconv.Itoa(*result.Code)
}

func exitCode(result SshRunResult) (int, bool) {
	if result.Code == nil {
		return 0, false
	}
	return *result.Code, true
}

// ReadPath 读取远端文件；超限、缺失、目录都有各自的错误文案。
func (ide *SshIde) ReadPath(filePath string) (string, error) {
	target, err := ensureRemotePathWithinRoot(ide.RemoteRoot, filePath)
	if err != nil {
		return "", err
	}
	result, err := ide.runScript(readScript, []string{target, strconv.Itoa(ide.maxReadBytes)}, remoteRunOptions{maxBytes: ide.maxReadBytes + 65536})
	if err != nil {
		return "", err
	}
	if code, ok := exitCode(result); ok && code == 0 {
		return result.Stdout, nil
	}
	if code, ok := exitCode(result); ok {
		switch code {
		case 3:
			return "", fmt.Errorf("File does not exist: %s", target)
		case 4:
			return "", fmt.Errorf("Not a file: %s", target)
		case 5:
			size := strings.TrimSpace(strings.Replace(result.Stderr, "tnt:too-large", "", 1))
			return "", fmt.Errorf("File is too large: %s (%s bytes exceeds the %d-byte remote read limit)", target, size, ide.maxReadBytes)
		}
	}
	detail := strings.TrimSpace(result.Stderr)
	if detail == "" {
		detail = "exit code " + codeText(result)
	}
	return "", fmt.Errorf("Could not read %s over SSH: %s", target, detail)
}

// WritePath 通过临时文件 + mv 原子替换远端文件，并保留原有权限。
func (ide *SshIde) WritePath(filePath, contents string) error {
	target, err := ensureRemotePathWithinRoot(ide.RemoteRoot, filePath)
	if err != nil {
		return err
	}
	result, err := ide.runScript(writeScript, []string{target}, remoteRunOptions{input: []byte(contents)})
	if err != nil {
		return err
	}
	if code, ok := exitCode(result); !ok || code != 0 {
		detail := strings.TrimSpace(result.Stderr)
		if detail == "" {
			detail = "exit code " + codeText(result)
		}
		return fmt.Errorf("Could not write %s over SSH: %s", target, detail)
	}
	return nil
}

// ExistsPath 报告远端路径是否存在。
func (ide *SshIde) ExistsPath(filePath string) (bool, error) {
	target, err := ensureRemotePathWithinRoot(ide.RemoteRoot, filePath)
	if err != nil {
		return false, err
	}
	result, err := ide.runScript(`if [ -e "$1" ]; then exit 0; else exit 1; fi`, []string{target}, remoteRunOptions{})
	if err != nil {
		return false, err
	}
	code, ok := exitCode(result)
	return ok && code == 0, nil
}

func (ide *SshIde) ReadFile(ctx context.Context, fileURI string) (string, error) {
	filePath, err := sshFileURLToPath(fileURI)
	if err != nil {
		return "", err
	}
	return ide.ReadPath(filePath)
}

func (ide *SshIde) WriteFile(ctx context.Context, fileURI, contents string) error {
	filePath, err := sshFileURLToPath(fileURI)
	if err != nil {
		return err
	}
	return ide.WritePath(filePath, contents)
}

func (ide *SshIde) FileExists(ctx context.Context, fileURI string) (bool, error) {
	filePath, err := sshFileURLToPath(fileURI)
	if err != nil {
		return false, err
	}
	return ide.ExistsPath(filePath)
}

func (ide *SshIde) RemoveFile(ctx context.Context, fileURI string) error {
	filePath, err := sshFileURLToPath(fileURI)
	if err != nil {
		return err
	}
	target, err := ensureRemotePathWithinRoot(ide.RemoteRoot, filePath)
	if err != nil {
		return err
	}
	result, err := ide.runScript(`rm -f -- "$1"`, []string{target}, remoteRunOptions{})
	if err != nil {
		return err
	}
	if code, ok := exitCode(result); !ok || code != 0 {
		return fmt.Errorf("Could not remove %s over SSH: %s", target, strings.TrimSpace(result.Stderr))
	}
	return nil
}

func (ide *SshIde) GetFileStats(ctx context.Context, fileURIs []string) (core.FileStatsMap, error) {
	if len(fileURIs) == 0 {
		return core.FileStatsMap{}, nil
	}
	paths := make([]string, 0, len(fileURIs))
	byPath := make(map[string]string, len(fileURIs))
	for _, uri := range fileURIs {
		filePath, err := sshFileURLToPath(uri)
		if err != nil {
			return nil, err
		}
		target, err := ensureRemotePathWithinRoot(ide.RemoteRoot, filePath)
		if err != nil {
			return nil, err
		}
		paths = append(paths, target)
		byPath[target] = uri
	}
	result, err := ide.runScript(statsScript, paths, remoteRunOptions{})
	if err != nil {
		return nil, err
	}
	if code, ok := exitCode(result); !ok || code != 0 {
		return core.FileStatsMap{}, nil
	}
	stats := core.FileStatsMap{}
	for _, line := range strings.Split(result.Stdout, "\n") {
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 4 {
			continue
		}
		uri, ok := byPath[fields[0]]
		if !ok {
			continue
		}
		size, _ := strconv.ParseInt(fields[2], 10, 64)
		mtime, _ := strconv.ParseInt(fields[3], 10, 64)
		stats[uri] = core.FileStats{Size: size, LastModified: mtime * 1000}
	}
	return stats, nil
}

func (ide *SshIde) ListDir(ctx context.Context, dir string) ([][2]any, error) {
	filePath, err := sshFileURLToPath(dir)
	if err != nil {
		return nil, err
	}
	target, err := ensureRemotePathWithinRoot(ide.RemoteRoot, filePath)
	if err != nil {
		return nil, err
	}
	result, err := ide.runScript(listDirScript, []string{target}, remoteRunOptions{})
	if err != nil {
		return nil, err
	}
	if code, ok := exitCode(result); ok && code == 3 {
		return nil, fmt.Errorf("Directory does not exist: %s", target)
	}
	if code, ok := exitCode(result); !ok || code != 0 {
		detail := strings.TrimSpace(result.Stderr)
		if detail == "" {
			detail = "exit code " + codeText(result)
		}
		return nil, fmt.Errorf("Could not list %s over SSH: %s", target, detail)
	}
	entries := [][2]any{}
	for _, line := range strings.Split(result.Stdout, "\n") {
		if line == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 2 || fields[0] == "" || fields[1] == "" {
			continue
		}
		entries = append(entries, [2]any{fields[0], fileTypeFor(fields[1])})
	}
	return entries, nil
}

// GlobOptions 是 GlobFiles 的选项。
type GlobOptions struct {
	BaseDir    string
	MaxResults int
}

// GlobFiles 在远端按 glob 列出文件，返回相对根拼好的绝对路径。
func (ide *SshIde) GlobFiles(pattern string, options GlobOptions) ([]string, error) {
	baseDir := options.BaseDir
	if baseDir == "" {
		baseDir = ide.RemoteRoot
	}
	base, err := ensureRemotePathWithinRoot(ide.RemoteRoot, baseDir)
	if err != nil {
		return nil, err
	}
	limit := options.MaxResults
	if limit == 0 {
		limit = ide.defaultMaxResults
	}
	scanLimit := limit * 4
	if scanLimit < 100 {
		scanLimit = 100
	}
	result, err := ide.runScript(globScript, []string{base, pattern, strconv.Itoa(scanLimit)}, remoteRunOptions{})
	if err != nil {
		return nil, err
	}
	if code, ok := exitCode(result); ok && code == 3 {
		return nil, fmt.Errorf("Path does not exist: %s", base)
	}
	rows := []string{}
	seen := map[string]bool{}
	for _, line := range strings.Split(result.Stdout, "\n") {
		rel := strings.TrimSuffix(strings.TrimPrefix(line, "./"), "\r")
		if rel == "" {
			continue
		}
		if pattern != "" && !matchesRemoteGlob(rel, pattern) {
			continue
		}
		if seen[rel] {
			continue
		}
		seen[rel] = true
		rows = append(rows, rel)
	}
	sort.Strings(rows)
	if len(rows) > limit {
		rows = rows[:limit]
	}
	out := make([]string, 0, len(rows))
	for _, rel := range rows {
		out = append(out, path.Join(base, rel))
	}
	return out, nil
}

// SearchOptions 是 SearchText 的选项。
type SearchOptions struct {
	BaseDir     string
	FilePattern string
	MaxResults  int
}

// SearchText 在远端按正则搜索文件内容，返回 "文件:行:内容" 行。
func (ide *SshIde) SearchText(pattern string, options SearchOptions) (string, error) {
	baseDir := options.BaseDir
	if baseDir == "" {
		baseDir = ide.RemoteRoot
	}
	base, err := ensureRemotePathWithinRoot(ide.RemoteRoot, baseDir)
	if err != nil {
		return "", err
	}
	limit := options.MaxResults
	if limit == 0 {
		limit = ide.defaultMaxResults
	}
	result, err := ide.runScript(searchScript, []string{base, pattern, strconv.Itoa(limit), options.FilePattern}, remoteRunOptions{})
	if err != nil {
		return "", err
	}
	if code, ok := exitCode(result); ok && code == 3 {
		return "", fmt.Errorf("Path does not exist: %s", base)
	}
	lines := []string{}
	for _, line := range strings.Split(result.Stdout, "\n") {
		clean := strings.TrimSuffix(strings.TrimPrefix(line, "./"), "\r")
		if clean == "" {
			continue
		}
		lines = append(lines, clean)
	}
	return strings.Join(lines, "\n"), nil
}

func (ide *SshIde) GetFileResults(ctx context.Context, pattern string, maxResults int) ([]string, error) {
	return ide.GlobFiles(pattern, GlobOptions{MaxResults: maxResults})
}

func (ide *SshIde) GetSearchResults(ctx context.Context, query string, maxResults int) (string, error) {
	return ide.SearchText(query, SearchOptions{MaxResults: maxResults})
}

func (ide *SshIde) GetWorkspaceDirs(ctx context.Context) ([]string, error) {
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(ide.RemoteRoot)}
	return []string{u.String()}, nil
}

func (ide *SshIde) IsWorkspaceRemote(ctx context.Context) (bool, error) {
	return true, nil
}

func (ide *SshIde) GetIdeInfo(ctx context.Context) (core.IdeInfo, error) {
	return core.IdeInfo{
		IdeType:          core.IdeType("cli"),
		Name:             "ssh",
		Version:          "0.1",
		RemoteName:       ide.Master.Destination,
		ExtensionVersion: "na",
		IsPrerelease:     false,
	}, nil
}
