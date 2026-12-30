// 文件说明：实现回合附件的校验、落盘存储、元数据索引与查询。
package hub

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// 附件大小与类型限制常量。
const (
	// 单个附件最大 5MB。
	MaxAttachmentBytes = 5 * 1024 * 1024
	// 单次请求附件总大小最大 20MB。
	MaxRequestAttachmentBytes = 20 * 1024 * 1024
)

// 允许上传的 MIME 类型到文件扩展名的映射。
var allowedAttachmentMimes = map[string]string{
	"image/png":       "png",
	"image/jpeg":      "jpg",
	"image/gif":       "gif",
	"image/webp":      "webp",
	"text/plain":      "txt",
	"application/pdf": "pdf",
}

// TurnAttachment 是会话轮次中保存的附件描述信息。
type TurnAttachment struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Mime      string `json:"mime"`
	Size      int64  `json:"size"`
	Sha256    string `json:"sha256,omitempty"`
	URL       string `json:"url"`
	CreatedAt int64  `json:"createdAt,omitempty"`
}

// AttachmentRecord 是持久化到附件元数据索引中的记录。
type AttachmentRecord struct {
	ID        string `json:"id"`
	SessionID string `json:"sessionId"`
	Name      string `json:"name"`
	Mime      string `json:"mime"`
	Size      int64  `json:"size"`
	Sha256    string `json:"sha256"`
	// Path 为相对于数据目录的存储路径。
	Path      string `json:"path"`
	CreatedAt int64  `json:"createdAt"`
}

// incomingAttachment 是客户端通过 sendMessage 传来的原始附件。
type incomingAttachment struct {
	name       string
	mime       string
	dataBase64 string
}

// stagedAttachment 是已解码并校验通过、待落盘的附件。
type stagedAttachment struct {
	name   string
	mime   string
	ext    string
	data   []byte
	sha256 string
}

// attachmentMetaPath 返回附件元数据索引文件路径。
func (h *Hub) attachmentMetaPath() string {
	return filepath.Join(h.dataDir, "attachments.json")
}

// attachmentRootDir 返回附件存储根目录 data/attachments。
func (h *Hub) attachmentRootDir() string {
	return filepath.Join(h.dataDir, "attachments")
}

// attachmentStorage 是附件二进制内容的存储适配器，支持本地文件系统与 S3 兼容对象存储。
type attachmentStorage interface {
	// Put 按对象键写入附件内容，内容寻址路径重复写入应保持幂等。
	Put(key string, data []byte) error
	// Open 按对象键读取附件内容，返回可随机读取的读取器、修改时间以及是否存在。
	Open(key string) (io.ReadSeekCloser, time.Time, bool, error)
}

// seekCloser 为仅实现了 io.ReadSeeker 的内存读取器补充无操作 Close。
type seekCloser struct {
	io.ReadSeeker
}

// Close 释放内存读取器（无需额外资源）。
func (seekCloser) Close() error { return nil }

// localAttachmentStorage 将附件保存在数据目录的本地文件系统。
type localAttachmentStorage struct {
	root string
}

// newLocalAttachmentStorage 创建本地附件存储适配器。
func newLocalAttachmentStorage(root string) *localAttachmentStorage {
	return &localAttachmentStorage{root: root}
}

// resolve 将对象键解析为存储根目录内的绝对路径，防止目录穿越。
func (s *localAttachmentStorage) resolve(key string) (string, bool) {
	root := filepath.Clean(s.root)
	full := filepath.Clean(filepath.Join(root, filepath.FromSlash(key)))
	if full != root && !strings.HasPrefix(full, root+string(filepath.Separator)) {
		return "", false
	}
	return full, true
}

// Put 将附件原子写入本地文件，已存在时跳过以避免重复 IO。
func (s *localAttachmentStorage) Put(key string, data []byte) error {
	full, ok := s.resolve(key)
	if !ok {
		return errors.New("invalid attachment key")
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return err
	}
	if _, err := os.Stat(full); err == nil {
		return nil
	}
	tmp := full + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, full); err != nil {
		return err
	}
	return nil
}

// Open 打开本地附件文件，不存在时返回 ok=false。
func (s *localAttachmentStorage) Open(key string) (io.ReadSeekCloser, time.Time, bool, error) {
	full, ok := s.resolve(key)
	if !ok {
		return nil, time.Time{}, false, nil
	}
	f, err := os.Open(full)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, time.Time{}, false, nil
		}
		return nil, time.Time{}, false, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, time.Time{}, false, err
	}
	if info.IsDir() {
		f.Close()
		return nil, time.Time{}, false, nil
	}
	return f, info.ModTime(), true, nil
}

// s3StorageConfig 保存 S3 兼容对象存储的连接参数。
type s3StorageConfig struct {
	Endpoint  string
	Bucket    string
	AccessKey string
	SecretKey string
	Region    string
}

// s3ConfigFromEnv 从 BAREZEN_S3_* 环境变量读取配置；缺少必填项时 ok=false。
func s3ConfigFromEnv() (s3StorageConfig, bool) {
	cfg := s3StorageConfig{
		Endpoint:  strings.TrimRight(strings.TrimSpace(os.Getenv("BAREZEN_S3_ENDPOINT")), "/"),
		Bucket:    strings.TrimSpace(os.Getenv("BAREZEN_S3_BUCKET")),
		AccessKey: strings.TrimSpace(os.Getenv("BAREZEN_S3_KEY")),
		SecretKey: strings.TrimSpace(os.Getenv("BAREZEN_S3_SECRET")),
		Region:    strings.TrimSpace(os.Getenv("BAREZEN_S3_REGION")),
	}
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	if cfg.Endpoint == "" || cfg.Bucket == "" || cfg.AccessKey == "" || cfg.SecretKey == "" {
		return cfg, false
	}
	if _, err := url.Parse(cfg.Endpoint); err != nil {
		return cfg, false
	}
	return cfg, true
}

// newAttachmentStorage 根据环境变量选择 S3 存储，未完整配置时默认使用本地存储。
func newAttachmentStorage(dataDir string) attachmentStorage {
	cfg, ok := s3ConfigFromEnv()
	if ok {
		Logf("hub: attachment storage: s3 endpoint=%s bucket=%s", cfg.Endpoint, cfg.Bucket)
		return newS3AttachmentStorage(cfg, &http.Client{Timeout: 30 * time.Second})
	}
	if strings.TrimSpace(os.Getenv("BAREZEN_S3_ENDPOINT")) != "" ||
		strings.TrimSpace(os.Getenv("BAREZEN_S3_BUCKET")) != "" {
		Logf("hub: incomplete BAREZEN_S3_* configuration, falling back to local attachment storage")
	}
	return newLocalAttachmentStorage(dataDir)
}

// s3AttachmentStorage 通过 path-style HTTP 与 AWS Signature V4 访问 S3 兼容对象存储。
type s3AttachmentStorage struct {
	cfg    s3StorageConfig
	client *http.Client
}

// newS3AttachmentStorage 创建 S3 兼容附件存储适配器。
func newS3AttachmentStorage(cfg s3StorageConfig, client *http.Client) *s3AttachmentStorage {
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &s3AttachmentStorage{cfg: cfg, client: client}
}

// objectURL 拼接 path-style 对象地址，并对桶名和对象键逐段转义。
func (s *s3AttachmentStorage) objectURL(key string) string {
	segments := strings.Split(key, "/")
	for i := range segments {
		segments[i] = url.PathEscape(segments[i])
	}
	return strings.TrimRight(s.cfg.Endpoint, "/") + "/" + url.PathEscape(s.cfg.Bucket) + "/" + strings.Join(segments, "/")
}

// hmacSHA256 计算 HMAC-SHA256。
func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

// sha256Hex 返回数据的 SHA-256 十六进制摘要。
func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// signedRequest 构造带 AWS Signature V4 签名的 HTTP 请求。
func (s *s3AttachmentStorage) signedRequest(method, key string, payload []byte) (*http.Request, error) {
	u, err := url.Parse(s.objectURL(key))
	if err != nil {
		return nil, err
	}
	var body io.Reader
	if method == http.MethodPut {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequest(method, u.String(), body)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	payloadHash := sha256Hex(payload)
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	if method == http.MethodPut {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	// 参与签名的请求头：host、x-amz-content-sha256、x-amz-date 以及可选的 content-type。
	headers := map[string]string{
		"host":                 req.URL.Host,
		"x-amz-content-sha256": payloadHash,
		"x-amz-date":           amzDate,
	}
	if ct := req.Header.Get("Content-Type"); ct != "" {
		headers["content-type"] = ct
	}
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	sort.Strings(names)
	var canonicalHeaders strings.Builder
	for _, name := range names {
		canonicalHeaders.WriteString(name)
		canonicalHeaders.WriteByte(':')
		canonicalHeaders.WriteString(strings.TrimSpace(headers[name]))
		canonicalHeaders.WriteByte('\n')
	}
	signedHeaders := strings.Join(names, ";")
	canonicalURI := req.URL.EscapedPath()
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	canonicalRequest := strings.Join([]string{
		method,
		canonicalURI,
		req.URL.Query().Encode(),
		canonicalHeaders.String(),
		signedHeaders,
		payloadHash,
	}, "\n")
	scope := dateStamp + "/" + s.cfg.Region + "/s3/aws4_request"
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")
	kDate := hmacSHA256([]byte("AWS4"+s.cfg.SecretKey), dateStamp)
	kRegion := hmacSHA256(kDate, s.cfg.Region)
	kService := hmacSHA256(kRegion, "s3")
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))
	req.Header.Set("Authorization", fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		s.cfg.AccessKey, scope, signedHeaders, signature,
	))
	return req, nil
}

// Put 通过 PUT Object 上传附件内容。
func (s *s3AttachmentStorage) Put(key string, data []byte) error {
	req, err := s.signedRequest(http.MethodPut, key, data)
	if err != nil {
		return err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("s3 put %s: %s", key, resp.Status)
	}
	return nil
}

// Open 通过 GET Object 下载附件到内存；单个附件限制为 5MB，放宽读取上限以防异常响应。
func (s *s3AttachmentStorage) Open(key string) (io.ReadSeekCloser, time.Time, bool, error) {
	req, err := s.signedRequest(http.MethodGet, key, nil)
	if err != nil {
		return nil, time.Time{}, false, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, time.Time{}, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, time.Time{}, false, nil
	}
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, time.Time{}, false, fmt.Errorf("s3 get %s: %s", key, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxAttachmentBytes+1))
	if err != nil {
		return nil, time.Time{}, false, err
	}
	if int64(len(data)) > MaxAttachmentBytes {
		return nil, time.Time{}, false, fmt.Errorf("s3 get %s: attachment exceeds size limit", key)
	}
	modTime := time.Time{}
	if lm := resp.Header.Get("Last-Modified"); lm != "" {
		if t, err := http.ParseTime(lm); err == nil {
			modTime = t
		}
	}
	return seekCloser{bytes.NewReader(data)}, modTime, true, nil
}

// normalizeMime 统一 MIME 大小写并去除参数部分（例如 charset）。
func normalizeMime(raw string) string {
	mime := strings.ToLower(strings.TrimSpace(raw))
	if idx := strings.Index(mime, ";"); idx >= 0 {
		mime = strings.TrimSpace(mime[:idx])
	}
	return mime
}

// attachmentExtForMime 根据允许的 MIME 类型返回扩展名。
func attachmentExtForMime(mime string) (string, bool) {
	ext, ok := allowedAttachmentMimes[mime]
	return ext, ok
}

// safePathSegment 过滤会话 ID 中的非法路径字符，防止目录穿越。
func safePathSegment(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	out := b.String()
	if out == "" {
		return "unknown"
	}
	return out
}

// parseIncomingAttachments 解析并校验客户端传入的 attachments 数组。
func parseIncomingAttachments(raw any) ([]incomingAttachment, error) {
	if raw == nil {
		return nil, nil
	}
	list, ok := raw.([]any)
	if !ok {
		return nil, errors.New("attachments must be an array")
	}
	out := make([]incomingAttachment, 0, len(list))
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, errors.New("invalid attachment item")
		}
		name, _ := m["name"].(string)
		mime, _ := m["mime"].(string)
		if mime == "" {
			mime, _ = m["mimeType"].(string)
		}
		data, _ := m["dataBase64"].(string)
		if data == "" {
			data, _ = m["data"].(string)
		}
		out = append(out, incomingAttachment{
			name:       strings.TrimSpace(name),
			mime:       normalizeMime(mime),
			dataBase64: strings.TrimSpace(data),
		})
	}
	return out, nil
}

// stageIncomingAttachments 校验大小与 MIME 并解码 base64 数据。
func stageIncomingAttachments(raw any) ([]stagedAttachment, error) {
	items, err := parseIncomingAttachments(raw)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, nil
	}
	staged := make([]stagedAttachment, 0, len(items))
	var total int64
	for _, item := range items {
		// 校验 MIME 类型是否在白名单中。
		ext, ok := attachmentExtForMime(item.mime)
		if !ok {
			return nil, fmt.Errorf("unsupported attachment mime: %s", item.mime)
		}
		// 校验 base64 数据不能为空。
		if item.dataBase64 == "" {
			return nil, errors.New("attachment data is empty")
		}
		// 预检查 base64 长度，避免解码超大负载。
		approx := int64(base64.StdEncoding.DecodedLen(len(item.dataBase64)))
		if approx > MaxAttachmentBytes {
			return nil, fmt.Errorf("attachment %s exceeds 5MB limit", item.name)
		}
		// 解码 base64 并做精确大小校验。
		data, err := base64.StdEncoding.DecodeString(item.dataBase64)
		if err != nil {
			return nil, fmt.Errorf("invalid base64 data for %s", item.name)
		}
		if len(data) == 0 {
			return nil, errors.New("attachment data is empty")
		}
		if int64(len(data)) > MaxAttachmentBytes {
			return nil, fmt.Errorf("attachment %s exceeds 5MB limit", item.name)
		}
		// 累计单次请求的总大小并校验 20MB 上限。
		total += int64(len(data))
		if total > MaxRequestAttachmentBytes {
			return nil, errors.New("attachments exceed 20MB request limit")
		}
		// 计算内容哈希用于去重和文件命名。
		sum := sha256.Sum256(data)
		name := item.name
		if name == "" {
			name = "attachment." + ext
		}
		staged = append(staged, stagedAttachment{
			name:   name,
			mime:   item.mime,
			ext:    ext,
			data:   data,
			sha256: hex.EncodeToString(sum[:]),
		})
	}
	return staged, nil
}

// loadAttachments 从数据目录加载附件元数据索引。
func (h *Hub) loadAttachments() {
	b, err := os.ReadFile(h.attachmentMetaPath())
	if err != nil {
		return
	}
	var list []*AttachmentRecord
	if err := json.Unmarshal(b, &list); err != nil {
		return
	}
	for _, rec := range list {
		if rec == nil || rec.ID == "" {
			continue
		}
		h.attachments[rec.ID] = rec
	}
}

// saveAttachmentsLocked 持久化附件元数据索引，调用方需持有 h.mu。
func (h *Hub) saveAttachmentsLocked() {
	list := make([]*AttachmentRecord, 0, len(h.attachments))
	for _, rec := range h.attachments {
		list = append(list, rec)
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		Logf("hub: marshal attachments: %v", err)
		return
	}
	if err := os.MkdirAll(filepath.Dir(h.attachmentMetaPath()), 0o755); err != nil {
		Logf("hub: create attachments dir: %v", err)
		return
	}
	tmp := h.attachmentMetaPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		Logf("hub: write attachments index: %v", err)
		return
	}
	if err := os.Rename(tmp, h.attachmentMetaPath()); err != nil {
		Logf("hub: replace attachments index: %v", err)
	}
}

// storeAttachments 将已校验附件写入 attachments/<sessionId>/<sha256>.<ext> 并记录元数据。
func (h *Hub) storeAttachments(sessionID string, staged []stagedAttachment) ([]TurnAttachment, error) {
	if len(staged) == 0 {
		return nil, nil
	}
	safeSession := safePathSegment(sessionID)
	store := h.attachmentStorageOrDefault()
	now := time.Now().UnixMilli()
	out := make([]TurnAttachment, 0, len(staged))
	for _, item := range staged {
		// 文件名采用内容哈希，天然去重且避免路径穿越。
		fileName := item.sha256 + "." + item.ext
		relPath := "attachments/" + safeSession + "/" + fileName
		if err := store.Put(relPath, item.data); err != nil {
			return nil, err
		}
		// 记录元数据；同一内容复用已有记录。
		h.mu.Lock()
		if h.attachments[item.sha256] == nil {
			h.attachments[item.sha256] = &AttachmentRecord{
				ID:        item.sha256,
				SessionID: sessionID,
				Name:      item.name,
				Mime:      item.mime,
				Size:      int64(len(item.data)),
				Sha256:    item.sha256,
				Path:      relPath,
				CreatedAt: now,
			}
		}
		h.mu.Unlock()
		// 生成返回给客户端的附件描述。
		out = append(out, TurnAttachment{
			ID:        item.sha256,
			Name:      item.name,
			Mime:      item.mime,
			Size:      int64(len(item.data)),
			Sha256:    item.sha256,
			URL:       "/api/attachments/" + item.sha256,
			CreatedAt: now,
		})
	}
	// 持久化更新后的元数据索引。
	h.mu.Lock()
	h.saveAttachmentsLocked()
	h.mu.Unlock()
	return out, nil
}

// attachmentStorageOrDefault 返回 Hub 使用的存储适配器；未显式初始化时回退到本地存储。
func (h *Hub) attachmentStorageOrDefault() attachmentStorage {
	if h.attachmentStore != nil {
		return h.attachmentStore
	}
	return newLocalAttachmentStorage(h.dataDir)
}

// OpenAttachment 根据 ID 查询附件元数据并打开存储中的内容，用于下载接口。
func (h *Hub) OpenAttachment(id string) (AttachmentRecord, io.ReadSeekCloser, time.Time, bool) {
	h.mu.Lock()
	rec := h.attachments[id]
	h.mu.Unlock()
	if rec == nil || rec.Path == "" {
		return AttachmentRecord{}, nil, time.Time{}, false
	}
	reader, modTime, ok, err := h.attachmentStorageOrDefault().Open(rec.Path)
	if err != nil {
		Logf("hub: open attachment %s: %v", id, err)
		return AttachmentRecord{}, nil, time.Time{}, false
	}
	if !ok {
		return AttachmentRecord{}, nil, time.Time{}, false
	}
	if modTime.IsZero() && rec.CreatedAt > 0 {
		modTime = time.UnixMilli(rec.CreatedAt)
	}
	return *rec, reader, modTime, true
}
