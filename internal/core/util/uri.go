// URI 路径工具：在目录候选中定位 URI、取相对路径/文件名/扩展名、拼接 URI。
//
// 来源：core/util/uri.ts
package util

import (
	"fmt"
	"net/url"
	"path"
	"regexp"
	"runtime"
	"strings"
)

// PathToURIPathSegment 把任意 OS 路径转成无首尾斜杠、逐段编码的 URI 路径。
func PathToURIPathSegment(p string) string {
	clean := strings.ReplaceAll(p, "\\", "/")
	clean = strings.TrimPrefix(clean, "/")
	clean = strings.TrimSuffix(clean, "/")
	parts := strings.Split(clean, "/")
	for i, part := range parts {
		parts[i] = encodeURIComponent(part)
	}
	return strings.Join(parts, "/")
}

// encodeURIComponent 等价 JS 的 encodeURIComponent（不转义 !'()*-._~）。
func encodeURIComponent(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') ||
			strings.IndexByte("-_.!~*'()", c) >= 0 {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&0x0f])
	}
	return b.String()
}

func decodeURIComponent(s string) string {
	decoded, err := url.PathUnescape(s)
	if err != nil {
		return s
	}
	return decoded
}

func parseURI(raw string) (scheme, uriPath string, err error) {
	// Windows 本地路径（C:\... 或 C:/...）按 file URI 处理，避免被解析成 scheme "c"。
	if len(raw) >= 2 && raw[1] == ':' && (len(raw) == 2 || raw[2] == '\\' || raw[2] == '/') {
		return "file", "/" + strings.ReplaceAll(raw, "\\", "/"), nil
	}
	parsed, parseErr := url.Parse(raw)
	if parseErr != nil {
		return "", "", parseErr
	}
	// 使用 EscapedPath 保留编码段，与 uri-js 的 parse 结果一致。
	return parsed.Scheme, parsed.EscapedPath(), nil
}

// GetCleanURIPath 返回去掉首尾斜杠的 URI 路径。
func GetCleanURIPath(uri string) string {
	_, p, err := parseURI(uri)
	if err != nil {
		return ""
	}
	clean := strings.TrimPrefix(p, "/")
	clean = strings.TrimSuffix(clean, "/")
	return clean
}

// URIInDirResult 是 URI 在候选目录中的定位结果。
type URIInDirResult struct {
	URI                    string
	RelativePathOrBasename string
	FoundInDir             *string
}

// FindURIInDirs 在候选目录中找包含 uri 的目录，返回相对路径；找不到时返回文件名。
func FindURIInDirs(uri string, dirURICandidates []string) (URIInDirResult, error) {
	uriScheme, _, err := parseURI(uri)
	if err != nil || uriScheme == "" {
		return URIInDirResult{}, fmt.Errorf("Invalid uri: %s", uri)
	}
	uriPathParts := strings.Split(GetCleanURIPath(uri), "/")

	for _, dir := range dirURICandidates {
		dirScheme, _, dirErr := parseURI(dir)
		if dirErr != nil || dirScheme == "" {
			return URIInDirResult{}, fmt.Errorf("Invalid uri: %s", dir)
		}
		if uriScheme != dirScheme {
			continue
		}
		// 不能直接用前缀比较：file:///folder/file 不在 file:///fold 里。
		dirPathParts := strings.Split(GetCleanURIPath(dir), "/")
		if len(uriPathParts) < len(dirPathParts) {
			continue
		}
		allMatch := true
		for i := 0; i < len(dirPathParts); i++ {
			if dirPathParts[i] != uriPathParts[i] {
				allMatch = false
				break
			}
		}
		if allMatch {
			relativeParts := uriPathParts[len(dirPathParts):]
			for i, part := range relativeParts {
				relativeParts[i] = decodeURIComponent(part)
			}
			foundDir := dir
			return URIInDirResult{
				URI:                    uri,
				RelativePathOrBasename: strings.Join(relativeParts, "/"),
				FoundInDir:             &foundDir,
			}, nil
		}
	}
	return URIInDirResult{
		URI:                    uri,
		RelativePathOrBasename: GetURIPathBasename(uri),
		FoundInDir:             nil,
	}, nil
}

// GetURIPathBasename 返回 URI 最后一段并解码。
func GetURIPathBasename(uri string) string {
	clean := GetCleanURIPath(uri)
	parts := strings.Split(clean, "/")
	basename := ""
	if len(parts) > 0 {
		basename = parts[len(parts)-1]
	}
	return decodeURIComponent(basename)
}

// GetFileExtensionFromBasename 返回文件名最后一段扩展名（小写）。
func GetFileExtensionFromBasename(basename string) string {
	parts := strings.Split(basename, ".")
	if len(parts) < 2 {
		return ""
	}
	return strings.ToLower(parts[len(parts)-1])
}

// IsURIWithinDirs 判断 uri 是否等于或位于某个候选目录下；容忍无 scheme 的相对 URI。
func IsURIWithinDirs(uri string, dirURICandidates []string) bool {
	result, err := FindURIInDirs(uri, dirURICandidates)
	if err == nil {
		return result.FoundInDir != nil
	}
	normalize := func(value string) string {
		slashed := strings.ReplaceAll(value, "\\", "/")
		if runtime.GOOS == "windows" {
			return strings.ToLower(slashed)
		}
		return slashed
	}
	target := normalize(uri)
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

// GetURIFileExtension 返回 URI 指向文件的扩展名。
func GetURIFileExtension(uri string) string {
	return GetFileExtensionFromBasename(GetURIPathBasename(uri))
}

// GetLastNURIRelativePathParts 返回 URI 相对候选目录路径的最后 n 段。
func GetLastNURIRelativePathParts(dirURICandidates []string, uri string, n int) string {
	result, err := FindURIInDirs(uri, dirURICandidates)
	if err != nil {
		return ""
	}
	return GetLastNPathParts(result.RelativePathOrBasename, n)
}

// resolveURI 将相对路径按 base 解析（对应 uri-js 的 URI.resolve）。
func resolveURI(baseURI, relative string) string {
	if relative == "" {
		return baseURI
	}
	if !strings.Contains(baseURI, "://") {
		// 无 scheme 的相对/绝对路径：按目录拼路径，带尾斜杠的引用保留目录形态。
		baseDir := ""
		if idx := strings.LastIndexByte(baseURI, '/'); idx >= 0 {
			baseDir = baseURI[:idx+1]
		}
		if strings.HasPrefix(relative, "/") {
			baseDir = ""
		}
		joined := path.Clean(baseDir + relative)
		if joined == "." {
			joined = ""
		}
		if strings.HasSuffix(relative, "/") && !strings.HasSuffix(joined, "/") {
			joined += "/"
		}
		if strings.HasPrefix(baseURI, "/") && !strings.HasPrefix(joined, "/") {
			joined = "/" + joined
		}
		return joined
	}
	base, err := url.Parse(baseURI)
	if err != nil {
		return baseURI + relative
	}
	joined := base.Path + relative
	if strings.HasPrefix(relative, "/") {
		joined = relative
	}
	cleaned := path.Clean(joined)
	if !strings.HasPrefix(cleaned, "/") {
		cleaned = "/" + cleaned
	}
	if strings.HasSuffix(relative, "/") && !strings.HasSuffix(cleaned, "/") {
		cleaned += "/"
	}
	return base.Scheme + "://" + base.Host + cleaned
}

// JoinPathsToURI 把路径段编码后拼到 base URI 下。
func JoinPathsToURI(uri string, pathSegments ...string) string {
	baseURI := uri
	if !strings.HasSuffix(baseURI, "/") {
		baseURI += "/"
	}
	segments := make([]string, len(pathSegments))
	for i, segment := range pathSegments {
		segments[i] = PathToURIPathSegment(segment)
	}
	return resolveURI(baseURI, strings.Join(segments, "/"))
}

// JoinEncodedURIPathSegmentToURI 把已编码的段拼到 base URI 下。
func JoinEncodedURIPathSegmentToURI(uri, pathSegment string) string {
	baseURI := uri
	if !strings.HasSuffix(baseURI, "/") {
		baseURI += "/"
	}
	return resolveURI(baseURI, pathSegment)
}

// UniqueURIPath 是带最短唯一相对路径的 URI。
type UniqueURIPath struct {
	URI        string
	UniquePath string
}

// GetShortestUniqueRelativeURIPaths 为每个 URI 找最短且唯一的后缀路径。
func GetShortestUniqueRelativeURIPaths(uris []string, dirURICandidates []string) []UniqueURIPath {
	suffixCounts := make(map[string]int)
	type segmentsInfo struct {
		uri      string
		suffixes []string
		relative string
	}
	infos := make([]segmentsInfo, 0, len(uris))
	for _, uri := range uris {
		result, err := FindURIInDirs(uri, dirURICandidates)
		relative := uri
		if err == nil {
			relative = result.RelativePathOrBasename
		}
		segments := strings.Split(relative, "/")
		suffixes := make([]string, 0, len(segments))
		for i := len(segments) - 1; i >= 0; i-- {
			suffix := strings.Join(segments[i:], "/")
			suffixes = append(suffixes, suffix)
			suffixCounts[suffix]++
		}
		infos = append(infos, segmentsInfo{uri: uri, suffixes: suffixes, relative: relative})
	}
	out := make([]UniqueURIPath, 0, len(infos))
	for _, info := range infos {
		unique := info.relative
		for _, suffix := range info.suffixes {
			if suffixCounts[suffix] == 1 {
				unique = suffix
				break
			}
		}
		out = append(out, UniqueURIPath{URI: info.uri, UniquePath: unique})
	}
	return out
}

var pathPartsSplitRe = regexp.MustCompile(`[\\/]`)

// GetLastNPathParts 返回文件路径最后 n 段，用 "/" 连接。
func GetLastNPathParts(filepath string, n int) string {
	if n <= 0 {
		return ""
	}
	parts := pathPartsSplitRe.Split(filepath, -1)
	if len(parts) > n {
		parts = parts[len(parts)-n:]
	}
	return strings.Join(parts, "/")
}

// URIDescription 是 URI 的描述信息。
type URIDescription struct {
	URI                    string
	RelativePathOrBasename string
	FoundInDir             *string
	Last2Parts             string
	BaseName               string
	Extension              string
}

// GetURIDescription 返回用于展示与日志的 URI 描述。
func GetURIDescription(uri string, dirURICandidates []string) URIDescription {
	result, err := FindURIInDirs(uri, dirURICandidates)
	if err != nil {
		result = URIInDirResult{URI: uri, RelativePathOrBasename: GetURIPathBasename(uri)}
	}
	baseName := GetURIPathBasename(uri)
	extension := GetFileExtensionFromBasename(baseName)
	last2 := GetLastNPathParts(result.RelativePathOrBasename, 2)
	return URIDescription{
		URI:                    uri,
		RelativePathOrBasename: result.RelativePathOrBasename,
		FoundInDir:             result.FoundInDir,
		Last2Parts:             last2,
		BaseName:               baseName,
		Extension:              extension,
	}
}
