// 索引忽略规则：安全敏感文件/目录、默认忽略模式，以及 gitignore 风格匹配器。
// 来源：core/indexing/ignore.ts
package indexing

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// DEFAULT_SECURITY_IGNORE_FILETYPES 是出于安全原因永远排除的文件模式。
var DEFAULT_SECURITY_IGNORE_FILETYPES = []string{
	// Environment and configuration files with secrets
	"*.env",
	"*.env.*",
	".env*",
	"config.json",
	"config.yaml",
	"config.yml",
	"settings.json",
	"appsettings.json",
	"appsettings.*.json",

	// Certificate and key files
	"*.key",
	"*.pem",
	"*.p12",
	"*.pfx",
	"*.crt",
	"*.cer",
	"*.jks",
	"*.keystore",
	"*.truststore",

	// Database files that may contain sensitive data
	"*.db",
	"*.sqlite",
	"*.sqlite3",
	"*.mdb",
	"*.accdb",

	// Credential and secret files
	"*.secret",
	"*.secrets",
	"auth.json",
	"*.token",

	// Backup files that might contain sensitive data
	"*.bak",
	"*.backup",
	"*.old",
	"*.orig",

	// Docker secrets
	"docker-compose.override.yml",
	"docker-compose.override.yaml",

	// SSH and GPG
	"id_rsa",
	"id_dsa",
	"id_ecdsa",
	"id_ed25519",
	"*.ppk",
	"*.gpg",
}

// DEFAULT_SECURITY_IGNORE_DIRS 是安全敏感的目录模式。
var DEFAULT_SECURITY_IGNORE_DIRS = []string{
	// Environment and configuration directories
	".env/",
	"env/",

	// Cloud provider credential directories
	".aws/",
	".gcp/",
	".azure/",
	".kube/",
	".docker/",

	// Secret directories
	"secrets/",
	".secrets/",
	"private/",
	".private/",
	"certs/",
	"certificates/",
	"keys/",
	".ssh/",
	".gnupg/",
	".gpg/",

	// Temporary directories that might contain sensitive data
	"tmp/secrets/",
	"temp/secrets/",
	".tmp/",
}

// ADDITIONAL_INDEXING_IGNORE_FILETYPES 是普通索引排除的文件模式。
var ADDITIONAL_INDEXING_IGNORE_FILETYPES = []string{
	"*.DS_Store",
	"*-lock.json",
	"*.lock",
	"*.log",
	"*.ttf",
	"*.png",
	"*.jpg",
	"*.jpeg",
	"*.gif",
	"*.mp4",
	"*.svg",
	"*.ico",
	"*.pdf",
	"*.zip",
	"*.gz",
	"*.tar",
	"*.dmg",
	"*.tgz",
	"*.rar",
	"*.7z",
	"*.exe",
	"*.dll",
	"*.obj",
	"*.o",
	"*.o.d",
	"*.a",
	"*.lib",
	"*.so",
	"*.dylib",
	"*.ncb",
	"*.sdf",
	"*.woff",
	"*.woff2",
	"*.eot",
	"*.cur",
	"*.avi",
	"*.mpg",
	"*.mpeg",
	"*.mov",
	"*.mp3",
	"*.mkv",
	"*.webm",
	"*.jar",
	"*.onnx",
	"*.parquet",
	"*.pqt",
	"*.wav",
	"*.webp",
	"*.wasm",
	"*.plist",
	"*.profraw",
	"*.gcda",
	"*.gcno",
	"go.sum",
	"*.gitignore",
	"*.gitkeep",
	"*.tntignore",
	"*.csv",
	"*.uasset",
	"*.pdb",
	"*.bin",
	"*.pag",
	"*.swp",
	"*.jsonl",
	// "*.prompt", // 给模型注入另一套指令容易造成混淆，故不排除
	// Application specific
	".tnt/",
}

// ADDITIONAL_INDEXING_IGNORE_DIRS 是普通索引排除的目录模式。
var ADDITIONAL_INDEXING_IGNORE_DIRS = []string{
	".git/",
	".svn/",
	"node_modules/",
	"dist/",
	"build/",
	"Build/",
	"target/",
	"out/",
	"bin/",
	".pytest_cache/",
	".vscode-test/",
	"__pycache__/",
	"site-packages/",
	".gradle/",
	".mvn/",
	".cache/",
	"gems/",
	"vendor/",

	".venv/",
	"venv/",

	".vscode/",
	".idea/",
	".vs/",
}

// DEFAULT_IGNORE_FILETYPES 是安全与普通文件忽略模式的合集。
var DEFAULT_IGNORE_FILETYPES = append(append([]string{}, DEFAULT_SECURITY_IGNORE_FILETYPES...), ADDITIONAL_INDEXING_IGNORE_FILETYPES...)

// DEFAULT_IGNORE_DIRS 是安全与普通目录忽略模式的合集。
var DEFAULT_IGNORE_DIRS = append(append([]string{}, DEFAULT_SECURITY_IGNORE_DIRS...), ADDITIONAL_INDEXING_IGNORE_DIRS...)

// DEFAULT_IGNORES 是全部默认忽略模式。
var DEFAULT_IGNORES = append(append([]string{}, DEFAULT_IGNORE_FILETYPES...), DEFAULT_IGNORE_DIRS...)

// DefaultIgnoresGlob 是默认忽略模式拼出的 glob 串。
var DefaultIgnoresGlob = "!{" + strings.Join(DEFAULT_IGNORES, ",") + "}"

// Ignore 是 gitignore 风格的路径匹配器。
type Ignore struct {
	rules []ignoreRule
}

type ignoreRule struct {
	negated  bool
	dirOnly  bool
	anchored bool
	re       *regexp.Regexp
}

// NewIgnore 创建匹配器并加入给定模式。
func NewIgnore(patterns ...string) *Ignore {
	ig := &Ignore{}
	ig.Add(patterns)
	return ig
}

// Add 追加模式并返回自身以便链式调用。
func (i *Ignore) Add(patterns []string) *Ignore {
	for _, pattern := range patterns {
		rule, ok := compileIgnoreRule(pattern)
		if ok {
			i.rules = append(i.rules, rule)
		}
	}
	return i
}

// AddIgnore 把另一个匹配器的规则追加到末尾（后加规则优先）。
func (i *Ignore) AddIgnore(other *Ignore) *Ignore {
	if other == nil {
		return i
	}
	i.rules = append(i.rules, other.rules...)
	return i
}

// Clone 复制规则列表，避免共享底层数组被后续修改。
func (i *Ignore) Clone() *Ignore {
	clone := &Ignore{}
	if i != nil {
		clone.rules = append(clone.rules, i.rules...)
	}
	return clone
}

func compileIgnoreRule(raw string) (ignoreRule, bool) {
	pattern := strings.TrimSpace(raw)
	if pattern == "" || strings.HasPrefix(pattern, "#") {
		return ignoreRule{}, false
	}
	var rule ignoreRule
	if strings.HasPrefix(pattern, `\!`) {
		pattern = pattern[1:]
	} else if strings.HasPrefix(pattern, "!") {
		rule.negated = true
		pattern = pattern[1:]
	}
	if strings.HasSuffix(pattern, "/") {
		rule.dirOnly = true
		pattern = strings.TrimSuffix(pattern, "/")
	}
	if strings.HasPrefix(pattern, "/") {
		rule.anchored = true
		pattern = strings.TrimPrefix(pattern, "/")
	}
	if pattern == "" {
		return ignoreRule{}, false
	}
	if strings.Contains(pattern, "/") {
		rule.anchored = true
	}
	expr, err := globToRegex(pattern)
	if err != nil {
		return ignoreRule{}, false
	}
	rule.re = expr
	return rule, true
}

// globToRegex 把 gitignore 通配符模式翻译成锚定整串的正则。
func globToRegex(pattern string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch c {
		case '*':
			if i+1 < len(pattern) && pattern[i+1] == '*' {
				// "**/" 匹配任意层级目录（含零层），"**" 匹配任意字符。
				if i+2 < len(pattern) && pattern[i+2] == '/' {
					b.WriteString("(?:.*/)?")
					i += 2
				} else {
					b.WriteString(".*")
					i++
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		case '[':
			end := strings.IndexByte(pattern[i+1:], ']')
			if end == -1 {
				b.WriteString(`\[`)
				continue
			}
			class := pattern[i+1 : i+1+end]
			if strings.HasPrefix(class, "!") {
				class = "^" + class[1:]
			}
			b.WriteString("[" + class + "]")
			i += end + 1
		case '.', '+', '(', ')', '|', '^', '$', '{', '}', '\\':
			b.WriteByte('\\')
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

// Ignores 判断相对路径是否被忽略；路径带尾部 "/" 表示目录。
func (i *Ignore) Ignores(path string) bool {
	if i == nil || len(i.rules) == 0 {
		return false
	}
	normalized := strings.ReplaceAll(path, "\\", "/")
	normalized = strings.TrimPrefix(normalized, "./")
	isDir := strings.HasSuffix(normalized, "/")
	clean := strings.Trim(normalized, "/")
	if clean == "" {
		return false
	}
	segments := strings.Split(clean, "/")

	ignored := false
	for _, rule := range i.rules {
		if rule.matches(segments, isDir) {
			ignored = !rule.negated
		}
	}
	return ignored
}

func (r ignoreRule) matches(segments []string, isDir bool) bool {
	if r.anchored {
		for k := 1; k <= len(segments); k++ {
			isLast := k == len(segments)
			if r.dirOnly && isLast && !isDir {
				continue
			}
			if r.re.MatchString(strings.Join(segments[:k], "/")) {
				return true
			}
		}
		return false
	}
	for idx, segment := range segments {
		isLast := idx == len(segments)-1
		if r.dirOnly && isLast && !isDir {
			continue
		}
		if r.re.MatchString(segment) {
			return true
		}
	}
	return false
}

// 默认匹配器实例。
var (
	defaultSecurityIgnoreFile           = NewIgnore(DEFAULT_SECURITY_IGNORE_FILETYPES...)
	defaultSecurityIgnoreDir            = NewIgnore(DEFAULT_SECURITY_IGNORE_DIRS...)
	defaultIgnoreFile                   = NewIgnore(DEFAULT_IGNORE_FILETYPES...)
	defaultIgnoreDir                    = NewIgnore(DEFAULT_IGNORE_DIRS...)
	DEFAULT_SECURITY_IGNORE             = strings.Join(DEFAULT_SECURITY_IGNORE_FILETYPES, "\n") + "\n" + strings.Join(DEFAULT_SECURITY_IGNORE_DIRS, "\n")
	DEFAULT_IGNORE                      = strings.Join(DEFAULT_IGNORE_FILETYPES, "\n") + "\n" + strings.Join(DEFAULT_IGNORE_DIRS, "\n")
	DefaultFileAndFolderSecurityIgnores = NewIgnore().AddIgnore(defaultSecurityIgnoreFile).AddIgnore(defaultSecurityIgnoreDir)
	DefaultIgnoreFileAndDir             = NewIgnore().AddIgnore(defaultIgnoreFile).AddIgnore(defaultIgnoreDir)
)

// IsSecurityConcern 判断路径是否指向安全敏感文件或目录。
func IsSecurityConcern(filePathOrURI string) bool {
	if filePathOrURI == "" {
		return false
	}
	filepathValue := util.LocalPathOrUriToPath(filePathOrURI)
	hadTrailingSlash := strings.HasSuffix(filepathValue, "/") || strings.HasSuffix(filepathValue, "\\")
	cleaned := filepath.Clean(filepathValue)
	if filepath.IsAbs(cleaned) {
		dir := filepath.Base(filepath.Dir(cleaned))
		base := filepath.Base(cleaned)
		if dir == "." || dir == string(filepath.Separator) || dir == "" {
			filepathValue = base
		} else {
			filepathValue = dir + "/" + base
		}
		if hadTrailingSlash {
			filepathValue += "/"
		}
	} else {
		filepathValue = cleaned
		if hadTrailingSlash {
			filepathValue += "/"
		}
	}
	if filepathValue == "" || filepathValue == "." || filepathValue == "/" {
		return false
	}
	return DefaultFileAndFolderSecurityIgnores.Ignores(filepathValue)
}

// ThrowIfFileIsSecurityConcern 在路径属于安全敏感内容时返回 TntError。
func ThrowIfFileIsSecurityConcern(filepathValue string) error {
	if IsSecurityConcern(filepathValue) {
		return util.NewTntError(
			util.TntErrorReasonFileIsSecurityConcern,
			"Reading or Editing "+filepathValue+" is not allowed because it is a security concern. Do not attempt to read or edit this file in any way.",
		)
	}
	return nil
}

var gitIgnoreLineSplitRe = regexp.MustCompile(`\r?\n`)
var gitIgnoreCommentOrBlankRe = regexp.MustCompile(`^#|^$`)

// GitIgArrayFromFile 把 ignore 文件内容按行拆分、去空白并过滤注释与空行。
func GitIgArrayFromFile(file string) []string {
	lines := gitIgnoreLineSplitRe.Split(file, -1)
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if gitIgnoreCommentOrBlankRe.MatchString(trimmed) {
			continue
		}
		out = append(out, trimmed)
	}
	return out
}
