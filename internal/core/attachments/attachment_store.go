// 内容寻址的附件存储：字节按 sha256 存放在
// <attachments-root>/<sha256 前两位>/<sha256>.<ext>，消息里只携带 AttachmentRef。
// 相同内容去重为一个文件；本模块动态读取 TNT_ATTACHMENTS_DIR / TNT_GLOBAL_DIR
// （解析规则与 util/paths 一致），不在导入时固化 home。
//
// 来源：core/attachments/attachmentStore.ts
package attachments

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
)

// 附件大小上限。
const (
	MaxImageAttachmentBytes = 10 * 1024 * 1024
	MaxFileAttachmentBytes  = 25 * 1024 * 1024
)

// AttachmentPruneIntervalMS 自动清理的最小间隔（24 小时）。
const AttachmentPruneIntervalMS = 24 * 60 * 60 * 1000

// AttachmentTooLargeError 表示附件超过大小上限。
type AttachmentTooLargeError struct {
	Size  int
	Limit int
	Kind  string
}

func (e *AttachmentTooLargeError) Error() string {
	label := "File"
	if e.Kind == "image" {
		label = "Image"
	}
	return fmt.Sprintf(
		"%s attachment is too large: %.1f MB exceeds the %d MB limit.",
		label,
		float64(e.Size)/(1024*1024),
		int(math.Round(float64(e.Limit)/(1024*1024))),
	)
}

var mimeToExt = map[string]string{
	"image/png":                "png",
	"image/jpeg":               "jpg",
	"image/gif":                "gif",
	"image/webp":               "webp",
	"image/bmp":                "bmp",
	"image/svg+xml":            "svg",
	"image/tiff":               "tiff",
	"image/avif":               "avif",
	"image/heic":               "heic",
	"image/heif":               "heif",
	"application/pdf":          "pdf",
	"application/json":         "json",
	"application/zip":          "zip",
	"application/gzip":         "gz",
	"application/octet-stream": "bin",
	"text/plain":               "txt",
	"text/markdown":            "md",
	"text/csv":                 "csv",
	"text/html":                "html",
	"audio/wav":                "wav",
	"audio/x-wav":              "wav",
	"audio/mpeg":               "mp3",
	"audio/ogg":                "ogg",
	"video/mp4":                "mp4",
	"video/webm":               "webm",
}

var sanitizeExtPattern = regexp.MustCompile(`[^a-z0-9]`)

func sanitizeExt(ext string) string {
	if ext == "" {
		return ""
	}
	cleaned := sanitizeExtPattern.ReplaceAllString(strings.ToLower(strings.TrimPrefix(ext, ".")), "")
	if len(cleaned) > 0 && len(cleaned) <= 10 {
		return cleaned
	}
	return ""
}

func extFor(mime, name string) string {
	if fromMime, ok := mimeToExt[strings.ToLower(mime)]; ok {
		return fromMime
	}
	if name != "" {
		if fromName := sanitizeExt(filepath.Ext(name)); fromName != "" {
			return fromName
		}
	}
	// 例如 application/vnd.foo-bar：安全时保留可读子类型尾部。
	subtype := ""
	if slash := strings.Index(mime, "/"); slash >= 0 {
		subtype = mime[slash+1:]
	}
	if plus := strings.Index(subtype, "+"); plus >= 0 {
		subtype = subtype[:plus]
	}
	if cleaned := sanitizeExt(subtype); cleaned != "" {
		return cleaned
	}
	return "bin"
}

func kindForMime(mime string) string {
	if strings.HasPrefix(strings.ToLower(mime), "image/") {
		return "image"
	}
	return "file"
}

func limitFor(kind string) int {
	if kind == "image" {
		return MaxImageAttachmentBytes
	}
	return MaxFileAttachmentBytes
}

func assertWithinLimit(size int, kind string) error {
	limit := limitFor(kind)
	if size > limit {
		return &AttachmentTooLargeError{Size: size, Limit: limit, Kind: kind}
	}
	return nil
}

func resolveGlobalBase() string {
	if globalDir := os.Getenv("TNT_GLOBAL_DIR"); globalDir != "" {
		if filepath.IsAbs(globalDir) {
			return globalDir
		}
		if resolved, err := filepath.Abs(globalDir); err == nil {
			return resolved
		}
		return globalDir
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".tnt")
}

// GetAttachmentsRoot 返回附件根目录（TNT_ATTACHMENTS_DIR 优先）。
func GetAttachmentsRoot() string {
	if override := os.Getenv("TNT_ATTACHMENTS_DIR"); override != "" {
		if filepath.IsAbs(override) {
			return override
		}
		if resolved, err := filepath.Abs(override); err == nil {
			return resolved
		}
		return override
	}
	return filepath.Join(resolveGlobalBase(), "attachments")
}

func shardDir(root, hash string) string {
	return filepath.Join(root, hash[:2])
}

// locateByHash 按哈希前缀在分片目录里找 "<hash>.<ext>" 文件。
func locateByHash(hash string) (string, bool) {
	if !IsAttachmentHash(hash) {
		return "", false
	}
	dir := shardDir(GetAttachmentsRoot(), hash)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	prefix := hash + "."
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, prefix) && !strings.HasSuffix(name, ".tmp") {
			return filepath.Join(dir, name), true
		}
	}
	return "", false
}

func ensurePrivateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(dir, 0o700)
	}
	return nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return strings.Repeat("0", n*2)
	}
	return hex.EncodeToString(buf)
}

// PutAttachmentOptions 是 PutAttachment 的参数。
type PutAttachmentOptions struct {
	Mime string
	Name string
	Kind string
}

// PutAttachment 存入字节并返回附件引用；内容相同则去重。
func PutAttachment(data []byte, opts PutAttachmentOptions) (core.AttachmentRef, error) {
	mime := opts.Mime
	if mime == "" {
		mime = "application/octet-stream"
	}
	kind := opts.Kind
	if kind == "" {
		kind = kindForMime(mime)
	}
	if err := assertWithinLimit(len(data), kind); err != nil {
		return core.AttachmentRef{}, err
	}

	hash := sha256Hex(data)
	root := GetAttachmentsRoot()
	dir := shardDir(root, hash)

	existing, found := locateByHash(hash)
	if found {
		// 去重：相同内容已存在时刷新 mtime，让按时间清理把它当成最近使用。
		now := time.Now()
		_ = os.Chtimes(existing, now, now)
	} else {
		if err := ensurePrivateDir(root); err != nil {
			return core.AttachmentRef{}, err
		}
		if err := ensurePrivateDir(dir); err != nil {
			return core.AttachmentRef{}, err
		}
		ext := extFor(mime, opts.Name)
		finalPath := filepath.Join(dir, hash+"."+ext)
		tmpPath := filepath.Join(dir, "."+hash+"."+randomHex(16)+".tmp")
		writeErr := func() error {
			if err := os.WriteFile(tmpPath, data, 0o600); err != nil {
				return err
			}
			if err := os.Rename(tmpPath, finalPath); err != nil {
				return err
			}
			if runtime.GOOS != "windows" {
				if err := os.Chmod(finalPath, 0o600); err != nil {
					return err
				}
			}
			return nil
		}()
		if writeErr != nil {
			_ = os.Remove(tmpPath)
			// 并发写入者可能已经先落盘了相同内容。
			if _, stillMissing := locateByHash(hash); !stillMissing {
				return core.AttachmentRef{}, writeErr
			}
		}
	}

	ref := core.AttachmentRef{Kind: kind, Ref: hash, Mime: mime, Size: len(data), Name: opts.Name}
	// 成长路径驱动清理：内部按间隔节流；清理失败不影响 put 本身。
	func() {
		defer func() { _ = recover() }()
		_, _ = MaybePruneAttachments(nil)
	}()
	return ref, nil
}

// PutAttachmentDataURL 解析 data URL 并存入附件存储；非 data URL 返回 nil。
func PutAttachmentDataURL(dataURL string, opts *PutAttachmentOptions) *core.AttachmentRef {
	if !strings.HasPrefix(dataURL, "data:") {
		return nil
	}
	comma := strings.Index(dataURL, ",")
	if comma < 0 {
		return nil
	}
	header := dataURL[len("data:"):comma]
	payload := dataURL[comma+1:]
	parts := strings.Split(header, ";")
	mime := "text/plain"
	if len(parts) > 0 && parts[0] != "" {
		mime = parts[0]
	}
	isBase64 := false
	for _, part := range parts {
		if strings.EqualFold(strings.TrimSpace(part), "base64") {
			isBase64 = true
			break
		}
	}
	var data []byte
	if isBase64 {
		decoded, err := base64.StdEncoding.DecodeString(payload)
		if err != nil {
			decoded, err = base64.RawStdEncoding.DecodeString(strings.TrimSpace(payload))
			if err != nil {
				return nil
			}
		}
		data = decoded
	} else {
		decoded, err := url.PathUnescape(payload)
		if err != nil {
			// 非法的百分号转义不是附件。
			return nil
		}
		data = []byte(decoded)
	}
	putOpts := PutAttachmentOptions{Mime: mime}
	if opts != nil {
		putOpts.Name = opts.Name
	}
	ref, err := PutAttachment(data, putOpts)
	if err != nil {
		return nil
	}
	return &ref
}

// registeredWorkspaceRoots：nil 表示宿主未注册任何根目录，此时回退到进程 cwd；
// 宿主注册了（哪怕是空列表）就是权威来源，不能再扩大允许范围。
var registeredWorkspaceRoots []string

// SetAttachmentWorkspaceRoots 由宿主注册允许读取路径引用的工作区根目录集合。
func SetAttachmentWorkspaceRoots(roots []string) {
	if roots == nil {
		registeredWorkspaceRoots = nil
		return
	}
	filtered := make([]string, 0, len(roots))
	for _, root := range roots {
		if root != "" && filepath.IsAbs(root) {
			filtered = append(filtered, root)
		}
	}
	registeredWorkspaceRoots = filtered
}

func realpathOrResolve(target string) string {
	if resolved, err := filepath.EvalSymlinks(target); err == nil {
		if abs, err := filepath.Abs(resolved); err == nil {
			return abs
		}
		return resolved
	}
	if abs, err := filepath.Abs(target); err == nil {
		return abs
	}
	return target
}

func isWithinDir(filePath, dir string) bool {
	realDir := realpathOrResolve(dir)
	return filePath == realDir || strings.HasPrefix(filePath, realDir+string(filepath.Separator))
}

func allowedPathRoots() []string {
	roots := []string{GetAttachmentsRoot()}
	if registeredWorkspaceRoots != nil {
		roots = append(roots, registeredWorkspaceRoots...)
	} else {
		cwd, err := os.Getwd()
		if err == nil {
			// cwd 为根目录（"/"）会放行磁盘上任意文件，那从来不是工作区。
			if resolved, err := filepath.Abs(cwd); err == nil {
				if filepath.VolumeName(resolved)+string(filepath.Separator) != resolved {
					roots = append(roots, cwd)
				}
			}
		}
	}
	return roots
}

// validatedRefPath 校验 ref 的 path 后才能读取：绝对路径、无 NUL、是普通文件且
// 不超过大小上限，按 realpath 判断；带哈希时必须内容匹配哈希，无哈希时必须在
// 附件存储或工作区根目录内。
func validatedRefPath(ref core.AttachmentRef) (string, bool) {
	candidate := ref.Path
	if candidate == "" || strings.ContainsRune(candidate, '\x00') || !filepath.IsAbs(candidate) {
		return "", false
	}
	resolved, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", false
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return "", false
	}
	stat, err := os.Stat(resolved)
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > int64(limitFor(ref.Kind)) {
		return "", false
	}
	if ref.Ref != "" && IsAttachmentHash(ref.Ref) {
		data, err := os.ReadFile(resolved)
		if err != nil {
			return "", false
		}
		if sha256Hex(data) != ref.Ref {
			return "", false
		}
		return resolved, true
	}
	for _, root := range allowedPathRoots() {
		if isWithinDir(resolved, root) {
			return resolved, true
		}
	}
	return "", false
}

// AttachmentFilePath 返回引用对应的已存在文件路径。
func AttachmentFilePath(ref core.AttachmentRef) (string, bool) {
	if ref.Ref != "" {
		if located, ok := locateByHash(ref.Ref); ok {
			return located, true
		}
	}
	return validatedRefPath(ref)
}

// ReadAttachment 读取附件字节；缺失或超限返回 nil，不抛错。
func ReadAttachment(ref core.AttachmentRef) []byte {
	candidates := make([]string, 0, 2)
	if ref.Ref != "" {
		if located, ok := locateByHash(ref.Ref); ok {
			candidates = append(candidates, located)
		}
	}
	if validated, ok := validatedRefPath(ref); ok {
		duplicate := false
		for _, candidate := range candidates {
			if candidate == validated {
				duplicate = true
				break
			}
		}
		if !duplicate {
			candidates = append(candidates, validated)
		}
	}
	limit := int64(limitFor(ref.Kind))
	for _, candidate := range candidates {
		// 先看大小再读：为判断是否超限把多 GB 文件读进内存是 OOM 风险。
		stat, err := os.Stat(candidate)
		if err != nil || !stat.Mode().IsRegular() || stat.Size() > limit {
			continue
		}
		data, err := os.ReadFile(candidate)
		if err != nil {
			continue
		}
		if int64(len(data)) <= limit {
			return data
		}
	}
	return nil
}

// AttachmentRefForPath 就地为磁盘文件建立引用（不复制）。这是可信创建入口，
// 引用同时携带内容哈希，之后按路径读取时必须提供匹配字节。
func AttachmentRefForPath(filePath string) (core.AttachmentRef, error) {
	absPath, err := filepath.Abs(filePath)
	if err != nil {
		absPath = filePath
	}
	stat, err := os.Stat(absPath)
	if err != nil {
		return core.AttachmentRef{}, err
	}
	if !stat.Mode().IsRegular() {
		return core.AttachmentRef{}, fmt.Errorf("Attachment path is not a file: %s", absPath)
	}
	name := filepath.Base(absPath)
	mime := MimeForExtension(filepath.Ext(name))
	kind := kindForMime(mime)
	if err := assertWithinLimit(int(stat.Size()), kind); err != nil {
		return core.AttachmentRef{}, err
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return core.AttachmentRef{}, err
	}
	return core.AttachmentRef{
		Kind: kind,
		Ref:  sha256Hex(data),
		Path: absPath,
		Mime: mime,
		Size: int(stat.Size()),
		Name: name,
	}, nil
}

// PruneOptions 是 PruneAttachments 的参数。
type PruneOptions struct {
	MaxAgeDays int
	Referenced map[string]struct{}
	Now        time.Time
}

// PruneResult 是清理结果。
type PruneResult struct {
	Removed    int
	BytesFreed int64
}

var shardNamePattern = regexp.MustCompile(`^[a-f0-9]{2}$`)

// PruneAttachments 删除过期且未被引用的附件，并清理空分片目录。
func PruneAttachments(opts *PruneOptions) PruneResult {
	maxAgeDays := 90
	var referenced map[string]struct{}
	now := time.Now()
	if opts != nil {
		if opts.MaxAgeDays != 0 {
			maxAgeDays = opts.MaxAgeDays
		}
		referenced = opts.Referenced
		if !opts.Now.IsZero() {
			now = opts.Now
		}
	}
	cutoff := now.Add(-time.Duration(maxAgeDays) * 24 * time.Hour)
	root := GetAttachmentsRoot()

	result := PruneResult{}
	shards, err := os.ReadDir(root)
	if err != nil {
		return result
	}
	for _, shard := range shards {
		if !shardNamePattern.MatchString(shard.Name()) {
			continue
		}
		dir := filepath.Join(root, shard.Name())
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			filePath := filepath.Join(dir, name)
			isTmp := strings.HasSuffix(name, ".tmp")
			hash := strings.TrimPrefix(strings.SplitN(name, ".", 2)[0], ".")
			if !isTmp && !IsAttachmentHash(hash) {
				continue
			}
			if !isTmp {
				if _, ok := referenced[hash]; ok {
					continue
				}
			}
			stat, err := os.Stat(filePath)
			if err != nil {
				continue
			}
			if !stat.Mode().IsRegular() || stat.ModTime().After(cutoff) {
				continue
			}
			if err := os.Remove(filePath); err == nil {
				result.Removed++
				result.BytesFreed += stat.Size()
			}
		}
		if remaining, err := os.ReadDir(dir); err == nil && len(remaining) == 0 {
			_ = os.Remove(dir)
		}
	}
	return result
}

func sessionsDirForPrune() string {
	return filepath.Join(resolveGlobalBase(), "sessions")
}

// AttachmentReferenceScan 是会话引用扫描结果。
type AttachmentReferenceScan struct {
	Referenced map[string]struct{}
	// Skipped 是无法扫描的会话文件/目录；它们的引用未知。
	Skipped []string
}

var hashTokenPattern = regexp.MustCompile(`[a-f0-9]{64}`)

// referencedAttachmentHashes 扫描已存会话文件中的 64 位十六进制哈希；
// 分块读取并保留 63 字节尾串，跨块边界的哈希同样能找到；CLI 会话目录递归
// 深度上限 4，并用 realpath 防止符号链接环。
func referencedAttachmentHashes() *AttachmentReferenceScan {
	dir := sessionsDirForPrune()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil // 无法知道引用了什么，不能盲目清理。
	}
	referenced := map[string]struct{}{}
	skipped := []string{}
	scanFile := func(filePath string) {
		file, err := os.Open(filePath)
		if err != nil {
			skipped = append(skipped, filePath)
			return
		}
		defer file.Close()
		buffer := make([]byte, 1024*1024)
		var carry []byte
		for {
			read, readErr := file.Read(buffer)
			if read > 0 {
				chunk := make([]byte, 0, len(carry)+read)
				chunk = append(chunk, carry...)
				chunk = append(chunk, buffer[:read]...)
				for _, match := range hashTokenPattern.FindAll(chunk, -1) {
					referenced[string(match)] = struct{}{}
				}
				if len(chunk) > 63 {
					carry = append(carry[:0], chunk[len(chunk)-63:]...)
				} else {
					carry = append(carry[:0], chunk...)
				}
			}
			if readErr != nil {
				if readErr.Error() != "EOF" {
					skipped = append(skipped, filePath)
				}
				break
			}
		}
	}
	visitedDirs := map[string]bool{}
	var scanEntry func(fullPath string, depth int)
	scanEntry = func(fullPath string, depth int) {
		stat, err := os.Stat(fullPath)
		if err != nil {
			skipped = append(skipped, fullPath)
			return
		}
		if stat.Mode().IsRegular() {
			scanFile(fullPath)
			return
		}
		if !stat.IsDir() || depth > 4 {
			skipped = append(skipped, fullPath)
			return
		}
		real := realpathOrResolve(fullPath)
		if visitedDirs[real] {
			return // 符号链接环：已经通过另一个名字扫描过。
		}
		visitedDirs[real] = true
		children, err := os.ReadDir(fullPath)
		if err != nil {
			skipped = append(skipped, fullPath)
			return
		}
		for _, child := range children {
			scanEntry(filepath.Join(fullPath, child.Name()), depth+1)
		}
	}
	for _, entry := range entries {
		scanEntry(filepath.Join(dir, entry.Name()), 0)
	}
	return &AttachmentReferenceScan{Referenced: referenced, Skipped: skipped}
}

// MaybePruneOptions 是 MaybePruneAttachments 的参数。
type MaybePruneOptions struct {
	Now        time.Time
	IntervalMs int64
	MaxAgeDays int
}

// MaybePruneResult 是自动清理结果。
type MaybePruneResult struct {
	Ran             bool
	Removed         int
	BytesFreed      int64
	SkippedSessions []string
}

var pruneStateFileName = ".prune-state.json"

// MaybePruneAttachments 按间隔节流自动清理；会话引用扫描不完整时不清理，
// 把跳过的路径写回状态文件并输出警告。
func MaybePruneAttachments(opts *MaybePruneOptions) (MaybePruneResult, error) {
	now := time.Now()
	intervalMs := int64(AttachmentPruneIntervalMS)
	maxAgeDays := 0
	if opts != nil {
		if !opts.Now.IsZero() {
			now = opts.Now
		}
		if opts.IntervalMs != 0 {
			intervalMs = opts.IntervalMs
		}
		maxAgeDays = opts.MaxAgeDays
	}
	root := GetAttachmentsRoot()
	statePath := filepath.Join(root, pruneStateFileName)
	if raw, err := os.ReadFile(statePath); err == nil {
		var state struct {
			LastRunAt int64 `json:"lastRunAt"`
		}
		if json.Unmarshal(raw, &state) == nil && state.LastRunAt > 0 {
			if now.UnixMilli()-state.LastRunAt < intervalMs {
				return MaybePruneResult{SkippedSessions: []string{}}, nil
			}
		}
	}
	scan := referencedAttachmentHashes()
	if scan == nil {
		return MaybePruneResult{SkippedSessions: []string{}}, nil
	}
	if len(scan.Skipped) > 0 {
		fmt.Fprintf(os.Stderr,
			"[attachments] prune skipped: %d session file(s) could not be scanned for attachment references, so nothing was pruned: %s\n",
			len(scan.Skipped), strings.Join(scan.Skipped, ", "))
	}
	result := PruneResult{}
	ran := false
	if len(scan.Skipped) == 0 {
		pruneOpts := &PruneOptions{Referenced: scan.Referenced, Now: now}
		if maxAgeDays != 0 {
			pruneOpts.MaxAgeDays = maxAgeDays
		}
		result = PruneAttachments(pruneOpts)
		ran = true
	}
	if err := ensurePrivateDir(root); err == nil {
		state := map[string]any{
			"lastRunAt":       now.UnixMilli(),
			"removed":         result.Removed,
			"bytesFreed":      result.BytesFreed,
			"skippedSessions": scan.Skipped,
		}
		if data, err := json.Marshal(state); err == nil {
			// 状态写失败只意味着下次 put 更早重试。
			_ = os.WriteFile(statePath, data, 0o600)
		}
	}
	return MaybePruneResult{
		Ran:             ran,
		Removed:         result.Removed,
		BytesFreed:      result.BytesFreed,
		SkippedSessions: scan.Skipped,
	}, nil
}

// RegisterAttachmentStoreBackend 把本存储接入 materialize 的纯逻辑。
func RegisterAttachmentStoreBackend() {
	SetAttachmentStoreBackend(attachmentStoreBackendImpl{})
}

type attachmentStoreBackendImpl struct{}

func (attachmentStoreBackendImpl) FilePathIfExists(ref core.AttachmentRef) *string {
	filePath, ok := AttachmentFilePath(ref)
	if !ok {
		return nil
	}
	if _, err := os.Stat(filePath); err != nil {
		return nil
	}
	return &filePath
}

func (attachmentStoreBackendImpl) ReadAsDataURL(ref core.AttachmentRef) *string {
	data := ReadAttachment(ref)
	if data == nil {
		return nil
	}
	filePath, _ := AttachmentFilePath(ref)
	mime := ref.Mime
	if mime == "" {
		if filePath != "" {
			mime = MimeForExtension(filepath.Ext(filePath))
		} else {
			mime = "application/octet-stream"
		}
	}
	dataURL := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
	return &dataURL
}

func (attachmentStoreBackendImpl) PutDataURL(dataURL string) *core.AttachmentRef {
	return PutAttachmentDataURL(dataURL, nil)
}

func init() {
	RegisterAttachmentStoreBackend()
}
