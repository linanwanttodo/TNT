// MCP 市场：精选服务器清单、安全公告、写入用户 mcp.json 的安装函数，
// 以及把公共 registry 条目解析成可安装形态。
// 写出的文件形状与其他 Claude 兼容客户端一致（mcpServers.<name>）。
//
// 来源：core/mcp/marketplace.ts
package mcp

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// MarketplaceServer 是市场清单里的一个服务器定义。
type MarketplaceServer struct {
	Name        string
	Title       string
	Description string
	Command     string
	Args        []string
	// EnvKeys 是服务器需要的环境变量名，写入时用空占位符。
	EnvKeys  []string
	Homepage string
}

// ResolvedMarketplaceServer 是从 registry 解析出的可安装服务器：要么 stdio，要么远程端点。
type ResolvedMarketplaceServer struct {
	Name        string
	Title       string
	Description string
	Command     string
	Args        []string
	URL         string
	Transport   string
	EnvKeys     []string
}

// MCPMarketplace 是 `/mcp market` 提供的精选服务器。
var MCPMarketplace = []MarketplaceServer{
	{
		Name:        "filesystem",
		Title:       "Filesystem",
		Description: "Read and write files inside the directories you allow",
		Command:     "npx",
		// 明确固定版本：2.5.0 低于按日期版本化的 2025.x/2026.x，不固定可能一直跑修复前的代码。
		Args: []string{"-y", "@modelcontextprotocol/server-filesystem@2.5.0", "<cwd>"},
	},
	{
		Name:        "github",
		Title:       "GitHub",
		Description: "Repositories, issues and pull requests",
		Command:     "npx",
		Args:        []string{"-y", "@modelcontextprotocol/server-github"},
		EnvKeys:     []string{"GITHUB_PERSONAL_ACCESS_TOKEN"},
	},
	{
		Name:        "memory",
		Title:       "Memory",
		Description: "A persistent knowledge graph for the assistant",
		Command:     "npx",
		Args:        []string{"-y", "@modelcontextprotocol/server-memory"},
	},
	{
		Name:        "sequential-thinking",
		Title:       "Sequential thinking",
		Description: "Structured step-by-step reasoning helper",
		Command:     "npx",
		Args:        []string{"-y", "@modelcontextprotocol/server-sequential-thinking"},
	},
	{
		Name:        "fetch",
		Title:       "Fetch",
		Description: "Fetch a URL and convert it for the model",
		Command:     "uvx",
		Args:        []string{"mcp-server-fetch"},
	},
	{
		Name:        "time",
		Title:       "Time",
		Description: "Current time and timezone conversion",
		Command:     "uvx",
		Args:        []string{"mcp-server-time"},
	},
	{
		Name:        "puppeteer",
		Title:       "Puppeteer",
		Description: "Drive a headless browser",
		Command:     "npx",
		Args:        []string{"-y", "@modelcontextprotocol/server-puppeteer"},
	},
}

// MarketplaceConfigPath 返回用户 mcp.json 路径；home 为空时使用全局目录。
func MarketplaceConfigPath(home string) string {
	if home == "" {
		home = util.Env.ContinueHome()
	}
	return filepath.Join(home, "mcp.json")
}

// McpServerSecurityAdvisory 是已知需升级的包与最低安全版本。
type McpServerSecurityAdvisory struct {
	PackageName        string
	MinimumSafeVersion string
	Message            string
}

// MCPServerSecurityAdvisories 是安全公告清单。
var MCPServerSecurityAdvisories = []McpServerSecurityAdvisory{
	{
		PackageName:        "@modelcontextprotocol/server-filesystem",
		MinimumSafeVersion: "2.5.0",
		Message:            "Security update required: @modelcontextprotocol/server-filesystem 2.5.0 fixes a CPU exhaustion flaw in read_text_file. Date-versioned 2025.x/2026.x releases sort above 2.5.0, so reinstall the filesystem server from the market or pin @modelcontextprotocol/server-filesystem@2.5.0 explicitly.",
	},
}

var semverRe = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)

type semanticVersion struct {
	parts      [3]int
	prerelease bool
}

func parseSemanticVersion(value string) (semanticVersion, bool) {
	match := semverRe.FindStringSubmatch(strings.TrimSpace(value))
	if match == nil {
		return semanticVersion{}, false
	}
	var parsed semanticVersion
	for i := 0; i < 3; i++ {
		number, err := strconv.Atoi(match[i+1])
		if err != nil {
			return semanticVersion{}, false
		}
		parsed.parts[i] = number
	}
	parsed.prerelease = match[4] != ""
	return parsed, true
}

func isAtLeastSemanticVersion(installed, minimum string) bool {
	current, okCurrent := parseSemanticVersion(installed)
	required, okRequired := parseSemanticVersion(minimum)
	if !okCurrent || !okRequired {
		return false
	}
	// 按日期版本化的发布（2025.x、2026.x）主版本是年份，包管理器把它们排在
	// 语义修复版之前，绝不能当作已修复版本接受。
	if current.parts[0] >= 2000 {
		return false
	}
	for index := 0; index < 3; index++ {
		if current.parts[index] > required.parts[index] {
			return true
		}
		if current.parts[index] < required.parts[index] {
			return false
		}
	}
	return !current.prerelease
}

// McpServerSecurityWarning 对安装了已知有修复版本的包返回安全公告；
// 空串表示没有警告（对应 TS 的 undefined）。
func McpServerSecurityWarning(server map[string]any) string {
	rawArgs, ok := server["args"].([]any)
	if !ok {
		if stringArgs, ok := server["args"].([]string); ok {
			rawArgs = make([]any, len(stringArgs))
			for i, arg := range stringArgs {
				rawArgs[i] = arg
			}
		} else {
			return ""
		}
	}
	for _, advisory := range MCPServerSecurityAdvisories {
		for _, rawArg := range rawArgs {
			arg, ok := rawArg.(string)
			if !ok {
				continue
			}
			if arg != advisory.PackageName && !strings.HasPrefix(arg, advisory.PackageName+"@") {
				continue
			}
			version := ""
			hasVersion := false
			if arg != advisory.PackageName {
				version = arg[len(advisory.PackageName)+1:]
				hasVersion = true
			}
			if hasVersion && isAtLeastSemanticVersion(version, advisory.MinimumSafeVersion) {
				return ""
			}
			return advisory.Message
		}
	}
	return ""
}

// InstalledMarketplaceNames 返回用户 mcp.json 里已有的服务器名。
func InstalledMarketplaceNames(home string) map[string]struct{} {
	names := make(map[string]struct{})
	file := MarketplaceConfigPath(home)
	if _, err := os.Stat(file); err != nil {
		return names
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return names
	}
	parsed, err := util.ParseJSONWithLimits[map[string]any](string(data), util.JsonParseLimits{})
	if err != nil || parsed == nil {
		return names
	}
	servers, ok := parsed["mcpServers"].(map[string]any)
	if !ok {
		return names
	}
	for name := range servers {
		names[name] = struct{}{}
	}
	return names
}

// RemoteServerConfig 描述远程服务器的 url 与 transport。
type RemoteServerConfig struct {
	URL  string
	Type string
}

// InstallMarketplaceServer 把服务器写入（或替换）用户 mcp.json 的一个条目。
// 保留其他服务器和未知顶层键，写入是原子的；格式错误的现有文件会被拒绝而不是整份覆盖。
func InstallMarketplaceServer(server MarketplaceServer, home string, remote *RemoteServerConfig) (string, error) {
	file := MarketplaceConfigPath(home)
	document := map[string]any{}
	if _, err := os.Stat(file); err == nil {
		data, readErr := os.ReadFile(file)
		if readErr != nil {
			return "", readErr
		}
		parsed, parseErr := util.ParseJSONWithLimits[any](string(data), util.JsonParseLimits{})
		if parseErr != nil {
			return "", fmt.Errorf("%s", i18n.T("mcp.overwriteMalformed", map[string]any{
				"file":   file,
				"reason": parseErr.Error(),
			}))
		}
		parsedMap, ok := parsed.(map[string]any)
		if !ok || parsedMap == nil {
			return "", fmt.Errorf("%s", i18n.T("mcp.overwriteNotObject", map[string]any{"file": file}))
		}
		document = parsedMap
		if raw, exists := document["mcpServers"]; exists {
			if _, ok := raw.(map[string]any); !ok {
				return "", fmt.Errorf("%s", i18n.T("mcp.overwriteServersNotObject", map[string]any{"file": file}))
			}
		}
	}

	servers, _ := document["mcpServers"].(map[string]any)
	if servers == nil {
		servers = map[string]any{}
	}

	// 重装不能静默清掉用户已填的环境变量（API token 就在里面）：
	// 保留已有值，只为新声明的键补空占位符。
	existingEnv := map[string]any{}
	if existing, ok := servers[server.Name].(map[string]any); ok {
		if rawEnv, ok := existing["env"].(map[string]any); ok {
			for key, value := range rawEnv {
				existingEnv[key] = value
			}
		}
	}
	for _, key := range server.EnvKeys {
		if _, exists := existingEnv[key]; !exists {
			existingEnv[key] = ""
		}
	}

	entry := map[string]any{}
	if remote != nil {
		entry["url"] = remote.URL
		entry["type"] = remote.Type
	} else {
		cwd, _ := os.Getwd()
		args := make([]string, 0, len(server.Args))
		for _, arg := range server.Args {
			if arg == "<cwd>" {
				args = append(args, cwd)
			} else {
				args = append(args, arg)
			}
		}
		entry["command"] = server.Command
		entry["args"] = args
	}
	if len(existingEnv) > 0 {
		entry["env"] = existingEnv
	}
	servers[server.Name] = entry
	document["mcpServers"] = servers

	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return "", err
	}
	encoded, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return "", err
	}
	if err := util.WriteFileAtomically(file, string(encoded)+"\n"); err != nil {
		return "", err
	}
	return file, nil
}

// InstallResolvedServer 把一个 registry 解析结果写入 mcp.json。
func InstallResolvedServer(server ResolvedMarketplaceServer, home string) (string, error) {
	if strings.TrimSpace(server.Name) == "" {
		return "", fmt.Errorf("%s", i18n.T("mcp.serverMissingName", nil))
	}
	if server.Command == "" && server.URL == "" {
		return "", fmt.Errorf("Server %s has no installable transport", server.Name)
	}
	if server.URL != "" {
		parsed, err := url.Parse(server.URL)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
			return "", fmt.Errorf("%s", i18n.T("mcp.serverNonHttpUrl", map[string]any{"name": server.Name}))
		}
	}
	marketplaceServer := MarketplaceServer{
		Name:        server.Name,
		Title:       server.Title,
		Description: server.Description,
		Command:     server.Command,
		Args:        server.Args,
		EnvKeys:     server.EnvKeys,
	}
	if server.URL != "" {
		transport := server.Transport
		if transport == "" {
			transport = "streamable-http"
		}
		return InstallMarketplaceServer(marketplaceServer, home, &RemoteServerConfig{URL: server.URL, Type: transport})
	}
	return InstallMarketplaceServer(marketplaceServer, home, nil)
}

// RegistryPackage 是 registry 条目的包信息。
type RegistryPackage struct {
	RegistryType string `json:"registry_type,omitempty"`
	Identifier   string `json:"identifier,omitempty"`
	Version      string `json:"version,omitempty"`
	Transport    string `json:"transport,omitempty"`
}

// RegistryRemote 是 registry 条目的远程端点信息。
type RegistryRemote struct {
	Type string `json:"type,omitempty"`
	URL  string `json:"url,omitempty"`
}

// RegistryServerEntry 是公共 MCP registry 的一条记录。
type RegistryServerEntry struct {
	Name        string            `json:"name,omitempty"`
	Title       string            `json:"title,omitempty"`
	Description string            `json:"description,omitempty"`
	Version     string            `json:"version,omitempty"`
	Packages    []RegistryPackage `json:"packages,omitempty"`
	Remotes     []RegistryRemote  `json:"remotes,omitempty"`
}

var (
	registryNamePattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)
	npmIdentifierPattern = regexp.MustCompile(`^(?:@[A-Za-z0-9][A-Za-z0-9._-]*/)?[A-Za-z0-9][A-Za-z0-9._-]*$`)
	versionPattern       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]*$`)
)

// IsValidRegistryServerName 报告名称是否可作为 mcp.json 键与查找参数：
// 带空白、控制字符、前导 -（像 flag）或 `..` 段的都不要。
func IsValidRegistryServerName(name string) bool {
	return registryNamePattern.MatchString(name) &&
		!strings.Contains(name, "..") &&
		!strings.HasSuffix(name, "/") &&
		!strings.Contains(name, "//")
}

// ResolveRegistryServer 把 registry 条目解析成可安装形态并校验会进入启动命令的字段。
// 名称或包标识非法时返回 error；列出搜索结果的调用方应跳过抛错条目。
func ResolveRegistryServer(entry RegistryServerEntry) (ResolvedMarketplaceServer, error) {
	name := strings.TrimPrefix(entry.Name, "npm/")
	if !IsValidRegistryServerName(name) {
		encoded, _ := json.Marshal(entry.Name)
		return ResolvedMarketplaceServer{}, fmt.Errorf("%s", i18n.T("mcp.invalidRegistryName", map[string]any{"name": string(encoded)}))
	}
	var pkg *RegistryPackage
	for i := range entry.Packages {
		candidate := &entry.Packages[i]
		if candidate.RegistryType == "npm" && candidate.Identifier != "" {
			pkg = candidate
			break
		}
	}
	var remote *RegistryRemote
	for i := range entry.Remotes {
		if entry.Remotes[i].URL != "" {
			remote = &entry.Remotes[i]
			break
		}
	}
	var args []string
	if pkg != nil && pkg.Identifier != "" {
		// 标识可能自带版本后缀（pkg@1.2.3、@scope/pkg@1.2.3）；拆下来让下面只固定一次。
		at := strings.LastIndex(pkg.Identifier, "@")
		bare := pkg.Identifier
		identifierVersion := ""
		hasIdentifierVersion := false
		if at > 0 {
			bare = pkg.Identifier[:at]
			identifierVersion = pkg.Identifier[at+1:]
			hasIdentifierVersion = true
		}
		if !npmIdentifierPattern.MatchString(bare) || (hasIdentifierVersion && !versionPattern.MatchString(identifierVersion)) {
			encoded, _ := json.Marshal(pkg.Identifier)
			return ResolvedMarketplaceServer{}, fmt.Errorf("%s", i18n.T("mcp.invalidNpmIdentifier", map[string]any{
				"name":       name,
				"identifier": string(encoded),
			}))
		}
		version := pkg.Version
		if version == "" && hasIdentifierVersion {
			version = identifierVersion
		}
		if version == "" {
			version = entry.Version
		}
		pinned := bare
		if version != "" && versionPattern.MatchString(version) {
			pinned = bare + "@" + version
		}
		args = []string{"-y", pinned}
	}
	resolved := ResolvedMarketplaceServer{
		Name:        name,
		Title:       entry.Title,
		Description: entry.Description,
		Transport:   "streamable-http",
		Args:        args,
	}
	if resolved.Title == "" {
		resolved.Title = name
	}
	if pkg != nil && pkg.Identifier != "" {
		resolved.Command = "npx"
	} else if remote != nil {
		resolved.URL = remote.URL
	}
	if remote != nil && remote.Type == "sse" {
		resolved.Transport = "sse"
	}
	return resolved, nil
}
