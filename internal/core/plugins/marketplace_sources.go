// 插件市场来源解析：目录/file/url/github/git/npm 的拉取、缓存与路径逃逸守卫。
//
// 来源：core/plugins/marketplaceSources.ts
package plugins

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// CommandResult 是一次外部命令的退出码与输出。
type CommandResult struct {
	Code   int
	Stdout string
	Stderr string
}

// CommandOptions 是外部命令的工作目录与附加环境变量。
type CommandOptions struct {
	Cwd string
	Env map[string]string
}

// CommandRunner 运行外部命令；对应 TS 的 CommandRunner。
type CommandRunner func(file string, args []string, options CommandOptions) (CommandResult, error)

// FetchJSONFunc 抓取并解析 JSON。
type FetchJSONFunc func(url string, headers map[string]string) (any, error)

// FetchArchiveFunc 抓取插件压缩包；为 nil 时使用公网 URL 守卫抓取。
type FetchArchiveFunc func(url string, init *util.HTTPRequestInit) (*http.Response, error)

// MarketplaceDeps 汇总市场操作依赖的外部能力（测试可注入替身）。
type MarketplaceDeps struct {
	Run                    CommandRunner
	FetchJSON              FetchJSONFunc
	FetchArchive           FetchArchiveFunc
	GitAvailable           func() bool
	SSHConfiguredForGitHub func() (bool, error)
}

// ResolvedMarketplace 是解析后的市场来源在磁盘上的位置。
type ResolvedMarketplace struct {
	// ManifestPath 是市场清单在磁盘上的绝对路径。
	ManifestPath string
	// CacheDir 是注册表可为此市场清理的缓存目录。
	CacheDir string
	// Reused 表示复用了已有检出而不是重新抓取。
	Reused bool
}

// MarketplaceFetchError 是市场拉取失败。
type MarketplaceFetchError struct {
	Message string
}

func (e *MarketplaceFetchError) Error() string { return e.Message }

// GitNoPromptEnv 禁止交互式凭据提示，也不静默信任主机密钥：
// 市场抓取在后台运行，提示会挂住会话，自动接受的密钥则会泄漏凭据。
var GitNoPromptEnv = map[string]string{
	"GIT_TERMINAL_PROMPT": "0",
	"GIT_SSH_COMMAND":     "ssh -o BatchMode=yes -o ConnectTimeout=5 -o StrictHostKeyChecking=yes",
}

var manifestRelPath = filepath.Join(".claude-plugin", "marketplace.json")

var (
	safeGitRefPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)
	githubRepoPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	npmTgzNamePattern = regexp.MustCompile(`^\S+\.tgz$`)
)

// IsSafeGitRef 报告 ref 是否可以安全地传给 git 参数列表（防止被当作命令行选项）。
func IsSafeGitRef(ref string) bool {
	return safeGitRefPattern.MatchString(ref) && !strings.Contains(ref, "..") && !strings.HasPrefix(ref, "-")
}

// GitSourceOptions 是 git 检出选项。
type GitSourceOptions struct {
	Ref         string
	SparsePaths []string
}

func pathOutside(base, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return true
	}
	return rel != "" && (rel == ".." ||
		strings.HasPrefix(rel, ".."+string(filepath.Separator)) ||
		filepath.IsAbs(rel))
}

func escapeError(relative string) error {
	return &MarketplaceFetchError{
		Message: i18n.T("plugins.couldNotFetch", map[string]any{
			"reason": i18n.T("plugins.reasonPathEscapes", map[string]any{"relative": relative}),
		}),
	}
}

// nearestRealPath 返回 target 最深的、已存在祖先的真实路径；都解析不了时返回空串。
func nearestRealPath(target string) string {
	current := target
	for {
		if resolved, err := filepath.EvalSymlinks(current); err == nil {
			return resolved
		}
		parent := filepath.Dir(current)
		if parent == current {
			return ""
		}
		current = parent
	}
}

func resolvePath(base, relative string) string {
	var target string
	if filepath.IsAbs(relative) {
		target = filepath.Clean(relative)
	} else if runtime.GOOS == "windows" && (strings.HasPrefix(relative, "/") || strings.HasPrefix(relative, `\`)) {
		// Windows 上 "/srv/..." 没有盘符、IsAbs 为 false，但应解析为当前盘根路径而不是拼到 base 下。
		if absolute, err := filepath.Abs(filepath.Clean(relative)); err == nil {
			return absolute
		}
		target = filepath.Clean(relative)
	} else {
		target = filepath.Join(base, relative)
	}
	if absolute, err := filepath.Abs(target); err == nil {
		return absolute
	}
	return target
}

// resolveMarketplaceWithin 把清单提供的相对路径拼到 base 下，拒绝逃逸。
// 只做词法的 ".." 检查不够：检出里的符号链接可能指向别处，
// 因此对最深已存在路径解析符号链接，并要求它仍在真实 base 之下。
func resolveMarketplaceWithin(base, relative string) (string, error) {
	target := resolvePath(base, relative)
	if pathOutside(base, target) {
		return "", escapeError(relative)
	}
	baseReal, err := filepath.EvalSymlinks(base)
	if err != nil {
		return target, nil
	}
	existing := nearestRealPath(target)
	if existing != "" && pathOutside(baseReal, existing) {
		return "", escapeError(relative)
	}
	return target, nil
}

// MarketplaceCacheDir 返回某个市场在缓存里的目录（名字已消毒）。
func MarketplaceCacheDir(name string) string {
	return filepath.Join(GetMarketplacesDirectory(), SanitizeSegment(name))
}

func runDepsCommand(deps MarketplaceDeps, file string, args []string, options CommandOptions) CommandResult {
	if deps.Run == nil {
		return CommandResult{Code: 1, Stderr: i18n.T("plugins.commandRunnerNotConfigured", nil)}
	}
	result, err := deps.Run(file, args, options)
	if err != nil {
		if result.Code == 0 {
			result.Code = 1
		}
		if result.Stderr == "" {
			result.Stderr = err.Error()
		}
	}
	return result
}

// GitClone 浅克隆一个 git 市场来源。
func GitClone(deps MarketplaceDeps, url, target string, source GitSourceOptions) (CommandResult, error) {
	if source.Ref != "" && !IsSafeGitRef(source.Ref) {
		return CommandResult{}, &MarketplaceFetchError{
			Message: i18n.T("plugins.couldNotFetch", map[string]any{
				"reason": i18n.T("plugins.reasonUnsafeRef", map[string]any{"ref": source.Ref}),
			}),
		}
	}
	args := []string{"clone", "--depth", "1"}
	if source.Ref != "" {
		args = append(args, "--branch", source.Ref)
	}
	if len(source.SparsePaths) > 0 {
		args = append(args, "--filter=blob:none", "--no-checkout")
	} else {
		args = append(args, "--recurse-submodules", "--shallow-submodules")
	}
	// `--` 防止以 "-" 开头的 url 被 git 解析成选项。
	args = append(args, "--", url, target)
	cloned := runDepsCommand(deps, "git", args, CommandOptions{Env: GitNoPromptEnv, Cwd: filepath.Dir(target)})
	if cloned.Code != 0 || len(source.SparsePaths) == 0 {
		return cloned, nil
	}
	sparseArgs := append([]string{"sparse-checkout", "set", "--cone", "--"}, source.SparsePaths...)
	runDepsCommand(deps, "git", sparseArgs, CommandOptions{Env: GitNoPromptEnv, Cwd: target})
	checkout := runDepsCommand(deps, "git", []string{"checkout", "HEAD"}, CommandOptions{Env: GitNoPromptEnv, Cwd: target})
	return checkout, nil
}

// ensureMarketplaceGitCheckout 先尝试更新已有检出；更新失败就替换而不是放弃。
func ensureMarketplaceGitCheckout(deps MarketplaceDeps, urls []string, target string, source GitSourceOptions) (bool, error) {
	if _, err := os.Stat(filepath.Join(target, ".git")); err == nil {
		ref := source.Ref
		if ref == "" {
			ref = "HEAD"
		}
		if !IsSafeGitRef(ref) {
			return false, &MarketplaceFetchError{
				Message: i18n.T("plugins.couldNotFetch", map[string]any{
					"reason": i18n.T("plugins.reasonUnsafeRef", map[string]any{"ref": ref}),
				}),
			}
		}
		// `git pull` 在 `--` 之后仍解析选项，因此改用 fetch：`--end-of-options` 在 ref 前停止选项解析。
		fetched := runDepsCommand(deps, "git", []string{"fetch", "--depth", "1", "origin", "--end-of-options", ref}, CommandOptions{Env: GitNoPromptEnv, Cwd: target})
		checkedOut := fetched
		if fetched.Code == 0 {
			checkedOut = runDepsCommand(deps, "git", []string{"checkout", "--detach", "FETCH_HEAD"}, CommandOptions{Env: GitNoPromptEnv, Cwd: target})
		}
		if fetched.Code == 0 && checkedOut.Code == 0 {
			return true, nil
		}
		_ = os.RemoveAll(target)
	} else {
		_ = os.MkdirAll(filepath.Dir(target), 0o755)
	}
	var last CommandResult
	for _, url := range urls {
		var err error
		last, err = GitClone(deps, url, target, source)
		if err != nil {
			return false, err
		}
		if last.Code == 0 {
			return false, nil
		}
		_ = os.RemoveAll(target)
	}
	reason := strings.TrimSpace(last.Stderr)
	if reason == "" {
		reason = i18n.T("plugins.noAttemptMade", nil)
	}
	return false, &MarketplaceFetchError{
		Message: i18n.T("plugins.couldNotFetch", map[string]any{"reason": reason}),
	}
}

// GitHubUrls 返回 github 仓库的 ssh 与 https 克隆地址。
func GitHubUrls(repo string) ([]string, error) {
	if !githubRepoPattern.MatchString(repo) {
		return nil, &MarketplaceFetchError{
			Message: i18n.T("plugins.couldNotFetch", map[string]any{
				"reason": i18n.T("plugins.reasonInvalidGithubRepo", map[string]any{"repo": repo}),
			}),
		}
	}
	return []string{"git@github.com:" + repo + ".git", "https://github.com/" + repo + ".git"}, nil
}

// marketplaceGithubCloneURLs 返回 github 仓库的克隆候选，最可能成功的在前：
// 配置了 ssh key 时先 ssh，否则先 https、以 ssh 兜底。
func marketplaceGithubCloneURLs(deps MarketplaceDeps, repo string) ([]string, error) {
	urls, err := GitHubUrls(repo)
	if err != nil {
		return nil, err
	}
	ssh, https := urls[0], urls[1]
	configured := false
	if deps.SSHConfiguredForGitHub != nil {
		configured, _ = deps.SSHConfiguredForGitHub()
	}
	if configured {
		return []string{ssh, https}, nil
	}
	return []string{https, ssh}, nil
}

func fetchToCache(deps MarketplaceDeps, url string, headers map[string]string, cacheDir string) (string, error) {
	merged := map[string]string{"User-Agent": "TNT-Plugin-Manager"}
	for key, value := range headers {
		merged[key] = value
	}
	if deps.FetchJSON == nil {
		return "", errors.New(i18n.T("plugins.fetchNotConfigured", nil))
	}
	payload, err := deps.FetchJSON(url, merged)
	if err != nil {
		return "", err
	}
	manifestPath := filepath.Join(cacheDir, manifestRelPath)
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0o755); err != nil {
		return "", err
	}
	encoded, err := marshalJSONPretty(payload)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(manifestPath, encoded, 0o644); err != nil {
		return "", err
	}
	return manifestPath, nil
}

// safeExtractTarballFn 是安全解包器的测试缝（对应 TS 里 vi.mock 的 safeExtractTarball）。
var safeExtractTarballFn = util.SafeExtractTarball

// UnpackNpm 把 npm pack 打出的 tarball 解到缓存目录。
// 归档内容仍然不可信：SafeExtractTarball 会先读完每个条目，拒绝链接与 package/ 之外的路径并限制体积。
func UnpackNpm(deps MarketplaceDeps, pkg, cacheDir string) (string, error) {
	workDir, err := os.MkdirTemp("", "tnt-npm-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(workDir)
	// 以 "-" 开头的包名会被当成 npm 选项，远程内容不应进 argv。
	if strings.HasPrefix(pkg, "-") {
		return "", &MarketplaceFetchError{
			Message: i18n.T("plugins.npmPackFailed", map[string]any{
				"pkg":    pkg,
				"reason": i18n.T("plugins.reasonNpmSpecDash", nil),
			}),
		}
	}
	// `--ignore-scripts` 阻止 `npm pack` 运行包的 prepare 脚本，避免在任何检查前执行远程代码。
	packed := runDepsCommand(deps, "npm", []string{"pack", "--json", "--ignore-scripts", "--", pkg}, CommandOptions{Cwd: workDir, Env: map[string]string{}})
	if packed.Code != 0 {
		reason := strings.TrimSpace(packed.Stderr)
		if reason == "" {
			reason = strings.TrimSpace(packed.Stdout)
		}
		return "", &MarketplaceFetchError{
			Message: i18n.T("plugins.npmPackFailed", map[string]any{"pkg": pkg, "reason": reason}),
		}
	}
	archive := ""
	if parsed := ParseNpmPackFilename(packed.Stdout); parsed != nil {
		archive = *parsed
	} else {
		names := make([]string, 0)
		if entries, err := os.ReadDir(workDir); err == nil {
			for _, entry := range entries {
				if strings.HasSuffix(entry.Name(), ".tgz") {
					names = append(names, entry.Name())
				}
			}
		}
		sort.Strings(names)
		if len(names) > 0 {
			archive = names[len(names)-1]
		}
	}
	if archive == "" {
		return "", &MarketplaceFetchError{
			Message: i18n.T("plugins.npmPackNoArchive", map[string]any{"pkg": pkg}),
		}
	}
	if err := safeExtractTarballFn(filepath.Join(workDir, archive), cacheDir, util.ExtractionLimits{}); err != nil {
		return "", &MarketplaceFetchError{
			Message: i18n.T("plugins.couldNotUnpack", map[string]any{
				"archive": archive,
				"reason":  err.Error(),
			}),
		}
	}
	return filepath.Join(cacheDir, "package", manifestRelPath), nil
}

// ParseNpmPackFilename 解析 `npm pack --json` 的输出；旧版 npm 会只打印裸文件名。
func ParseNpmPackFilename(stdout string) *string {
	trimmed := strings.TrimSpace(stdout)
	if trimmed == "" {
		return nil
	}
	var parsed any
	if err := json.Unmarshal([]byte(trimmed), &parsed); err == nil {
		var name string
		found := false
		switch value := parsed.(type) {
		case []any:
			if len(value) > 0 {
				if record, ok := value[0].(map[string]any); ok {
					if text, ok := record["filename"].(string); ok {
						name, found = text, true
					}
				}
			}
		case map[string]any:
			if text, ok := value["filename"].(string); ok {
				name, found = text, true
			}
		}
		if found {
			return &name
		}
		return nil
	}
	if npmTgzNamePattern.MatchString(trimmed) {
		return &trimmed
	}
	return nil
}

// ResolveMarketplaceSource 把市场来源解析为磁盘上的清单路径；existing 让未变化的检出跳过网络。
func ResolveMarketplaceSource(source MarketplaceSource, name string, deps MarketplaceDeps, existing *KnownMarketplace) (ResolvedMarketplace, error) {
	cacheDir := MarketplaceCacheDir(name)
	reusedCheckout := existing != nil && IsSameSource(&existing.Source, source)
	if reusedCheckout {
		if _, err := os.Stat(cacheDir); err != nil {
			reusedCheckout = false
		}
	}
	switch source.Source {
	case "file":
		absolute := resolvePath(".", source.Path)
		return ResolvedMarketplace{
			ManifestPath: absolute,
			CacheDir:     filepath.Dir(filepath.Dir(absolute)),
			Reused:       true,
		}, nil
	case "directory":
		absolute := resolvePath(".", source.Path)
		return ResolvedMarketplace{
			ManifestPath: filepath.Join(absolute, manifestRelPath),
			CacheDir:     absolute,
			Reused:       true,
		}, nil
	case "url":
		if reusedCheckout && existing != nil {
			cached := existing.InstallLocation
			if _, err := os.Stat(cached); err == nil {
				return ResolvedMarketplace{ManifestPath: cached, CacheDir: cacheDir, Reused: true}, nil
			}
		}
		manifestPath, err := fetchToCache(deps, source.URL, source.Headers, cacheDir)
		if err != nil {
			return ResolvedMarketplace{}, err
		}
		return ResolvedMarketplace{ManifestPath: manifestPath, CacheDir: cacheDir, Reused: false}, nil
	case "github":
		if deps.GitAvailable == nil || !deps.GitAvailable() {
			return ResolvedMarketplace{}, &MarketplaceFetchError{Message: i18n.T("plugins.gitMissingGithub", nil)}
		}
		candidates, err := marketplaceGithubCloneURLs(deps, source.Repo)
		if err != nil {
			return ResolvedMarketplace{}, err
		}
		reused, err := ensureMarketplaceGitCheckout(deps, candidates, cacheDir, GitSourceOptions{Ref: source.Ref, SparsePaths: source.SparsePaths})
		if err != nil {
			return ResolvedMarketplace{}, err
		}
		manifestPath := filepath.Join(cacheDir, manifestRelPath)
		if source.Path != "" {
			manifestPath, err = resolveMarketplaceWithin(cacheDir, source.Path)
			if err != nil {
				return ResolvedMarketplace{}, err
			}
		}
		return ResolvedMarketplace{ManifestPath: manifestPath, CacheDir: cacheDir, Reused: reused}, nil
	case "git":
		if deps.GitAvailable == nil || !deps.GitAvailable() {
			return ResolvedMarketplace{}, &MarketplaceFetchError{Message: i18n.T("plugins.gitMissingGit", nil)}
		}
		reused, err := ensureMarketplaceGitCheckout(deps, []string{source.URL}, cacheDir, GitSourceOptions{Ref: source.Ref, SparsePaths: source.SparsePaths})
		if err != nil {
			return ResolvedMarketplace{}, err
		}
		manifestPath := filepath.Join(cacheDir, manifestRelPath)
		if source.Path != "" {
			manifestPath, err = resolveMarketplaceWithin(cacheDir, source.Path)
			if err != nil {
				return ResolvedMarketplace{}, err
			}
		}
		return ResolvedMarketplace{ManifestPath: manifestPath, CacheDir: cacheDir, Reused: reused}, nil
	case "npm":
		manifestPath, err := UnpackNpm(deps, source.Package, cacheDir)
		if err != nil {
			return ResolvedMarketplace{}, err
		}
		return ResolvedMarketplace{ManifestPath: manifestPath, CacheDir: cacheDir, Reused: false}, nil
	default:
		return ResolvedMarketplace{}, &MarketplaceFetchError{
			Message: i18n.T("plugins.unrecognizedMarketplaceSource", map[string]any{
				"value": source.Source,
				"kinds": "directory:<value>, file:<value>, url:<value>, github:<value>, git:<value>, npm:<value>",
			}),
		}
	}
}
