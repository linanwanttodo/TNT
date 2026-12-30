// IDE 路径工具：把相对路径解析到工作区目录内，或在多个工作区里推断最匹配的 URI。
//
// 来源：core/util/ideUtils.ts
package util

import (
	"context"
	"errors"
	"net/url"
	"path"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// uriPathToPathSegment 把路径切成逐段 URL 编码后的形式。
func uriPathToPathSegment(p string) string {
	clean := strings.ReplaceAll(p, "\\", "/")
	clean = strings.TrimPrefix(clean, "/")
	clean = strings.TrimSuffix(clean, "/")
	parts := strings.Split(clean, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func uriCleanPath(rawURI string) string {
	parsed, err := url.Parse(rawURI)
	if err != nil {
		return strings.Trim(rawURI, "/")
	}
	clean := strings.TrimPrefix(parsed.Path, "/")
	clean = strings.TrimSuffix(clean, "/")
	return clean
}

func uriPathBasename(rawURI string) string {
	clean := uriCleanPath(rawURI)
	parts := strings.Split(clean, "/")
	basename := parts[len(parts)-1]
	if decoded, err := url.PathUnescape(basename); err == nil {
		return decoded
	}
	return basename
}

// uriFileExtension 返回 URI 对应文件的小写扩展名（无扩展名返回空串）。
func uriFileExtension(rawURI string) string {
	base := uriPathBasename(rawURI)
	parts := strings.Split(base, ".")
	if len(parts) < 2 {
		return ""
	}
	return strings.ToLower(parts[len(parts)-1])
}

// uriJoinPathsToURI 将相对路径段编码后拼到基础 URI 上，并折叠点段。
func uriJoinPathsToURI(baseURI string, pathSegments ...string) string {
	base := baseURI
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	encoded := make([]string, 0, len(pathSegments))
	for _, segment := range pathSegments {
		encoded = append(encoded, uriPathToPathSegment(segment))
	}
	return uriResolve(base, strings.Join(encoded, "/"))
}

// uriJoinEncodedPathSegmentToURI 拼上已经编码好的路径段。
func uriJoinEncodedPathSegmentToURI(baseURI, pathSegment string) string {
	base := baseURI
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	return uriResolve(base, pathSegment)
}

func uriResolve(base, relative string) string {
	parsedBase, err := url.Parse(base)
	if err != nil {
		return base + relative
	}
	parsedRelative, err := url.Parse(relative)
	if err != nil {
		return base + relative
	}
	resolved := parsedBase.ResolveReference(parsedRelative)
	return resolved.String()
}

// uriFindInDirs 在候选目录里查找 URI 所属目录；返回相对路径（找不到时为 basename）。
func uriFindInDirs(rawURI string, dirURICandidates []string) (string, bool) {
	uriParts := strings.Split(uriCleanPath(rawURI), "/")
	uriScheme := ""
	if parsed, err := url.Parse(rawURI); err == nil {
		uriScheme = parsed.Scheme
	}
	for _, dir := range dirURICandidates {
		dirScheme := ""
		if parsed, err := url.Parse(dir); err == nil {
			dirScheme = parsed.Scheme
		}
		if uriScheme != dirScheme {
			continue
		}
		dirParts := strings.Split(uriCleanPath(dir), "/")
		if len(uriParts) < len(dirParts) {
			continue
		}
		match := true
		for i := range dirParts {
			if dirParts[i] != uriParts[i] {
				match = false
				break
			}
		}
		if !match {
			continue
		}
		relative := make([]string, 0, len(uriParts)-len(dirParts))
		for _, part := range uriParts[len(dirParts):] {
			if decoded, err := url.PathUnescape(part); err == nil {
				relative = append(relative, decoded)
			} else {
				relative = append(relative, part)
			}
		}
		return strings.Join(relative, "/"), true
	}
	return uriPathBasename(rawURI), false
}

// uriIsWithinDirs 判断 URI 是否位于候选目录之内（含目录自身）。
func uriIsWithinDirs(rawURI string, dirURICandidates []string) bool {
	if _, found := uriFindInDirs(rawURI, dirURICandidates); found {
		return true
	}
	// 无 scheme 的路径（旧 IDE 适配器/测试）按斜杠、大小写折叠后比较。
	normalize := func(value string) string {
		slashed := strings.ReplaceAll(value, "\\", "/")
		return strings.ToLower(slashed)
	}
	target := normalize(rawURI)
	for _, dir := range dirURICandidates {
		normalizedDir := normalize(dir)
		base := normalizedDir
		if !strings.HasSuffix(base, "/") {
			base += "/"
		}
		if target == normalizedDir || strings.HasPrefix(target, base) {
			return true
		}
	}
	return false
}

// ResolveRelativePathInDir 在工作区目录里解析相对路径，只返回确实存在的 URI；
// 解析后逃出目录（如 ../../etc/passwd）的候选会被跳过。空串表示未找到。
func ResolveRelativePathInDir(ctx context.Context, relPath string, ide core.IDE, dirURICandidates ...string) (string, error) {
	dirs := dirURICandidates
	if len(dirs) == 0 {
		workspaceDirs, err := ide.GetWorkspaceDirs(ctx)
		if err != nil {
			return "", err
		}
		dirs = workspaceDirs
	}
	for _, dirURI := range dirs {
		fullURI := uriJoinPathsToURI(dirURI, relPath)
		if !uriIsWithinDirs(fullURI, []string{dirURI}) {
			continue
		}
		exists, err := ide.FileExists(ctx, fullURI)
		if err != nil {
			return "", err
		}
		if exists {
			return fullURI, nil
		}
	}
	return "", nil
}

// InferResolvedURIFromRelativePath 为可能尚不存在的相对路径推断最匹配的目录 URI：
// 从最短后缀到最长后缀找唯一存在的匹配；没有唯一匹配时退回第一个目录。
func InferResolvedURIFromRelativePath(ctx context.Context, relativePathRaw string, ide core.IDE, dirCandidates ...string) (string, error) {
	relativePath := strings.ReplaceAll(strings.TrimSpace(relativePathRaw), "\\", "/")
	dirs := dirCandidates
	if len(dirs) == 0 {
		workspaceDirs, err := ide.GetWorkspaceDirs(ctx)
		if err != nil {
			return "", err
		}
		dirs = workspaceDirs
	}
	if len(dirs) == 0 {
		return "", errors.New("inferResolvedUriFromRelativePath: no dirs provided")
	}

	segments := strings.Split(uriPathToPathSegment(relativePath), "/")
	var suffixes []string
	for i := len(segments) - 1; i >= 0; i-- {
		suffixes = append(suffixes, strings.Join(segments[i:], "/"))
	}

	for _, suffix := range suffixes {
		type existingCandidate struct {
			dir        string
			partialURI string
		}
		var existing []existingCandidate
		for _, dir := range dirs {
			partialURI := uriJoinEncodedPathSegmentToURI(dir, suffix)
			exists, err := ide.FileExists(ctx, partialURI)
			if err != nil {
				return "", err
			}
			if exists {
				existing = append(existing, existingCandidate{dir: dir, partialURI: partialURI})
			}
		}
		if len(existing) == 1 {
			return uriJoinEncodedPathSegmentToURI(existing[0].dir, strings.Join(segments, "/")), nil
		}
	}

	activeFile, err := ide.GetCurrentFile(ctx)
	if err != nil {
		return "", err
	}
	if activeFile != nil && strings.HasSuffix(activeFile.Path, relativePath) {
		return activeFile.Path, nil
	}

	return uriJoinPathsToURI(dirs[0], relativePath), nil
}

// 保留 path 包导入的语义占位（与 TS 的 posix path 行为对齐时使用）。
var _ = path.Base
