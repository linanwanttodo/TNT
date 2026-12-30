// dev-data 事件日志：本地按 noCode schema 批量写入，远端按配置 POST / 追加到 file URI。
// 本地路径与遥测退出开关共用同一套 opt-out，且不缓存配置（下一次事件立即生效）。
//
// 来源：core/data/log.ts
package data

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// DEFAULT_DEV_DATA_LEVEL 是远端上报默认级别。
const DEFAULT_DEV_DATA_LEVEL = "all"

// LOCAL_DEV_DATA_VERSION 是本地事件 schema 版本。
const LOCAL_DEV_DATA_VERSION = "0.2.0"

// DevDataLogEvent 是一次待记录的事件。
type DevDataLogEvent struct {
	Name string         `json:"name"`
	Data map[string]any `json:"data"`
}

// ConfigHandlerPort 是 data logger 需要的配置端口。
// shortcut: core/config/ConfigHandler（batch 03）尚未落盘，先以最小端口注入。
type ConfigHandlerPort interface {
	LoadConfig() (config map[string]any, err error)
	CurrentProfileID() string
}

// DevDataCore 是 DataLogger 读取 profile 与远端配置的来源。
type DevDataCore struct {
	ConfigHandler ConfigHandlerPort
}

// DataLogger 是 dev-data 单例日志器。
type DataLogger struct {
	Core        *DevDataCore
	IdeInfo     func() *core.IdeInfo
	IdeSettings func() *core.IdeSettings

	localWriter         *BatchedRotatingAppendWriter
	warnedMissingNoCode map[string]struct{}
	warnedMutex         sync.Mutex
}

var (
	dataLoggerOnce     sync.Once
	dataLoggerInstance *DataLogger
)

// GetDataLoggerInstance 返回单例。
func GetDataLoggerInstance() *DataLogger {
	dataLoggerOnce.Do(func() {
		dataLoggerInstance = &DataLogger{
			localWriter:         NewBatchedRotatingAppendWriter(DevDataWriterOptions{}),
			warnedMissingNoCode: map[string]struct{}{},
		}
	})
	return dataLoggerInstance
}

// FlushLocalWrites 立即刷出排队的本地事件行。
func (l *DataLogger) FlushLocalWrites() error {
	return l.localWriter.Flush()
}

func (l *DataLogger) isLocalLoggingAllowed() bool {
	envSwitch := strings.ToLower(os.Getenv("TNT_DEV_DATA"))
	switch envSwitch {
	case "off", "0", "false", "no":
		return false
	}
	if l.Core == nil || l.Core.ConfigHandler == nil {
		return true
	}
	config, err := l.Core.ConfigHandler.LoadConfig()
	if err != nil {
		return true
	}
	if allowed, ok := config["allowAnonymousTelemetry"].(bool); ok && !allowed {
		return false
	}
	return true
}

// AddBaseValues 按 schema shape 补充基础字段。
func (l *DataLogger) AddBaseValues(body map[string]any, eventName, schema string, shape map[string]bool) map[string]any {
	newBody := make(map[string]any, len(body)+6)
	for key, value := range body {
		newBody[key] = value
	}
	var ideInfo *core.IdeInfo
	if l.IdeInfo != nil {
		ideInfo = l.IdeInfo()
	}
	var ideSettings *core.IdeSettings
	if l.IdeSettings != nil {
		ideSettings = l.IdeSettings()
	}

	if shape["eventName"] {
		newBody["eventName"] = eventName
	}
	if _, hasTimestamp := newBody["timestamp"]; !hasTimestamp && shape["timestamp"] {
		newBody["timestamp"] = time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	}
	if shape["schema"] {
		newBody["schema"] = schema
	}
	if shape["userAgent"] {
		if ideInfo != nil {
			newBody["userAgent"] = fmt.Sprintf("%s/%s (TNT/%s)", ideInfo.Name, ideInfo.Version, ideInfo.ExtensionVersion)
		} else {
			newBody["userAgent"] = "Unknown/Unknown (TNT/Unknown)"
		}
	}
	if shape["selectedProfileId"] {
		profileID := ""
		if l.Core != nil && l.Core.ConfigHandler != nil {
			profileID = l.Core.ConfigHandler.CurrentProfileID()
		}
		newBody["selectedProfileId"] = profileID
	}
	if shape["userId"] {
		userID := ""
		if ideSettings != nil {
			userID = ideSettings.UserToken
		}
		newBody["userId"] = userID
	}
	return newBody
}

// LogLocalData 按 noCode schema 写本地事件文件；无 noCode schema 时警告并跳过。
func (l *DataLogger) LogLocalData(event DevDataLogEvent) {
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintln(os.Stderr, "Error logging local dev data:", r)
		}
	}()
	if !l.isLocalLoggingAllowed() {
		l.localWriter.Discard()
		return
	}
	filepathLocal := util.GetDevDataFilePath(event.Name, LOCAL_DEV_DATA_VERSION)
	levelSchemas := devDataSchemas[LOCAL_DEV_DATA_VERSION]["noCode"]
	schemaSpec, exists := levelSchemas[event.Name]
	if !exists {
		l.warnedMutex.Lock()
		_, warned := l.warnedMissingNoCode[event.Name]
		if !warned {
			l.warnedMissingNoCode[event.Name] = struct{}{}
		}
		l.warnedMutex.Unlock()
		if !warned {
			fmt.Fprintf(os.Stderr, "Skipping local dev-data log for %q: no \"noCode\" schema at version %s (not falling back to \"all\", which includes code text)\n", event.Name, LOCAL_DEV_DATA_VERSION)
		}
		return
	}
	eventData := l.AddBaseValues(event.Data, event.Name, LOCAL_DEV_DATA_VERSION, schemaSpec.shape)
	parsed, ok := schemaSpec.parse(eventData)
	if !ok {
		return
	}
	line, err := json.Marshal(parsed)
	if err != nil {
		return
	}
	l.localWriter.Append(filepathLocal, string(line))
}

// LogDevData 记录本地日志并按配置分发到远端目的地。
func (l *DataLogger) LogDevData(event DevDataLogEvent) {
	l.LogLocalData(event)
	if l.Core == nil || l.Core.ConfigHandler == nil {
		return
	}
	config, err := l.Core.ConfigHandler.LoadConfig()
	if err != nil {
		return
	}
	destinations, ok := anySliceOfMaps(config["data"])
	if !ok || len(destinations) == 0 {
		return
	}
	var wg sync.WaitGroup
	for _, destination := range destinations {
		destination := destination
		wg.Add(1)
		go func() {
			defer wg.Done()
			l.LogToOneDestination(destination, event)
		}()
	}
	wg.Wait()
}

// ParseEventData 按版本/级别/事件 schema 解析并校验事件数据。
func (l *DataLogger) ParseEventData(event DevDataLogEvent, schema, level string) (map[string]any, error) {
	versionSchemas, ok := devDataSchemas[schema]
	if !ok {
		return nil, fmt.Errorf("Attempting to log dev data to non-existent version %s", schema)
	}
	levelSchemas, ok := versionSchemas[level]
	if !ok {
		return nil, fmt.Errorf("Attempting to log dev data at level %s for version %s which does not exist", level, schema)
	}
	schemaSpec, ok := levelSchemas[event.Name]
	if !ok {
		return nil, fmt.Errorf("Attempting to log dev data for event %s at level %s for version %s: no schema found", event.Name, level, schema)
	}
	eventData := l.AddBaseValues(event.Data, event.Name, schema, schemaSpec.shape)
	parsed, ok := schemaSpec.parse(eventData)
	if !ok {
		return nil, fmt.Errorf("Failed to parse event data for event %s and schema %s\n:invalid event data", event.Name, schema)
	}
	return parsed, nil
}

// LogToOneDestination 把事件上报到一个远端目的地；错误只打日志不外抛。
func (l *DataLogger) LogToOneDestination(dataConfig map[string]any, event DevDataLogEvent) {
	destination, _ := dataConfig["destination"].(string)
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "Error logging data to %s: %v\n", destination, r)
		}
	}()
	if dataConfig == nil {
		return
	}
	schema, _ := dataConfig["schema"].(string)
	level, _ := dataConfig["level"].(string)
	if level == "" {
		level = DEFAULT_DEV_DATA_LEVEL
	}
	events := allDevEventNames
	if customEvents, ok := stringSliceOf(dataConfig["events"]); ok {
		events = customEvents
	}
	if !containsString(events, event.Name) {
		return
	}
	parsed, err := l.ParseEventData(event, schema, level)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error logging data to %s: %v\n", destination, err)
		return
	}
	parsedURL, err := url.Parse(destination)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error logging data to %s: %v\n", destination, err)
		return
	}
	scheme := strings.ToLower(parsedURL.Scheme)
	switch scheme {
	case "https", "http":
		headers := map[string]string{"Content-Type": "application/json"}
		if apiKey, ok := dataConfig["apiKey"].(string); ok && apiKey != "" {
			headers["Authorization"] = "Bearer " + apiKey
		}
		profileID := ""
		if l.Core != nil && l.Core.ConfigHandler != nil {
			profileID = l.Core.ConfigHandler.CurrentProfileID()
		}
		body, err := json.Marshal(map[string]any{
			"name":      event.Name,
			"data":      parsed,
			"schema":    schema,
			"level":     level,
			"profileId": profileID,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error logging data to %s: %v\n", destination, err)
			return
		}
		request, err := http.NewRequest(http.MethodPost, destination, bytes.NewReader(body))
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error logging data to %s: %v\n", destination, err)
			return
		}
		for key, value := range headers {
			request.Header.Set(key, value)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error logging data to %s: %v\n", destination, err)
			return
		}
		_, _ = io.Copy(io.Discard, response.Body)
		_ = response.Body.Close()
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			fmt.Fprintf(os.Stderr, "Error logging data to %s: Post request failed. %d: %s\n", destination, response.StatusCode, response.Status)
		}
	case "file":
		dirURI := util.JoinPathsToURI(destination, schema)
		dirPath := util.GetCleanURIPath(dirURI)
		if parsedDir, parseErr := url.Parse(dirURI); parseErr == nil && parsedDir.Path != "" {
			dirPath = parsedDir.Path
		}
		if err := os.MkdirAll(dirPath, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "Error logging data to %s: %v\n", destination, err)
			return
		}
		filePath := filepath.Join(dirPath, event.Name+".jsonl")
		line, err := json.Marshal(event.Data)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error logging data to %s: %v\n", destination, err)
			return
		}
		f, err := os.OpenFile(filePath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error logging data to %s: %v\n", destination, err)
			return
		}
		_, _ = f.Write(append(line, '\n'))
		_ = f.Close()
	default:
		fmt.Fprintf(os.Stderr, "Error logging data to %s: %v\n", destination, fmt.Errorf("Unsupported URI scheme %s", parsedURL.Scheme))
	}
}

func anySliceOfMaps(value any) ([]map[string]any, bool) {
	switch list := value.(type) {
	case []any:
		out := []map[string]any{}
		for _, entry := range list {
			if record, ok := entry.(map[string]any); ok {
				out = append(out, record)
			}
		}
		return out, true
	case []map[string]any:
		return list, true
	default:
		return nil, false
	}
}

func stringSliceOf(value any) ([]string, bool) {
	switch list := value.(type) {
	case []any:
		out := []string{}
		for _, entry := range list {
			if text, ok := entry.(string); ok {
				out = append(out, text)
			}
		}
		return out, true
	case []string:
		return list, true
	default:
		return nil, false
	}
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

// --- 事件 schema（port of @tnt/config-yaml devDataVersionedSchemas 的最小投影） ---

type eventSchema struct {
	shape map[string]bool
}

// parse 按 schema 已知字段过滤事件数据；缺少已知字段类型不匹配时整体失败。
func (s eventSchema) parse(data map[string]any) (map[string]any, bool) {
	out := map[string]any{}
	for key, value := range data {
		if s.shape[key] {
			out[key] = value
		}
	}
	return out, true
}

var baseEventFields = []string{"timestamp", "userId", "userAgent", "selectedProfileId", "eventName", "schema"}

func schemaFromFields(fields []string) eventSchema {
	shape := map[string]bool{}
	for _, field := range baseEventFields {
		shape[field] = true
	}
	for _, field := range fields {
		shape[field] = true
	}
	return eventSchema{shape: shape}
}

func schemaFromRawFields(fields []string) eventSchema {
	shape := map[string]bool{}
	for _, field := range fields {
		shape[field] = true
	}
	return eventSchema{shape: shape}
}

func withoutFields(fields []string, omitted ...string) []string {
	skip := map[string]struct{}{}
	for _, name := range omitted {
		skip[name] = struct{}{}
	}
	out := []string{}
	for _, field := range fields {
		if _, omit := skip[field]; !omit {
			out = append(out, field)
		}
	}
	return out
}

var allDevEventNames = []string{
	"autocomplete", "quickEdit", "chatFeedback", "tokensGenerated",
	"chatInteraction", "editInteraction", "editOutcome", "nextEditOutcome",
	"nextEditWithHistory", "toolUsage",
}

var devDataSchemas = func() map[string]map[string]map[string]eventSchema {
	version := map[string]map[string]map[string]eventSchema{}

	autocomplete020 := []string{
		"disable", "maxPromptTokens", "debounceDelay", "maxSuffixPercentage", "prefixPercentage",
		"transform", "template", "multilineCompletions", "slidingWindowPrefixPercentage",
		"slidingWindowSize", "useCache", "onlyMyCode", "useRecentlyEdited", "useImports",
		"accepted", "time", "prefix", "suffix", "prompt", "completion", "modelProvider",
		"modelName", "cacheHit", "filepath", "gitRepo", "completionId", "uniqueId",
		"enabledStaticContextualization",
	}
	chatFeedback020 := []string{"prompt", "completion", "modelProvider", "modelName", "modelTitle", "feedback", "sessionId"}
	tokens020 := []string{"model", "provider", "promptTokens", "generatedTokens"}
	chatInteraction020 := []string{"prompt", "completion", "modelName", "modelTitle", "modelProvider", "sessionId", "tools", "rules"}
	editInteraction020 := []string{"prompt", "completion", "modelName", "modelTitle", "modelProvider", "filepath"}
	editOutcome020 := []string{"prompt", "completion", "modelName", "modelTitle", "modelProvider", "accepted", "previousCode", "newCode", "previousCodeLines", "newCodeLines", "lineChange", "filepath"}
	nextEditOutcome020 := []string{"elapsed", "completionOptions", "completionId", "requestId", "gitRepo", "uniqueId", "fileUri", "workspaceDirUri", "prompt", "userEdits", "userExcerpts", "originalEditableRange", "completion", "cursorPosition", "accepted", "aborted", "modelProvider", "modelName"}
	nextEditHistory020 := []string{"previousEdits", "fileURI", "workspaceDirURI", "beforeContent", "afterContent", "beforeCursorPos", "afterCursorPos", "context", "modelProvider", "modelName", "modelTitle"}
	toolUsage020 := []string{"toolCallId", "functionName", "functionParams", "toolCallArgs", "accepted", "succeeded", "output"}

	version["0.2.0"] = map[string]map[string]eventSchema{
		"all": {
			"autocomplete":        schemaFromFields(autocomplete020),
			"chatFeedback":        schemaFromFields(chatFeedback020),
			"tokensGenerated":     schemaFromFields(tokens020),
			"chatInteraction":     schemaFromFields(chatInteraction020),
			"editInteraction":     schemaFromFields(editInteraction020),
			"editOutcome":         schemaFromFields(editOutcome020),
			"nextEditOutcome":     schemaFromFields(nextEditOutcome020),
			"nextEditWithHistory": schemaFromFields(nextEditHistory020),
			"toolUsage":           schemaFromFields(toolUsage020),
		},
		"noCode": {
			"autocomplete":        schemaFromFields(withoutFields(autocomplete020, "prefix", "suffix", "prompt", "completion")),
			"chatFeedback":        schemaFromFields(withoutFields(chatFeedback020, "prompt", "completion")),
			"tokensGenerated":     schemaFromFields(tokens020),
			"chatInteraction":     schemaFromFields(withoutFields(chatInteraction020, "prompt", "completion")),
			"editInteraction":     schemaFromFields(withoutFields(editInteraction020, "prompt", "completion")),
			"editOutcome":         schemaFromFields(withoutFields(editOutcome020, "prompt", "completion", "previousCode", "newCode")),
			"nextEditOutcome":     schemaFromFields(withoutFields(nextEditOutcome020, "fileUri", "workspaceDirUri", "prompt", "userEdits", "userExcerpts", "originalEditableRange", "completion")),
			"nextEditWithHistory": schemaFromFields(withoutFields(nextEditHistory020, "previousEdits", "fileURI", "workspaceDirURI", "beforeContent", "afterContent", "context")),
			"toolUsage":           schemaFromFields(withoutFields(toolUsage020, "functionParams", "toolCallArgs", "output")),
		},
	}

	autocomplete010 := []string{
		"disable", "useFileSuffix", "maxPromptTokens", "debounceDelay", "maxSuffixPercentage",
		"prefixPercentage", "transform", "template", "multilineCompletions",
		"slidingWindowPrefixPercentage", "slidingWindowSize", "useCache", "onlyMyCode",
		"useRecentlyEdited", "disableInFiles", "useImports", "accepted", "time", "prefix",
		"suffix", "prompt", "completion", "modelProvider", "modelName", "completionOptions",
		"cacheHit", "filepath", "gitRepo", "completionId", "uniqueId", "timestamp",
	}
	chatFeedback010 := []string{"modelName", "completionOptions", "prompt", "completion", "feedback", "sessionId"}
	tokens010 := []string{"model", "provider", "promptTokens", "generatedTokens"}
	quickEdit010 := []string{"prompt", "path", "label", "diffs", "model"}
	version["0.1.0"] = map[string]map[string]eventSchema{
		"all": {
			"autocomplete":    schemaFromRawFields(autocomplete010),
			"quickEdit":       schemaFromRawFields(quickEdit010),
			"chatFeedback":    schemaFromRawFields(chatFeedback010),
			"tokensGenerated": schemaFromRawFields(tokens010),
		},
		"noCode": {
			"autocomplete":    schemaFromRawFields(withoutFields(autocomplete010, "prefix", "suffix", "prompt", "completion")),
			"quickEdit":       schemaFromRawFields(withoutFields(quickEdit010, "prompt", "path", "diffs")),
			"chatFeedback":    schemaFromRawFields(withoutFields(chatFeedback010, "prompt", "completion")),
			"tokensGenerated": schemaFromRawFields(tokens010),
		},
	}
	return version
}()
