// zip 插件来源的安装：校验 https 与 sha256、限制下载/解压体积与条目数、
// 拒绝不安全路径后在临时目录解包，清单名称匹配才换入目标目录。
//
// 来源：core/plugins/pluginArchive.ts
package plugins

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	maxZipDownloadBytes  = 32 * 1024 * 1024
	maxZipExtractedBytes = 128 * 1024 * 1024
	maxZipEntries        = 10_000
)

// ZipPluginSource 是 zip 类型插件来源。
type ZipPluginSource struct {
	Source string  `json:"source"`
	Type   string  `json:"type"`
	URL    string  `json:"url"`
	Sha256 string  `json:"sha256"`
	Path   *string `json:"path,omitempty"`
}

var (
	sha256HexPattern   = regexp.MustCompile(`(?i)^[a-f0-9]{64}$`)
	controlCharPattern = regexp.MustCompile(`[\x00-\x1f]`)
)

func zipInvalidError(reason string) error {
	return errors.New(i18n.T("plugins.zipInvalid", map[string]any{"reason": reason}))
}

func safeRelative(value string) (string, error) {
	unsafe := value == "" ||
		strings.Contains(value, "\\") ||
		strings.Contains(value, ":") ||
		controlCharPattern.MatchString(value) ||
		strings.HasPrefix(value, "/")
	if !unsafe {
		for _, part := range strings.Split(value, "/") {
			if part == ".." || part == "." {
				unsafe = true
				break
			}
		}
	}
	if unsafe {
		return "", errors.New(i18n.T("plugins.zipUnsafePath", map[string]any{"path": value}))
	}
	return strings.TrimRight(value, "/"), nil
}

func downloadZip(source ZipPluginSource, deps MarketplaceDeps) ([]byte, error) {
	parsed, err := url.Parse(source.URL)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil {
		return nil, errors.New(i18n.T("plugins.zipNeedsHttps", nil))
	}
	if !sha256HexPattern.MatchString(source.Sha256) {
		return nil, errors.New(i18n.T("plugins.zipNeedsChecksum", nil))
	}
	var response *http.Response
	if deps.FetchArchive != nil {
		response, err = deps.FetchArchive(parsed.String(), &util.HTTPRequestInit{})
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		response, err = util.FetchPublicURL(ctx, parsed.String(), &util.HTTPRequestInit{}, nil)
	}
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, errors.New(fmt.Sprintf("HTTP %d", response.StatusCode))
	}
	if response.ContentLength > maxZipDownloadBytes {
		return nil, errors.New(i18n.T("plugins.zipTooLarge", nil))
	}
	if response.Body == nil {
		return nil, errors.New(i18n.T("plugins.zipEmpty", nil))
	}
	var buffer bytes.Buffer
	size, err := io.Copy(&buffer, io.LimitReader(response.Body, maxZipDownloadBytes+1))
	if err != nil {
		return nil, err
	}
	if size > maxZipDownloadBytes {
		return nil, errors.New(i18n.T("plugins.zipTooLarge", nil))
	}
	bytesRead := buffer.Bytes()
	digest := sha256.Sum256(bytesRead)
	if hex.EncodeToString(digest[:]) != strings.ToLower(source.Sha256) {
		return nil, errors.New(i18n.T("plugins.zipChecksumMismatch", nil))
	}
	return bytesRead, nil
}

// InstallZipPlugin 下载并解包 zip 插件到 target，校验清单名称与 pluginName 一致。
func InstallZipPlugin(source ZipPluginSource, target, pluginName string, deps MarketplaceDeps) error {
	subpath := ""
	if source.Path != nil {
		safe, err := safeRelative(*source.Path)
		if err != nil {
			return err
		}
		subpath = safe
	}
	archive, err := downloadZip(source, deps)
	if err != nil {
		return err
	}
	reader, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return zipInvalidError(err.Error())
	}
	if len(reader.File) > maxZipEntries {
		return errors.New(i18n.T("plugins.zipTooLarge", nil))
	}
	// Go 的 zip 库不会消毒遍历名，使用前先校验原始条目名。
	for _, entry := range reader.File {
		if _, err := safeRelative(entry.Name); err != nil {
			return err
		}
		modeType := entry.Mode() & os.ModeType
		if modeType != 0 && modeType != os.ModeDir {
			return errors.New(i18n.T("plugins.zipUnsafePath", map[string]any{"path": entry.Name}))
		}
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	staging, err := os.MkdirTemp(filepath.Dir(target), ".zip-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)
	extracted := int64(0)
	for _, entry := range reader.File {
		if entry.FileInfo().IsDir() {
			continue
		}
		if subpath != "" && !strings.HasPrefix(entry.Name, subpath+"/") {
			continue
		}
		relative := entry.Name
		if subpath != "" {
			relative = entry.Name[len(subpath)+1:]
		}
		safe, err := safeRelative(relative)
		if err != nil {
			return err
		}
		output := filepath.Join(staging, filepath.FromSlash(safe))
		opened, err := entry.Open()
		if err != nil {
			return zipInvalidError(err.Error())
		}
		remaining := maxZipExtractedBytes - extracted
		content, err := io.ReadAll(io.LimitReader(opened, remaining+1))
		opened.Close()
		if err != nil {
			return zipInvalidError(err.Error())
		}
		if int64(len(content)) > remaining {
			return errors.New(i18n.T("plugins.zipTooLarge", nil))
		}
		extracted += int64(len(content))
		if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(output, content, 0o644); err != nil {
			return err
		}
	}
	plugin := LoadPluginFromDirectory(staging, "")
	if plugin == nil || plugin.Name != pluginName {
		return errors.New(i18n.T("plugins.zipManifestMismatch", map[string]any{"name": pluginName}))
	}
	_ = os.RemoveAll(target)
	return os.Rename(staging, target)
}
