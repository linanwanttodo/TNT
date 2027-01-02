// 统一设置服务：带信任门的分层发现、逐字段校验、统一合并、保留未知 key 的
// 原子写入、字段级 diff 监听与模型密钥解析。
//
// 来源：core/settings/service.ts
package settings

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// SettingsLoadError 是加载某一层文件时的错误。
type SettingsLoadError struct {
	Path    string `json:"path"`
	Key     string `json:"key"`
	Message string `json:"message"`
}

// SettingsLoadedLayer 是存在且解析成功的一层。
type SettingsLoadedLayer struct {
	Descriptor SettingsLayerDescriptor `json:"descriptor"`
	Settings   map[string]any          `json:"settings"`
}

// SettingsLayerInfo 是层描述符加上是否存在。
type SettingsLayerInfo struct {
	SettingsLayerDescriptor
	Exists bool `json:"exists"`
}

// SettingsLoadResult 是一次加载的全部结果。
type SettingsLoadResult struct {
	Settings   map[string]any                `json:"settings"`
	Errors     []SettingsLoadError           `json:"errors"`
	Layers     []SettingsLoadedLayer         `json:"layers"`
	Sources    map[string]SettingsSourceInfo `json:"sources"`
	LayerInfos []SettingsLayerInfo           `json:"layerInfos"`
}

// SettingsWriteLayer 是可写层名。
type SettingsWriteLayer = SettingsWriteLayerName

// SettingsServiceOptions 是服务构造参数。
type SettingsServiceOptions struct {
	HomeDir          string
	GlobalDir        string
	Cwd              string
	SecretStore      SecretStorePort
	IsProjectTrusted func(cwd string) bool
}

var jsonPositionPattern = regexp.MustCompile(`at position (\d+)(?: \(line (\d+) column (\d+)\))?`)

// SafeJsonErrorMessage 把 JSON 解析失败缩减为只含位置的信息，绝不回显文件内容。
func SafeJsonErrorMessage(err error) string {
	raw := ""
	if err != nil {
		raw = err.Error()
	}
	match := jsonPositionPattern.FindStringSubmatch(raw)
	if match != nil {
		pos, line, column := match[1], match[2], match[3]
		if line != "" {
			return i18n.T("settingsCore.invalidJsonPosLine", map[string]any{"pos": pos, "line": line, "column": column})
		}
		return i18n.T("settingsCore.invalidJsonPos", map[string]any{"pos": pos})
	}
	return i18n.T("settingsCore.invalidJson", nil)
}

// ReadSettingsFileSafe 读取 settings JSON；缺失或格式错误返回 nil。
func ReadSettingsFileSafe(filePath string) map[string]any {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil
	}
	var parsed any
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil
	}
	record, ok := asRecord(parsed)
	if !ok {
		return nil
	}
	return record
}

func setDotPath(target map[string]any, key string, value any) error {
	parts, err := AssertSafeSettingsKey(key)
	if err != nil {
		return err
	}
	cursor := target
	for _, part := range parts[:len(parts)-1] {
		next, ok := asRecord(cursor[part])
		if !ok {
			next = map[string]any{}
			cursor[part] = next
		}
		cursor = next
	}
	last := parts[len(parts)-1]
	if value == nil {
		delete(cursor, last)
	} else {
		cursor[last] = value
	}
	return nil
}

// WriteSettingsFileOptions 是写入选项。
type WriteSettingsFileOptions struct {
	Mode *os.FileMode
}

// WriteSettingsFileValue 读改写 settings 文件中的一个值（dot path），保留未知 key；nil 表示删除。
func WriteSettingsFileValue(filePath, key string, value any, opts *WriteSettingsFileOptions) error {
	return WriteSettingsFileValues(filePath, map[string]any{key: value}, opts)
}

// WriteSettingsFileValues 在一次文件锁内应用多个 patch。
func WriteSettingsFileValues(filePath string, patch map[string]any, opts *WriteSettingsFileOptions) error {
	_, err := util.WithFileLockSync(filePath+".settings.lock", func() (struct{}, error) {
		return struct{}{}, writeSettingsFileValuesLocked(filePath, patch, opts)
	}, nil)
	return err
}

func writeSettingsFileValuesLocked(filePath string, patch map[string]any, opts *WriteSettingsFileOptions) error {
	for key, value := range patch {
		if _, err := AssertSafeSettingsKey(key); err != nil {
			return err
		}
		if err := AssertSafeSettingsValue(key, value, nil); err != nil {
			return err
		}
	}
	current := map[string]any{}
	if _, err := os.Stat(filePath); err == nil {
		parsed := ReadSettingsFileSafe(filePath)
		if parsed == nil {
			return fmt.Errorf("%s", i18n.T("settingsCore.refuseMalformed", map[string]any{"path": filePath}))
		}
		current = parsed
	}
	for key, value := range patch {
		if err := setDotPath(current, key, value); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		return err
	}
	payload, err := json.MarshalIndent(current, "", "  ")
	if err != nil {
		return err
	}
	if err := util.WriteFileAtomically(filePath, string(payload)+"\n"); err != nil {
		return err
	}
	if opts != nil && opts.Mode != nil {
		// 拒绝 chmod 的文件系统不能因此让写入失败。
		_ = os.Chmod(filePath, *opts.Mode)
	}
	settingsRevision.Add(1)
	return nil
}

var settingsRevision atomic.Uint64

// Revision 返回本进程内设置写入次数，渲染层据此缓存派生值（如主题）。
func Revision() uint64 { return settingsRevision.Load() }

// ModelSecretName 返回模型级密钥名：每个模型独立，不按 provider 共享。
func ModelSecretName(modelName string) string {
	return "model:" + encodeURIComponentString(modelName)
}

func encodeURIComponentString(value string) string {
	return strings.ReplaceAll(url.QueryEscape(value), "+", "%20")
}

// AddModelInput 是 GUI 添加模型的请求。
type AddModelInput struct {
	Name          string
	Provider      string
	Model         string
	APIBase       string
	ContextLength *int
	Roles         []string
}

// MODEL_ROLE_VALUES 是合法模型角色。
var MODEL_ROLE_VALUES = []string{
	"chat", "autocomplete", "embed", "rerank", "edit", "apply",
	"summarize", "title", "classify", "subagent", "advisor", "search",
	"commitMessage",
}

func cleanModelField(field string, value any, max int) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("%s", i18n.T("settingsCore.modelRequired", map[string]any{"field": field}))
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "", fmt.Errorf("%s", i18n.T("settingsCore.modelRequired", map[string]any{"field": field}))
	}
	if len(trimmed) > max {
		return "", fmt.Errorf("%s", i18n.T("settingsCore.modelTooLong", map[string]any{"field": field, "max": max}))
	}
	for _, r := range trimmed {
		if (r >= 0 && r <= 0x1f) || r == 0x7f {
			return "", fmt.Errorf("%s", i18n.T("settingsCore.modelControlChars", map[string]any{"field": field}))
		}
	}
	return trimmed, nil
}

func cleanOptionalModelField(field string, value any, max int) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("%s", i18n.T("settingsCore.modelRequired", map[string]any{"field": field}))
	}
	if strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("%s", i18n.T("settingsCore.modelRequired", map[string]any{"field": field}))
	}
	return cleanModelField(field, text, max)
}

// NormalizeAddModelInput 校验并归一化添加模型请求。
func NormalizeAddModelInput(input AddModelInput) (map[string]any, error) {
	name, err := cleanModelField("name", input.Name, 200)
	if err != nil {
		return nil, err
	}
	provider, err := cleanModelField("provider", input.Provider, 100)
	if err != nil {
		return nil, err
	}
	modelName, err := cleanModelField("model", input.Model, 200)
	if err != nil {
		return nil, err
	}
	entry := map[string]any{
		"name":     name,
		"provider": provider,
		"model":    modelName,
	}
	if strings.TrimSpace(input.APIBase) != "" {
		apiBase, err := cleanOptionalModelField("apiBase", input.APIBase, 500)
		if err != nil {
			return nil, err
		}
		parsed, parseErr := url.Parse(apiBase)
		if parseErr != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
			return nil, fmt.Errorf("%s", i18n.T("settingsCore.apiBaseInvalid", nil))
		}
		entry["apiBase"] = apiBase
	}
	if input.ContextLength != nil {
		length := *input.ContextLength
		if length <= 0 || length > 100_000_000 {
			return nil, fmt.Errorf("%s", i18n.T("settingsCore.contextLengthInvalid", nil))
		}
		entry["contextLength"] = length
	}
	if input.Roles != nil {
		roles := []any{}
		seen := map[string]struct{}{}
		for _, role := range input.Roles {
			valid := false
			for _, allowed := range MODEL_ROLE_VALUES {
				if allowed == role {
					valid = true
					break
				}
			}
			if !valid {
				return nil, fmt.Errorf("%s", i18n.T("settingsCore.unknownRole", map[string]any{"role": role}))
			}
			if _, exists := seen[role]; !exists {
				seen[role] = struct{}{}
				roles = append(roles, role)
			}
		}
		if len(roles) > 0 {
			entry["roles"] = roles
		}
	}
	return entry, nil
}

// SettingsService 是统一设置服务。
type SettingsService struct {
	homeDir     string
	globalDir   string
	cwd         string
	secretStore SecretStorePort
	trustCheck  func(cwd string) bool
	cached      map[string]any
	mu          sync.Mutex
}

// NewSettingsService 创建服务；未指定的 home/cwd 用当前用户主目录与进程 cwd。
func NewSettingsService(opts SettingsServiceOptions) *SettingsService {
	homeDir := opts.HomeDir
	if homeDir == "" {
		homeDir, _ = os.UserHomeDir()
	}
	cwd := opts.Cwd
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	service := &SettingsService{
		homeDir:     homeDir,
		globalDir:   opts.GlobalDir,
		cwd:         cwd,
		secretStore: opts.SecretStore,
	}
	if opts.IsProjectTrusted != nil {
		service.trustCheck = opts.IsProjectTrusted
	} else {
		globalDir := opts.GlobalDir
		service.trustCheck = func(cwd string) bool { return IsProjectTrusted(cwd, globalDir) }
	}
	return service
}

// Layers 返回全部六层，优先级从低到高。
func (s *SettingsService) Layers() []SettingsLayerDescriptor {
	return SettingsLayerDescriptors(SettingsLayerDescriptorsOptions{
		HomeDir:   s.homeDir,
		GlobalDir: s.globalDir,
		Cwd:       s.cwd,
		Sep:       string(filepath.Separator),
	})
}

// EffectiveLayers 返回当前生效的层：未信任项目只有 user 层。
func (s *SettingsService) EffectiveLayers() []SettingsLayerDescriptor {
	all := s.Layers()
	if s.trustCheck(s.cwd) {
		return all
	}
	out := make([]SettingsLayerDescriptor, 0, len(all))
	for _, layer := range all {
		if layer.Scope == ScopeUser {
			out = append(out, layer)
		}
	}
	return out
}

// Load 读取并合并所有生效层。
func (s *SettingsService) Load() SettingsLoadResult {
	errors := []SettingsLoadError{}
	layers := []SettingsLoadedLayer{}

	for _, descriptor := range s.EffectiveLayers() {
		data, err := os.ReadFile(descriptor.Path)
		if err != nil {
			continue
		}
		var raw any
		if err := json.Unmarshal(data, &raw); err != nil {
			errors = append(errors, SettingsLoadError{
				Path:    descriptor.Path,
				Key:     "",
				Message: SafeJsonErrorMessage(err),
			})
			continue
		}
		normalized := NormalizeSettingsLayer(raw)
		validated, validationErrors := ValidateSettingsLayer(normalized, descriptor.Scope)
		for _, validationError := range validationErrors {
			errors = append(errors, SettingsLoadError{
				Path:    descriptor.Path,
				Key:     validationError.Key,
				Message: validationError.Message,
			})
		}
		layers = append(layers, SettingsLoadedLayer{Descriptor: descriptor, Settings: validated})
	}

	mergeInput := make([]SettingsLayer, 0, len(layers))
	for _, layer := range layers {
		mergeInput = append(mergeInput, SettingsLayer{Kind: layer.Descriptor.Kind, Settings: layer.Settings})
	}
	merged := MergeSettingsLayers(mergeInput)
	if context, ok := asRecord(merged["context"]); ok {
		SetGlobalContextWindow(context["contextWindow"])
	} else {
		SetGlobalContextWindow(nil)
	}
	s.mu.Lock()
	s.cached = merged
	s.mu.Unlock()

	sources := ComputeSettingsSources(func() []SettingsSourceLayer {
		out := make([]SettingsSourceLayer, 0, len(layers))
		for _, layer := range layers {
			out = append(out, SettingsSourceLayer{Descriptor: layer.Descriptor, Settings: layer.Settings})
		}
		return out
	}())
	infos := []SettingsLayerInfo{}
	for _, descriptor := range s.EffectiveLayers() {
		_, err := os.Stat(descriptor.Path)
		infos = append(infos, SettingsLayerInfo{SettingsLayerDescriptor: descriptor, Exists: err == nil})
	}
	return SettingsLoadResult{
		Settings:   merged,
		Errors:     errors,
		Layers:     layers,
		Sources:    sources,
		LayerInfos: infos,
	}
}

// Get 返回最近一次加载的设置；尚未加载时先加载。
func (s *SettingsService) Get() map[string]any {
	s.mu.Lock()
	cached := s.cached
	s.mu.Unlock()
	if cached != nil {
		return cached
	}
	return s.Load().Settings
}

func (s *SettingsService) writeTarget(layer SettingsWriteLayer) string {
	switch layer {
	case WriteLayerUser:
		return filepath.Join(s.globalDir, "settings.json")
	case WriteLayerProject:
		return filepath.Join(s.cwd, ".tnt", "settings.json")
	default:
		return filepath.Join(s.cwd, ".tnt", "settings.local.json")
	}
}

func (s *SettingsService) assertProjectLayerWriteSafe(layer SettingsWriteLayer, target string) error {
	workspaceRoot := s.cwd
	if resolved, err := filepath.EvalSymlinks(s.cwd); err == nil {
		workspaceRoot = resolved
	} else if absolute, err := filepath.Abs(s.cwd); err == nil {
		workspaceRoot = absolute
	}
	withinWorkspace := func(candidate string) bool {
		return candidate == workspaceRoot || strings.HasPrefix(candidate, workspaceRoot+string(filepath.Separator))
	}

	tntDir := filepath.Join(s.cwd, ".tnt")
	dirInfo, err := os.Lstat(tntDir)
	if err == nil {
		if dirInfo.Mode()&os.ModeSymlink != 0 || !dirInfo.IsDir() {
			return fmt.Errorf("%s", i18n.T("settingsCore.writeNotDir", map[string]any{"layer": layer, "path": tntDir}))
		}
		if resolved, resolveErr := filepath.EvalSymlinks(tntDir); resolveErr != nil || !withinWorkspace(resolved) {
			return fmt.Errorf("%s", i18n.T("settingsCore.writeResolvesOutside", map[string]any{"layer": layer, "path": tntDir}))
		}
	}

	targetInfo, err := os.Lstat(target)
	if err == nil {
		if targetInfo.Mode()&os.ModeSymlink != 0 || !targetInfo.Mode().IsRegular() {
			return fmt.Errorf("%s", i18n.T("settingsCore.writeNotRegular", map[string]any{"layer": layer, "path": target}))
		}
		if resolved, resolveErr := filepath.EvalSymlinks(target); resolveErr != nil || !withinWorkspace(resolved) {
			return fmt.Errorf("%s", i18n.T("settingsCore.writeResolvesOutside", map[string]any{"layer": layer, "path": target}))
		}
	}

	if layer == WriteLayerProject && !s.trustCheck(s.cwd) {
		targetAbs, _ := filepath.Abs(target)
		others := []string{}
		for _, file := range ProjectConfigFiles(s.cwd) {
			fileAbs, _ := filepath.Abs(file)
			if fileAbs != targetAbs {
				others = append(others, file)
			}
		}
		if len(others) > 0 {
			relative, relErr := filepath.Rel(s.cwd, others[0])
			if relErr != nil {
				relative = others[0]
			}
			return fmt.Errorf("%s", i18n.T("settingsCore.projectUntrusted", map[string]any{"path": relative}))
		}
	}
	return nil
}

// SettingsUpdateOptions 是写入的层与通道选项。
type SettingsUpdateOptions struct {
	Layer   SettingsWriteLayer
	Channel SettingsWriteChannel
}

// WriteValue 将一个 dot-path 值写入可写层；默认 user 层，绝不写兼容层。
func (s *SettingsService) WriteValue(key string, value any, opts *SettingsUpdateOptions) error {
	return s.Update(map[string]any{key: value}, opts)
}

// Update 批量写入 patch。
func (s *SettingsService) Update(patch map[string]any, opts *SettingsUpdateOptions) error {
	layer := WriteLayerUser
	channel := ChannelInternal
	if opts != nil {
		if opts.Layer != "" {
			layer = opts.Layer
		}
		if opts.Channel != "" {
			channel = opts.Channel
		}
	}
	for key, value := range patch {
		if err := AssertSettingsWriteAllowed(SettingsWriteRequest{Key: key, Value: value, Layer: layer, Channel: channel}); err != nil {
			return err
		}
	}
	target := s.writeTarget(layer)
	if layer == WriteLayerProject || layer == WriteLayerLocal {
		if err := s.assertProjectLayerWriteSafe(layer, target); err != nil {
			return err
		}
	}
	var writeOpts *WriteSettingsFileOptions
	if layer == WriteLayerUser {
		mode := os.FileMode(0o600)
		writeOpts = &WriteSettingsFileOptions{Mode: &mode}
	}
	if err := WriteSettingsFileValues(target, patch, writeOpts); err != nil {
		return err
	}
	s.Load()
	return nil
}

// SettingsWatchCallback 是监听回调。
type SettingsWatchCallback func(settings map[string]any, changedKeys []string, sources map[string]SettingsSourceInfo)

// Watch 轮询层文件并在合并设置真正变化时回调；返回取消函数。
// shortcut: Go 标准库无 fs.watch，这里用 150ms 轮询代替（批内行为等价；算法优化项可换 fsnotify）。
func (s *SettingsService) Watch(cb SettingsWatchCallback) func() {
	previous := s.Get()
	closed := false
	var mu sync.Mutex
	stop := make(chan struct{})
	go func() {
		ticker := time.NewTicker(150 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				mu.Lock()
				if closed {
					mu.Unlock()
					return
				}
				loaded := s.Load()
				if len(loaded.Errors) > 0 {
					joined := make([]string, 0, len(loaded.Errors))
					for _, e := range loaded.Errors {
						joined = append(joined, fmt.Sprintf("%s %s: %s", e.Path, e.Key, e.Message))
					}
					util.GetLogger().Error("[tnt settings] load errors:", "errors", strings.Join(joined, "; "))
				}
				next := loaded.Settings
				changedKeys := DiffSettingsKeys(previous, next)
				if len(changedKeys) > 0 {
					previous = next
					mu.Unlock()
					cb(next, changedKeys, loaded.Sources)
					continue
				}
				mu.Unlock()
			}
		}
	}()
	return func() {
		mu.Lock()
		if !closed {
			closed = true
			close(stop)
		}
		mu.Unlock()
	}
}

func (s *SettingsService) readRawSettingsFile(filePath string) (bool, map[string]any, error) {
	if _, err := os.Stat(filePath); err != nil {
		return false, map[string]any{}, nil
	}
	parsed := ReadSettingsFileSafe(filePath)
	if parsed == nil {
		return false, nil, fmt.Errorf("Refusing to overwrite malformed settings file: %s", filePath)
	}
	return true, parsed, nil
}

func (s *SettingsService) writeRawSettingsFile(filePath string, data map[string]any, scope SettingsWriteLayer) error {
	if scope == WriteLayerProject || scope == WriteLayerLocal {
		if err := s.assertProjectLayerWriteSafe(scope, filePath); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(filePath), 0o755); err != nil {
		return err
	}
	payload, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	if err := util.WriteFileAtomically(filePath, string(payload)+"\n"); err != nil {
		return err
	}
	if scope == WriteLayerUser {
		_ = os.Chmod(filePath, 0o600)
	}
	s.Load()
	return nil
}

type modelLayerHit struct {
	descriptor SettingsLayerDescriptor
	data       map[string]any
	models     []any
	indexes    []int
}

func (s *SettingsService) findModelLayer(modelName string) (*modelLayerHit, error) {
	var winner *modelLayerHit
	for _, descriptor := range s.EffectiveLayers() {
		exists, data, err := s.readRawSettingsFile(descriptor.Path)
		if err != nil {
			return nil, err
		}
		if !exists || data["models"] == nil {
			continue
		}
		models, ok := anySliceOK(data["models"])
		if !ok {
			return nil, fmt.Errorf("%s", i18n.T("settingsCore.modelsNotArray", map[string]any{"path": descriptor.Path}))
		}
		indexes := []int{}
		for index, entry := range models {
			entryMap, ok := asRecord(entry)
			if ok && entryMap["name"] == modelName {
				indexes = append(indexes, index)
			}
		}
		if len(indexes) > 0 {
			winner = &modelLayerHit{descriptor: descriptor, data: data, models: models, indexes: indexes}
		}
	}
	if winner == nil {
		return nil, fmt.Errorf("%s", i18n.T("settingsCore.modelNotFound", map[string]any{"model": modelName}))
	}
	if winner.descriptor.Readonly {
		return nil, fmt.Errorf("%s", i18n.T("settingsCore.modelReadonly", map[string]any{"model": modelName, "path": winner.descriptor.Path}))
	}
	return winner, nil
}

// PreparedModelSecret 是保存模型密钥前的校验结果。
type PreparedModelSecret struct {
	SecretName       string
	Layer            SettingsWriteLayer
	AlreadySecretRef bool
}

// PrepareModelSecret 校验模型密钥保存请求。
func (s *SettingsService) PrepareModelSecret(modelName string) (PreparedModelSecret, error) {
	name, err := cleanModelField("name", modelName, 200)
	if err != nil {
		return PreparedModelSecret{}, err
	}
	hit, err := s.findModelLayer(name)
	if err != nil {
		return PreparedModelSecret{}, err
	}
	secretName := ModelSecretName(name)
	already := true
	for _, index := range hit.indexes {
		entry, _ := asRecord(hit.models[index])
		apiKey, _ := asRecord(entry["apiKey"])
		if apiKey == nil || apiKey["$secret"] != secretName {
			already = false
			break
		}
	}
	return PreparedModelSecret{SecretName: secretName, Layer: SettingsWriteLayer(hit.descriptor.Scope), AlreadySecretRef: already}, nil
}

// CommitModelSecret 仅把目标模型的 apiKey 指向其 $secret，保留其他条目原样。
func (s *SettingsService) CommitModelSecret(modelName, secretName string) error {
	name, err := cleanModelField("name", modelName, 200)
	if err != nil {
		return err
	}
	if secretName != ModelSecretName(name) {
		return fmt.Errorf("secret name does not match the model")
	}
	hit, err := s.findModelLayer(name)
	if err != nil {
		return err
	}
	for _, index := range hit.indexes {
		entry, _ := asRecord(hit.models[index])
		updated := cloneMap(entry)
		updated["apiKey"] = map[string]any{"$secret": secretName}
		hit.models[index] = updated
	}
	hit.data["models"] = hit.models
	return s.writeRawSettingsFile(hit.descriptor.Path, hit.data, SettingsWriteLayer(hit.descriptor.Scope))
}

// PreparedAddModel 是加模型前的校验结果。
type PreparedAddModel struct {
	Entry      map[string]any
	SecretName string
}

// PrepareAddModel 校验添加模型请求并做跨层重名检查。
func (s *SettingsService) PrepareAddModel(input AddModelInput) (PreparedAddModel, error) {
	entry, err := NormalizeAddModelInput(input)
	if err != nil {
		return PreparedAddModel{}, err
	}
	name := entry["name"].(string)
	for _, descriptor := range s.EffectiveLayers() {
		exists, data, err := s.readRawSettingsFile(descriptor.Path)
		if err != nil {
			return PreparedAddModel{}, err
		}
		if !exists {
			continue
		}
		models, ok := anySliceOK(data["models"])
		if !ok {
			continue
		}
		for _, candidate := range models {
			candidateMap, ok := asRecord(candidate)
			if ok && candidateMap["name"] == name {
				return PreparedAddModel{}, fmt.Errorf("a model named %q already exists in %s; choose a different name", name, descriptor.Path)
			}
		}
	}
	userPath := s.writeTarget(WriteLayerUser)
	_, data, err := s.readRawSettingsFile(userPath)
	if err != nil {
		return PreparedAddModel{}, err
	}
	if data["models"] != nil {
		if _, ok := anySliceOK(data["models"]); !ok {
			return PreparedAddModel{}, fmt.Errorf("settings models must be an array in %s; fix the file before adding a model", userPath)
		}
	}
	return PreparedAddModel{Entry: entry, SecretName: ModelSecretName(name)}, nil
}

// CommitAddModel 把已校验的模型追加到 user 层。
func (s *SettingsService) CommitAddModel(input AddModelInput, secretName string) error {
	prepared, err := s.PrepareAddModel(input)
	if err != nil {
		return err
	}
	if secretName != "" && secretName != prepared.SecretName {
		return fmt.Errorf("secret name does not match the model")
	}
	userPath := s.writeTarget(WriteLayerUser)
	_, lockErr := util.WithFileLockSync(userPath+".settings.lock", func() (struct{}, error) {
		_, data, err := s.readRawSettingsFile(userPath)
		if err != nil {
			return struct{}{}, err
		}
		models := []any{}
		if existing, ok := anySliceOK(data["models"]); ok {
			models = append(models, existing...)
		}
		name := prepared.Entry["name"].(string)
		for _, model := range models {
			if modelMap, ok := asRecord(model); ok && modelMap["name"] == name {
				return struct{}{}, fmt.Errorf("a model named %s already exists", name)
			}
		}
		entry := cloneMap(prepared.Entry)
		if secretName != "" {
			entry["apiKey"] = map[string]any{"$secret": secretName}
		}
		models = append(models, entry)
		data["models"] = models
		return struct{}{}, s.writeRawSettingsFile(userPath, data, WriteLayerUser)
	}, nil)
	return lockErr
}

// RemoveModelResult 是删除模型的结果。
type RemoveModelResult struct {
	SecretName string
}

// RemoveModel 从所有可写层删除模型，并清理指向它的 model 默认值。
func (s *SettingsService) RemoveModel(modelName string) (RemoveModelResult, error) {
	name, err := cleanModelField("name", modelName, 200)
	if err != nil {
		return RemoveModelResult{}, err
	}
	type hit struct {
		descriptor SettingsLayerDescriptor
		data       map[string]any
		models     []any
	}
	hits := []hit{}
	for _, descriptor := range s.EffectiveLayers() {
		exists, data, err := s.readRawSettingsFile(descriptor.Path)
		if err != nil {
			return RemoveModelResult{}, err
		}
		if !exists {
			continue
		}
		models, hasModels := anySliceOK(data["models"])
		defines := false
		if hasModels {
			for _, entry := range models {
				if entryMap, ok := asRecord(entry); ok && entryMap["name"] == name {
					defines = true
					break
				}
			}
		}
		if defines && descriptor.Readonly {
			return RemoveModelResult{}, fmt.Errorf("model %q is defined in the read-only layer %s; edit that file to remove it", name, descriptor.Path)
		}
		if defines || data["model"] == name {
			hits = append(hits, hit{descriptor: descriptor, data: data, models: models})
		}
	}
	found := false
	for _, candidate := range hits {
		for _, entry := range candidate.models {
			if entryMap, ok := asRecord(entry); ok && entryMap["name"] == name {
				found = true
				break
			}
		}
	}
	if !found {
		return RemoveModelResult{}, fmt.Errorf("model not found in settings: %s", name)
	}
	secretName := ModelSecretName(name)
	referenced := false
	for _, h := range hits {
		if h.descriptor.Readonly {
			continue
		}
		kept := []any{}
		for _, entry := range h.models {
			entryMap, ok := asRecord(entry)
			if !ok {
				kept = append(kept, entry)
				continue
			}
			if entryMap["name"] == name {
				apiKey, _ := asRecord(entryMap["apiKey"])
				if apiKey != nil && apiKey["$secret"] == secretName {
					referenced = true
				}
				continue
			}
			kept = append(kept, entry)
		}
		h.data["models"] = kept
		if h.data["model"] == name {
			delete(h.data, "model")
		}
		if err := s.writeRawSettingsFile(h.descriptor.Path, h.data, SettingsWriteLayer(h.descriptor.Scope)); err != nil {
			return RemoveModelResult{}, err
		}
	}
	if referenced {
		return RemoveModelResult{SecretName: secretName}, nil
	}
	return RemoveModelResult{}, nil
}

// ResolveModelApiKey 解析模型 apiKey，回退到 providers.<provider>.apiKey；
// $env 解析顺序：process env > <globalDir>/.env > <cwd>/.tnt/.env > <cwd>/.env。
func (s *SettingsService) ResolveModelApiKey(model map[string]any, envFiles ...string) (string, bool) {
	settings := s.Get()
	var provider map[string]any
	if providerName, ok := model["provider"].(string); ok {
		if providers, ok := asRecord(settings["providers"]); ok {
			provider, _ = asRecord(providers[providerName])
		}
	}
	value := model["apiKey"]
	if value == nil && provider != nil {
		value = provider["apiKey"]
	}
	if value == nil {
		return "", false
	}
	files := envFiles
	if len(files) == 0 {
		files = []string{
			filepath.Join(s.globalDir, ".env"),
			filepath.Join(s.cwd, ".tnt", ".env"),
			filepath.Join(s.cwd, ".env"),
		}
	}
	env := map[string]string{}
	// 先低优先级文件，后高优先级覆盖。
	for i := len(files) - 1; i >= 0; i-- {
		data, err := os.ReadFile(files[i])
		if err != nil {
			continue
		}
		for key, entry := range ParseDotEnv(string(data)) {
			env[key] = entry
		}
	}
	for _, entry := range os.Environ() {
		if eq := strings.Index(entry, "="); eq > 0 {
			env[entry[:eq]] = entry[eq+1:]
		}
	}
	return ResolveAPIKeyValue(value, env, s.secretStore)
}
