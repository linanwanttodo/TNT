// 遥测服务单例：把指标与结构化事件送到 OTLP 后端（需显式开启），并始终写本地 debug 日志。
// 遥测是旁路：采集器坏了也只记一条警告，绝不影响正在执行的命令。
//
// 来源：core/telemetry/telemetryService.ts
package telemetry

import (
	"fmt"
	"math/rand/v2"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/linanwanttodo/TNT/internal/core/startup"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// TelemetryConfig 是遥测开关与会话元数据配置。
type TelemetryConfig struct {
	SessionID          string
	OrganizationID     string
	AccountUUID        string
	Enabled            bool
	IncludeVersion     bool
	IncludeAccountUUID bool
}

// TelemetryServiceName 是 CLI 上报到遥测后端的服务名。
const TelemetryServiceName = "tnt-cli"

// infoSeverityNumber 是 OTel SeverityNumber.INFO，保持数字避免提前引入 api-logs。
const infoSeverityNumber = 9

// telemetryEventLogger 是事件日志器端口（对应 OTel Logger）。
type telemetryEventLogger interface {
	Emit(record map[string]any) error
}

type forceFlushShutdown interface {
	ForceFlush() error
	Shutdown() error
}

// TelemetryService 是遥测服务；所有上报入口在未启用时都是空操作。
type TelemetryService struct {
	mu                         sync.Mutex
	meterProvider              any
	meter                      any
	loggerProvider             any
	eventLogger                telemetryEventLogger
	logSampleRatio             float64
	config                     TelemetryConfig
	startTime                  int64
	activeStartTime            *int64
	totalActiveTime            float64
	shutdownHandlersRegistered bool

	// 指标（真实仪表接入 OTel Go SDK 后填充）。
	sessionCounter          any
	linesOfCodeCounter      any
	pullRequestCounter      any
	commitCounter           any
	costCounter             any
	tokenCounter            any
	codeEditDecisionCounter any
	activeTimeCounter       any
	authAttemptsCounter     any
	mcpConnectionsGauge     any
	startupTimeHistogram    any
	responseTimeHistogram   any
	slashCommandCounter     any
}

// NewTelemetryService 读取配置并按需初始化遥测。
func NewTelemetryService() *TelemetryService {
	service := &TelemetryService{
		startTime:      time.Now().UnixMilli(),
		logSampleRatio: ParseLogSampleRatio(nil),
	}
	service.config = service.loadConfig()
	if service.config.Enabled {
		service.initialize()
	}
	return service
}

// TelemetryServiceInstance 是进程级遥测单例。
var TelemetryServiceInstance = NewTelemetryService()

func (s *TelemetryService) loadConfig() TelemetryConfig {
	hasOtelConfig := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") != "" ||
		os.Getenv("OTEL_EXPORTER_OTLP_METRICS_ENDPOINT") != "" ||
		os.Getenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT") != "" ||
		os.Getenv("OTEL_METRICS_EXPORTER") != "" ||
		os.Getenv("OTEL_LOGS_EXPORTER") != ""

	// 每个开关一个名字，与日志级别同一规则：只看改名后的变量，
	// 否则同一件事有两种设法规格，没法说清哪个生效。
	metricsEnabled := os.Getenv("TNT_METRICS_ENABLED")
	telemetryRequested := os.Getenv("TNT_ENABLE_TELEMETRY")

	telemetryEnabled := true
	if metricsEnabled == "0" {
		telemetryEnabled = false
	} else if metricsEnabled == "1" {
		telemetryEnabled = true
	} else {
		// 默认关闭；只有 TNT_ENABLE_TELEMETRY=1 且配置了 OTel 端点时才开启。
		telemetryEnabled = telemetryRequested == "1"
	}

	return TelemetryConfig{
		Enabled:            telemetryEnabled && hasOtelConfig,
		SessionID:          uuid.NewString(),
		OrganizationID:     os.Getenv("ORGANIZATION_ID"),
		AccountUUID:        os.Getenv("ACCOUNT_UUID"),
		IncludeVersion:     os.Getenv("OTEL_METRICS_INCLUDE_VERSION") == "true",
		IncludeAccountUUID: os.Getenv("OTEL_METRICS_INCLUDE_ACCOUNT_UUID") != "false",
	}
}

func (s *TelemetryService) initialize() {
	setup := CreateMeterProvider(TelemetryServiceName)
	s.meterProvider = setup.MeterProvider
	// shortcut: 未引入 OpenTelemetry Go SDK，otel_setup.go 的 MeterProvider 目前为 nil；
	// meter 保持 nil 时 isEnabled 语义与 TS 尚未初始化完成时一致（所有记录为空操作）。
	if setup.MeterProvider != nil {
		s.meter = setup.MeterProvider
	}

	logSetup := CreateLoggerProvider(TelemetryServiceName, nil)
	logExporters := []string{}
	if logSetup != nil {
		s.loggerProvider = logSetup.LoggerProvider
		logExporters = logSetup.Exporters
	}

	s.initializeMetrics()
	s.setupShutdownHandlers()

	version := startup.GetVersion("")
	util.Logger.Info("Telemetry service initialized", map[string]any{
		"sessionId":      s.config.SessionID,
		"exporters":      setup.Exporters,
		"logExporters":   logExporters,
		"exportInterval": envOrDefault("OTEL_METRIC_EXPORT_INTERVAL", "20000"),
		"version":        version,
	})
}

func envOrDefault(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

// setupShutdownHandlers 注册进程信号处理，确保退出前刷写遥测。
func (s *TelemetryService) setupShutdownHandlers() {
	s.mu.Lock()
	if s.shutdownHandlersRegistered {
		s.mu.Unlock()
		return
	}
	s.shutdownHandlersRegistered = true
	s.mu.Unlock()

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-signals
		util.Logger.Debug("Process shutdown detected, flushing telemetry...")
		_ = s.Shutdown()
	}()
}

func (s *TelemetryService) initializeMetrics() {
	if s.meter == nil {
		return
	}
	// shortcut: 接入 OTel Go SDK 后在此创建与 TS 同名的 counter/histogram/gauge；
	// 当前 meter 为占位，指标仪器保持 nil。
}

func (s *TelemetryService) isEnabled() bool {
	return s.config.Enabled && s.meter != nil
}

func (s *TelemetryService) getStandardAttributes(additional map[string]string) map[string]string {
	attributes := make(map[string]string, len(additional)+4)
	for key, value := range additional {
		attributes[key] = value
	}
	if s.config.IncludeVersion {
		attributes["app.version"] = startup.GetVersion("")
	}
	if s.config.OrganizationID != "" {
		attributes["organization.id"] = s.config.OrganizationID
	}
	if s.config.IncludeAccountUUID && s.config.AccountUUID != "" {
		attributes["user.account_uuid"] = s.config.AccountUUID
	}
	if terminalType := DetectTerminalType(); terminalType != "" {
		attributes["terminal.type"] = terminalType
	}
	return attributes
}

func addToCounter(counter any, value float64, attributes map[string]string) {
	if c, ok := counter.(interface {
		Add(float64, map[string]string)
	}); ok {
		c.Add(value, attributes)
	}
}

func recordOnHistogram(histogram any, value float64, attributes map[string]string) {
	if h, ok := histogram.(interface {
		Record(float64, map[string]string)
	}); ok {
		h.Record(value, attributes)
	}
}

func boolString(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

// RecordSessionStart 记录会话开始与启动耗时。
func (s *TelemetryService) RecordSessionStart() {
	if !s.isEnabled() {
		return
	}
	util.Logger.Debug("Recording session start with telemetry")
	sessionAttributes := s.getStandardAttributes(map[string]string{
		"is_headless":              boolString(utils.IsHeadlessMode()),
		"is_github_actions":        boolString(utils.IsGitHubActions()),
		"is_continue_remote_agent": boolString(utils.IsRemoteAgent()),
	})
	addToCounter(s.sessionCounter, 1, sessionAttributes)
	s.RecordStartupTime(float64(time.Now().UnixMilli()-s.startTime), "", nil)
}

// RecordLinesOfCodeModified 记录新增/删除的代码行数。
func (s *TelemetryService) RecordLinesOfCodeModified(kind string, count float64, language string) {
	if !s.isEnabled() {
		return
	}
	attributes := s.getStandardAttributes(map[string]string{"type": kind})
	if language != "" {
		attributes["language"] = language
	}
	addToCounter(s.linesOfCodeCounter, count, attributes)
}

// RecordPullRequestCreated 记录创建了一个拉取请求。
func (s *TelemetryService) RecordPullRequestCreated() {
	if !s.isEnabled() {
		return
	}
	addToCounter(s.pullRequestCounter, 1, s.getStandardAttributes(nil))
}

// RecordCommitCreated 记录创建了一个 git 提交。
func (s *TelemetryService) RecordCommitCreated() {
	if !s.isEnabled() {
		return
	}
	addToCounter(s.commitCounter, 1, s.getStandardAttributes(nil))
}

// RecordCost 记录模型请求花费（美元）。
func (s *TelemetryService) RecordCost(cost float64, model string) {
	if !s.isEnabled() {
		return
	}
	addToCounter(s.costCounter, cost, s.getStandardAttributes(map[string]string{"model": model}))
}

// RecordTokenUsage 记录 token 用量。
func (s *TelemetryService) RecordTokenUsage(tokens float64, kind string, model string) {
	if !s.isEnabled() {
		return
	}
	addToCounter(s.tokenCounter, tokens, s.getStandardAttributes(map[string]string{"type": kind, "model": model}))
}

// RecordCodeEditDecision 记录代码编辑工具的权限决定。
func (s *TelemetryService) RecordCodeEditDecision(tool, decision, language string) {
	if !s.isEnabled() {
		return
	}
	attributes := s.getStandardAttributes(map[string]string{"tool": tool, "decision": decision})
	if language != "" {
		attributes["language"] = language
	}
	addToCounter(s.codeEditDecisionCounter, 1, attributes)
}

// StartActiveTime 标记活跃计时窗口开始（重复调用只记第一次）。
func (s *TelemetryService) StartActiveTime() {
	if !s.isEnabled() {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeStartTime == nil {
		now := time.Now().UnixMilli()
		s.activeStartTime = &now
	}
}

// StopActiveTime 结束活跃计时窗口并上报该窗口的秒数。
func (s *TelemetryService) StopActiveTime() {
	if !s.isEnabled() {
		return
	}
	s.mu.Lock()
	if s.activeStartTime == nil {
		s.mu.Unlock()
		return
	}
	deltaMs := time.Now().UnixMilli() - *s.activeStartTime
	s.totalActiveTime += float64(deltaMs)
	s.activeStartTime = nil
	s.mu.Unlock()
	addToCounter(s.activeTimeCounter, float64(deltaMs)/1000, s.getStandardAttributes(nil))
}

// RecordAuthAttempt 记录一次认证尝试。
func (s *TelemetryService) RecordAuthAttempt(result, method string) {
	if !s.isEnabled() {
		return
	}
	addToCounter(s.authAttemptsCounter, 1, s.getStandardAttributes(map[string]string{"result": result, "method": method}))
}

// RecordMCPConnection 记录 MCP 连接状态（可观测仪表尚为占位）。
func (s *TelemetryService) RecordMCPConnection(serverName, status string) {
	if !s.isEnabled() {
		return
	}
	value := 0
	if status == "connected" {
		value = 1
	}
	if s.mcpConnectionsGauge != nil {
		util.Logger.Debug("MCP connection status", map[string]any{
			"serverName": serverName,
			"status":     status,
			"value":      value,
		})
	}
}

// RecordStartupTime 记录从启动到就绪的耗时（毫秒）。
func (s *TelemetryService) RecordStartupTime(timeMs float64, mode string, coldStart *bool) {
	if !s.isEnabled() {
		return
	}
	attributes := s.getStandardAttributes(nil)
	if mode != "" {
		attributes["mode"] = mode
	}
	if coldStart != nil {
		attributes["cold_start"] = boolString(*coldStart)
	}
	recordOnHistogram(s.startupTimeHistogram, timeMs, attributes)
}

// RecordResponseTime 记录 LLM 响应耗时。
func (s *TelemetryService) RecordResponseTime(timeMs float64, model, metricType string, hasTools *bool) {
	if !s.isEnabled() {
		return
	}
	attributes := s.getStandardAttributes(map[string]string{"model": model, "metric_type": metricType})
	if hasTools != nil {
		attributes["has_tools"] = boolString(*hasTools)
	}
	recordOnHistogram(s.responseTimeHistogram, timeMs, attributes)
}

// emitEvent 把一条遥测事件作为 OTel 日志记录发出；本地 debug 日志总会写。
func (s *TelemetryService) emitEvent(name, debugLabel string, attributes map[string]string) {
	meta := make(map[string]any, len(attributes))
	for key, value := range attributes {
		meta[key] = value
	}
	util.Logger.Debug(debugLabel, meta)
	if s.eventLogger == nil {
		return
	}
	if !s.shouldSampleEvent() {
		return
	}
	err := func() (err error) {
		defer func() {
			if recovered := recover(); recovered != nil {
				err = fmt.Errorf("%v", recovered)
			}
		}()
		return s.eventLogger.Emit(map[string]any{
			"eventName":      name,
			"timestamp":      time.Now().UTC(),
			"severityNumber": infoSeverityNumber,
			"severityText":   "INFO",
			"body":           name,
			"attributes":     attributes,
		})
	}()
	if err != nil {
		util.Logger.Warn(fmt.Sprintf("Failed to emit %s telemetry event", name), err)
	}
}

func (s *TelemetryService) shouldSampleEvent() bool {
	if s.logSampleRatio >= 1 {
		return true
	}
	if s.logSampleRatio <= 0 {
		return false
	}
	return randomFloat() < s.logSampleRatio
}

// randomFloat 对应 Math.random；测试与需要确定性的调用方可替换。
var randomFloat = rand.Float64

// LogUserPrompt 记录用户提交的提示（提示正文仅在 OTEL_LOG_USER_PROMPTS=1 时带上）。
func (s *TelemetryService) LogUserPrompt(promptLength int, prompt string) {
	if !s.isEnabled() {
		return
	}
	attributes := s.getStandardAttributes(map[string]string{
		"event.name":      "user_prompt",
		"event.timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		"prompt_length":   fmt.Sprintf("%d", promptLength),
	})
	if os.Getenv("OTEL_LOG_USER_PROMPTS") == "1" && prompt != "" {
		attributes["prompt"] = prompt
	}
	s.emitEvent("user_prompt", "User prompt event", attributes)
}

// LogToolResultOptions 是工具结果事件的参数。
type LogToolResultOptions struct {
	ToolName       string
	Success        bool
	DurationMs     float64
	Error          string
	ErrorReason    util.TntErrorReason
	Decision       string
	Source         string
	ToolParameters string
}

// LogToolResult 记录一次工具执行结果。
func (s *TelemetryService) LogToolResult(options LogToolResultOptions) {
	if !s.isEnabled() {
		return
	}
	attributes := s.getStandardAttributes(map[string]string{
		"event.name":      "tool_result",
		"event.timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		"tool_name":       options.ToolName,
		"success":         boolString(options.Success),
		"duration_ms":     fmt.Sprintf("%g", options.DurationMs),
	})
	if options.Error != "" {
		attributes["error"] = util.RedactSensitiveText(options.Error)
	}
	if options.Decision != "" {
		attributes["decision"] = options.Decision
	}
	if options.Source != "" {
		attributes["source"] = options.Source
	}
	if options.ToolParameters != "" && os.Getenv("OTEL_LOG_USER_PROMPTS") == "1" {
		attributes["tool_parameters"] = util.RedactSensitiveText(options.ToolParameters)
	}
	if options.ErrorReason != "" {
		attributes["error_reason"] = string(options.ErrorReason)
	}
	s.emitEvent("tool_result", "Tool result event", attributes)
}

// LogApiRequestOptions 是 API 请求事件的参数。
type LogApiRequestOptions struct {
	Model        string
	DurationMs   float64
	Success      bool
	Error        string
	InputTokens  *int
	OutputTokens *int
	CostUsd      *float64
	// AgentType 是发起本次请求的调度 agent（有记录时）。
	AgentType string
	SessionID string
}

// LogApiRequest 记录一次模型 API 请求。
func (s *TelemetryService) LogApiRequest(options LogApiRequestOptions) {
	if !s.isEnabled() {
		return
	}
	attributes := s.getStandardAttributes(map[string]string{
		"event.name":      "api_request",
		"event.timestamp": time.Now().UTC().Format(time.RFC3339Nano),
		"model":           options.Model,
		"duration_ms":     fmt.Sprintf("%g", options.DurationMs),
		"success":         boolString(options.Success),
	})
	if options.Error != "" {
		attributes["error"] = options.Error
	}
	if options.InputTokens != nil && *options.InputTokens != 0 {
		attributes["input_tokens"] = fmt.Sprintf("%d", *options.InputTokens)
	}
	if options.OutputTokens != nil && *options.OutputTokens != 0 {
		attributes["output_tokens"] = fmt.Sprintf("%d", *options.OutputTokens)
	}
	if options.CostUsd != nil && *options.CostUsd != 0 {
		attributes["cost_usd"] = fmt.Sprintf("%g", *options.CostUsd)
	}
	if options.AgentType != "" {
		attributes["agent_type"] = options.AgentType
	}
	if options.SessionID != "" {
		attributes["agent_session_id"] = options.SessionID
	}
	s.emitEvent("api_request", "API request event", attributes)
}

// UpdateOrganization 更新机构 id。
func (s *TelemetryService) UpdateOrganization(organizationID string) {
	s.mu.Lock()
	s.config.OrganizationID = organizationID
	s.mu.Unlock()
}

// UpdateAccountUUID 更新账号 uuid。
func (s *TelemetryService) UpdateAccountUUID(accountUUID string) {
	s.mu.Lock()
	s.config.AccountUUID = accountUUID
	s.mu.Unlock()
}

// GetSessionID 返回遥测会话 id。
func (s *TelemetryService) GetSessionID() string {
	return s.config.SessionID
}

// RecordSlashCommand 记录一次斜杠命令使用。
func (s *TelemetryService) RecordSlashCommand(commandName string) {
	if !s.isEnabled() {
		return
	}
	addToCounter(s.slashCommandCounter, 1, s.getStandardAttributes(map[string]string{"command": commandName}))
}

// Shutdown 停止遥测并刷写所有缓冲。
func (s *TelemetryService) Shutdown() error {
	s.StopActiveTime()

	if provider, ok := s.loggerProvider.(forceFlushShutdown); ok {
		util.Logger.Debug("Flushing telemetry logs before shutdown...")
		if err := provider.ForceFlush(); err != nil {
			util.Logger.Warn("Failed to flush telemetry logs", err)
		} else if err := provider.Shutdown(); err != nil {
			util.Logger.Warn("Failed to flush telemetry logs", err)
		} else {
			s.eventLogger = nil
			util.Logger.Debug("Telemetry logs flushed successfully")
		}
	}

	if provider, ok := s.meterProvider.(forceFlushShutdown); ok {
		util.Logger.Debug("Flushing telemetry metrics before shutdown...")
		if err := provider.ForceFlush(); err != nil {
			util.Logger.Error("Failed to shutdown telemetry service", err)
			return nil
		}
		util.Logger.Debug("Telemetry metrics flushed successfully")
		if err := provider.Shutdown(); err != nil {
			util.Logger.Error("Failed to shutdown telemetry service", err)
		} else {
			util.Logger.Debug("Telemetry service shut down successfully")
		}
	}
	return nil
}
