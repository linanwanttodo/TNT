// Package startup 提供版本号读取、GitHub Releases 最新版本探测与语义化版本比较。
// 来源：core/startup/version.ts
package startup

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var hostPackageRoot string

// SetVersionPackageRoot 指定上报版本号所用的包根目录；传空串清除。
func SetVersionPackageRoot(root string) {
	hostPackageRoot = root
}

func readPackageVersion(root string) string {
	candidate := filepath.Join(root, "package.json")
	raw, err := os.ReadFile(candidate)
	if err != nil {
		return ""
	}
	var parsed struct {
		Version any `json:"version"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return ""
	}
	version, ok := parsed.Version.(string)
	if !ok || version == "" {
		return ""
	}
	return version
}

// GetVersion 返回当前进程应上报的版本号；找不到 package.json 时告警并返回 "unknown"。
func GetVersion(packageRoot string) string {
	roots := []string{}
	if packageRoot != "" {
		roots = append(roots, packageRoot)
	}
	if hostPackageRoot != "" {
		roots = append(roots, hostPackageRoot)
	}
	for _, root := range roots {
		if version := readPackageVersion(root); version != "" {
			return version
		}
	}
	if exe, err := os.Executable(); err == nil {
		here := filepath.Dir(exe)
		for _, up := range []string{"..", "../..", "../../.."} {
			if version := readPackageVersion(filepath.Join(here, up)); version != "" {
				return version
			}
		}
	}
	fmt.Fprintln(os.Stderr, "Warning: Could not read version from package.json")
	return "unknown"
}

const (
	releaseAPI  = "https://api.github.com/repos/linanwanttodo/TNT/releases/latest"
	releasePage = "https://github.com/linanwanttodo/TNT/releases/latest"
)

var (
	latestVersionMu    sync.Mutex
	latestVersionCache *latestVersionResult
)

type latestVersionResult struct {
	once    sync.Once
	version string
}

// TagFromReleaseURL 把 .../releases/tag/v1.2.3 解析为 "1.2.3"，其它输入返回 ""。
func TagFromReleaseURL(rawURL string) string {
	match := regexp.MustCompile(`/releases/tag/v?([^/?#]+)`).FindStringSubmatch(rawURL)
	if match == nil {
		return ""
	}
	return match[1]
}

// assertConfiguredHTTPURL 对应 urlGuard.assertConfiguredHttpUrl：只允许 http/https。
// shortcut: 只做协议与 URL 解析校验，未做 DNS 私网地址检查；待 core/util/publicHttpUrl 落盘后替换。
func assertConfiguredHTTPURL(input string) error {
	parsed, err := url.Parse(input)
	if err != nil {
		return fmt.Errorf("Invalid URL: %s", input)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return fmt.Errorf("Blocked non-HTTP(S) URL: %s", parsed.Scheme)
	}
	return nil
}

// GetLatestVersion 查询 GitHub Releases 最新版本号；结果缓存，失败返回 ""。
// 没有参数：调用方不传取消，探测不可取消。
func GetLatestVersion() string {
	latestVersionMu.Lock()
	cached := latestVersionCache
	if cached == nil {
		cached = &latestVersionResult{}
		latestVersionCache = cached
	}
	latestVersionMu.Unlock()

	cached.once.Do(func() {
		cached.version = probeLatestVersion()
	})
	return cached.version
}

func probeLatestVersion() string {
	client := &http.Client{Timeout: 3 * time.Second}
	if err := assertConfiguredHTTPURL(releaseAPI); err != nil {
		return probeReleasePage(client)
	}
	req, _ := http.NewRequest(http.MethodGet, releaseAPI, nil)
	req.Header.Set("User-Agent", "tnt-cli")
	req.Header.Set("Accept", "application/vnd.github+json")
	if resp, err := client.Do(req); err == nil {
		defer resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			var body struct {
				TagName string `json:"tag_name"`
			}
			if json.NewDecoder(resp.Body).Decode(&body) == nil {
				if tag := strings.TrimPrefix(body.TagName, "v"); tag != "" {
					return tag
				}
			}
		}
	}
	return probeReleasePage(client)
}

func probeReleasePage(client *http.Client) string {
	if err := assertConfiguredHTTPURL(releasePage); err != nil {
		return ""
	}
	req, err := http.NewRequest(http.MethodGet, releasePage, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "tnt-cli")
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return TagFromReleaseURL(resp.Request.URL.String())
	}
	return ""
}

// CompareVersions 比较当前版本与最新版本，返回 "newer" / "same" / "older"。
func CompareVersions(current, latest string) string {
	if current == "unknown" || latest == "unknown" {
		return "same"
	}
	currentParts := parseVersion(current)
	latestParts := parseVersion(latest)
	for i := 0; i < 3; i++ {
		if currentParts[i] > latestParts[i] {
			return "newer"
		}
		if currentParts[i] < latestParts[i] {
			return "older"
		}
	}
	return "same"
}

func parseVersion(version string) [3]int {
	var parts [3]int
	trimmed := strings.TrimPrefix(version, "v")
	split := strings.Split(trimmed, ".")
	for i := 0; i < len(split) && i < 3; i++ {
		if n, err := strconv.Atoi(split[i]); err == nil {
			parts[i] = n
		}
	}
	return parts
}
