// 安全解压 npm 包 tarball：限制压缩/解压体积与条目数，拒绝包目录外的路径与链接项。
//
// 来源：core/util/safeTarball.ts
package util

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ExtractionLimits 是解包上限；零值表示使用默认限制。
type ExtractionLimits struct {
	MaxBytes   int64
	MaxEntries int64
}

const (
	defaultTarballMaxBytes   = 256 * 1024 * 1024
	defaultTarballMaxEntries = 10_000
	tarballCompressedLimit   = 64 * 1024 * 1024
)

type tarballFilter struct {
	maxBytes   int64
	maxEntries int64
	bytes      int64
	count      int64
	err        error
}

// allow 在预检与正式解包两遍都按同一规则过滤条目，并记录第一个错误。
func (f *tarballFilter) allow(name string, hdr *tar.Header) bool {
	if f.err != nil {
		return false
	}
	parts := strings.Split(name, "/")
	if strings.Contains(name, "\\") ||
		strings.HasPrefix(name, "/") ||
		isWindowsDrivePath(name) ||
		containsPart(parts, "..") ||
		len(parts) == 0 || parts[0] != "package" {
		f.err = fmt.Errorf("Archive entry outside the package directory: %s", name)
	} else if !isAllowedTarType(hdr) || hdr.Linkname != "" {
		f.err = fmt.Errorf("Unsupported archive entry type or link: %s", name)
	} else {
		f.count++
		if f.count > f.maxEntries {
			f.err = errors.New("Archive exceeds the entry limit")
		} else if hdr.Size < 0 || f.bytes+hdr.Size > f.maxBytes {
			f.err = errors.New("Archive exceeds the uncompressed size limit")
		} else {
			f.bytes += hdr.Size
		}
	}
	return f.err == nil
}

func isWindowsDrivePath(name string) bool {
	if len(name) < 2 || name[1] != ':' {
		return false
	}
	c := name[0]
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

func containsPart(parts []string, target string) bool {
	for _, part := range parts {
		if part == target {
			return true
		}
	}
	return false
}

func isAllowedTarType(hdr *tar.Header) bool {
	switch hdr.Typeflag {
	case tar.TypeReg, tar.TypeRegA, tar.TypeDir:
		return true
	default:
		return false
	}
}

func openTarar(archive string) (*tar.Reader, func(), error) {
	file, err := os.Open(archive)
	if err != nil {
		return nil, nil, err
	}
	buffered := bufio.NewReader(file)
	magic, err := buffered.Peek(2)
	if err == nil && len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, gzErr := gzip.NewReader(buffered)
		if gzErr != nil {
			_ = file.Close()
			return nil, nil, gzErr
		}
		return tar.NewReader(gz), func() {
			_ = gz.Close()
			_ = file.Close()
		}, nil
	}
	return tar.NewReader(buffered), func() {
		_ = file.Close()
	}, nil
}

func newTarballFilter(limits ExtractionLimits) *tarballFilter {
	maxBytes := limits.MaxBytes
	if maxBytes == 0 {
		maxBytes = defaultTarballMaxBytes
	}
	maxEntries := limits.MaxEntries
	if maxEntries == 0 {
		maxEntries = defaultTarballMaxEntries
	}
	return &tarballFilter{maxBytes: maxBytes, maxEntries: maxEntries}
}

// SafeExtractTarball 先完整预检归档，再解压到 destination。
func SafeExtractTarball(archive, destination string, limits ExtractionLimits) error {
	stat, err := os.Lstat(archive)
	if err != nil {
		return err
	}
	if !stat.Mode().IsRegular() || stat.Size() > tarballCompressedLimit {
		return errors.New("Archive exceeds the compressed size limit or is not a regular file")
	}

	preflight := newTarballFilter(limits)
	reader, closer, err := openTarar(archive)
	if err != nil {
		return err
	}
	for {
		hdr, nextErr := reader.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			closer()
			return nextErr
		}
		if !preflight.allow(hdr.Name, hdr) {
			break
		}
	}
	closer()
	if preflight.err != nil {
		return preflight.err
	}

	absolute, err := filepath.Abs(destination)
	if err != nil {
		return err
	}
	volume := filepath.VolumeName(absolute)
	current := volume + string(filepath.Separator)
	rest := strings.TrimPrefix(absolute, current)
	for _, segment := range strings.Split(rest, string(filepath.Separator)) {
		if segment == "" {
			continue
		}
		current = filepath.Join(current, segment)
		info, statErr := os.Lstat(current)
		if statErr == nil && info.Mode()&os.ModeSymlink != 0 {
			// 根目录下的系统别名（macOS 的 /var、/tmp、/etc）由系统维护，不是用户可控路径。
			if filepath.Dir(current) != string(filepath.Separator) {
				return errors.New("Archive destination contains a symbolic link")
			}
		}
	}
	if err := os.MkdirAll(absolute, 0o755); err != nil {
		return err
	}

	extraction := newTarballFilter(limits)
	reader, closer, err = openTarar(archive)
	if err != nil {
		return err
	}
	defer closer()
	for {
		hdr, nextErr := reader.Next()
		if nextErr == io.EOF {
			break
		}
		if nextErr != nil {
			return nextErr
		}
		if !extraction.allow(hdr.Name, hdr) {
			break
		}
		target := filepath.Join(absolute, filepath.FromSlash(hdr.Name))
		if hdr.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		out, createErr := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if createErr != nil {
			return createErr
		}
		_, copyErr := io.Copy(out, reader)
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
	}
	return extraction.err
}
