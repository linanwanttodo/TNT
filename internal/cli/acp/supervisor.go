// ACP 监督进程：每个会话一个 worker 子进程，监督进程负责会话目录、请求转发
// 与权限/文件/终端请求向真实客户端的桥接。
//
// 来源：extensions/cli/src/acp/supervisor.ts
package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"

	coresession "github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/startup"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// SupervisorOptions 是监督进程选项。
type SupervisorOptions struct {
	ConfigPath   string
	TrustProject bool
}

// ACP 方法名常量。
const (
	acpMethodInitialize             = "initialize"
	acpMethodAuthenticate           = "authenticate"
	acpMethodSessionNew             = "session/new"
	acpMethodSessionLoad            = "session/load"
	acpMethodSessionResume          = "session/resume"
	acpMethodSessionPrompt          = "session/prompt"
	acpMethodSessionCancel          = "session/cancel"
	acpMethodSessionSetMode         = "session/set_mode"
	acpMethodSessionSetConfigOption = "session/set_config_option"
	acpMethodSessionList            = "session/list"
	acpMethodSessionClose           = "session/close"
	acpMethodSessionDelete          = "session/delete"
	acpMethodSessionUpdate          = "session/update"
	acpMethodRequestPermission      = "session/request_permission"
	acpMethodFsReadTextFile         = "fs/read_text_file"
	acpMethodFsWriteTextFile        = "fs/write_text_file"
	acpMethodTerminalCreate         = "terminal/create"
	acpMethodTerminalOutput         = "terminal/output"
	acpMethodTerminalWaitForExit    = "terminal/wait_for_exit"
	acpMethodTerminalKill           = "terminal/kill"
	acpMethodTerminalRelease        = "terminal/release"
	acpProtocolVersion              = 1
)

func acpInvalidParams(detail string) error {
	return &ACPError{Code: ACPCErrorInvalidParams, Message: detail}
}

func acpInternalError(detail string) error {
	return &ACPError{Code: ACPCErrorInternal, Message: detail}
}

func acpSessionNotFound(sessionID string) error {
	return acpInvalidParams("Session not found: " + sessionID)
}

func decodeParams(raw json.RawMessage) map[string]any {
	if len(raw) == 0 {
		return map[string]any{}
	}
	var params map[string]any
	_ = json.Unmarshal(raw, &params)
	if params == nil {
		return map[string]any{}
	}
	return params
}

func stringParam(params map[string]any, key string) string {
	if value, ok := params[key].(string); ok {
		return value
	}
	return ""
}

func stringSliceParam(params map[string]any, key string) []string {
	list, ok := params[key].([]any)
	if !ok {
		return []string{}
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func mcpServersParam(params map[string]any, key string) []ACPMcpServer {
	list, ok := params[key].([]any)
	if !ok {
		return []ACPMcpServer{}
	}
	data, err := json.Marshal(list)
	if err != nil {
		return []ACPMcpServer{}
	}
	var servers []ACPMcpServer
	if err := json.Unmarshal(data, &servers); err != nil {
		return []ACPMcpServer{}
	}
	return servers
}

// 会话元数据读取/删除：直接使用会话存储的 meta 与回收站逻辑。
type supervisorSessionMeta struct {
	SessionID          string `json:"sessionId"`
	Title              string `json:"title"`
	WorkspaceDirectory string `json:"workspaceDirectory"`
	UpdatedAt          int64  `json:"updatedAt"`
}

func supervisorUpdatedAtMs(stamp string) int64 {
	if stamp == "" {
		return 0
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if parsed, err := time.Parse(layout, stamp); err == nil {
			return parsed.UnixMilli()
		}
	}
	if ms, err := strconv.ParseInt(stamp, 10, 64); err == nil {
		return ms
	}
	return 0
}

func readSupervisorSessionIndex() []supervisorSessionMeta {
	metas := coresession.SessionStoreSingleton.List(coresession.SessionStoreListOptions{
		IncludeEmpty: true,
	})
	rows := make([]supervisorSessionMeta, 0, len(metas))
	for _, meta := range metas {
		updated := supervisorUpdatedAtMs(meta.UpdatedAt)
		if updated == 0 {
			updated = supervisorUpdatedAtMs(meta.DateCreated)
		}
		rows = append(rows, supervisorSessionMeta{
			SessionID:          meta.SessionID,
			Title:              meta.Title,
			WorkspaceDirectory: meta.WorkspaceDirectory,
			UpdatedAt:          updated,
		})
	}
	return rows
}

func supervisorSessionMetaOf(sessionID string) *supervisorSessionMeta {
	meta := coresession.SessionStoreSingleton.GetMeta(sessionID)
	if meta == nil {
		return nil
	}
	updated := supervisorUpdatedAtMs(meta.UpdatedAt)
	if updated == 0 {
		updated = supervisorUpdatedAtMs(meta.DateCreated)
	}
	return &supervisorSessionMeta{
		SessionID:          meta.SessionID,
		Title:              meta.Title,
		WorkspaceDirectory: meta.WorkspaceDirectory,
		UpdatedAt:          updated,
	}
}

func supervisorSessionDelete(sessionID string) {
	coresession.SessionStoreSingleton.Delete(sessionID, true)
}

type acpWorkerEntry struct {
	sessionID             string
	cwd                   string
	mcpServers            []ACPMcpServer
	additionalDirectories []string
	cmd                   *exec.Cmd
	conn                  *ACPConnection
	alive                 bool
	active                bool
	modes                 any
	configOptions         any
	mu                    sync.Mutex
}

type acpCatalogEntry struct {
	cwd                   string
	mcpServers            []ACPMcpServer
	additionalDirectories []string
}

func acpWorkerEntryPath() (string, error) {
	if entry := os.Getenv("TNT_ACP_WORKER_ENTRY"); entry != "" {
		return entry, nil
	}
	if len(os.Args) > 0 && os.Args[0] != "" {
		return os.Args[0], nil
	}
	return "", acpInternalError("Cannot locate the CLI entry point for an ACP session worker")
}

func waitForChildExit(cmd *exec.Cmd, timeout time.Duration) {
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
	}
}

func assertAdditionalDirectories(directories []string) error {
	for _, directory := range directories {
		if !filepath.IsAbs(directory) {
			return acpInvalidParams("additionalDirectories must be absolute: " + directory)
		}
		info, err := os.Stat(directory)
		if err != nil || !info.IsDir() {
			return acpInvalidParams("additionalDirectories does not exist: " + directory)
		}
	}
	return nil
}

func assertACPSessionID(sessionID string) error {
	if sessionID == "" || strings.ContainsAny(sessionID, "/\\") || strings.Contains(sessionID, "..") {
		return acpInvalidParams("Invalid session id: " + sessionID)
	}
	return nil
}

// RunAcpSupervisor 运行 ACP 监督进程直到连接关闭。
func RunAcpSupervisor(options SupervisorOptions) error {
	util.SessionLog.ConfigureHeadlessMode(true)

	app := NewACPApp("tnt")
	var workersMu sync.Mutex
	workers := map[string]*acpWorkerEntry{}
	catalog := map[string]acpCatalogEntry{}
	var clientCapabilities any
	var realConnection *ACPConnection
	var realMu sync.Mutex

	capabilities := func() map[string]any {
		return map[string]any{
			"loadSession": true,
			"promptCapabilities": map[string]any{
				"image": true, "audio": true, "embeddedContext": true,
			},
			"mcpCapabilities": map[string]any{"http": true, "sse": true},
			"sessionCapabilities": map[string]any{
				"list": map[string]any{}, "delete": map[string]any{}, "resume": map[string]any{}, "close": map[string]any{},
			},
		}
	}

	killAll := func() {
		workersMu.Lock()
		entries := make([]*acpWorkerEntry, 0, len(workers))
		for _, entry := range workers {
			entries = append(entries, entry)
		}
		workersMu.Unlock()
		for _, entry := range entries {
			entry.mu.Lock()
			alive := entry.alive
			entry.mu.Unlock()
			if alive && entry.cmd != nil && entry.cmd.Process != nil {
				_ = entry.cmd.Process.Signal(syscall.SIGTERM)
			}
		}
	}

	stopWorker := func(entry *acpWorkerEntry) {
		entry.mu.Lock()
		if entry.alive {
			if entry.cmd != nil && entry.cmd.Process != nil {
				_ = entry.cmd.Process.Signal(syscall.SIGTERM)
				waitForChildExit(entry.cmd, 2*time.Second)
				if entry.cmd.Process != nil && entry.cmd.ProcessState == nil {
					_ = entry.cmd.Process.Kill()
					waitForChildExit(entry.cmd, time.Second)
				}
			}
			entry.alive = false
		}
		entry.mu.Unlock()
		if entry.conn != nil {
			entry.conn.Close()
		}
		workersMu.Lock()
		if workers[entry.sessionID] == entry {
			delete(workers, entry.sessionID)
		}
		workersMu.Unlock()
	}

	var spawnWorker func(sessionID, cwd string, mcpServers []ACPMcpServer, additionalDirectories []string) (*acpWorkerEntry, error)
	spawnWorker = func(sessionID, cwd string, mcpServers []ACPMcpServer, additionalDirectories []string) (*acpWorkerEntry, error) {
		entryPath, err := acpWorkerEntryPath()
		if err != nil {
			return nil, err
		}
		entryPath, _ = filepath.Abs(entryPath)
		entryDir := filepath.Dir(entryPath)
		args := []string{"--acp-worker", "--session-id", sessionID, "--session-cwd", cwd}
		if options.ConfigPath != "" {
			configPath, _ := filepath.Abs(options.ConfigPath)
			args = append(args, "--config", configPath)
		}
		cmd := exec.Command(entryPath, args...)
		cmd.Dir = entryDir
		env := append(os.Environ(), "TNT_ACP_WORKER=1")
		if options.TrustProject {
			env = append(env, "TNT_TRUST_PROJECT=1")
		}
		cmd.Env = env
		stdin, err := cmd.StdinPipe()
		if err != nil {
			return nil, acpInternalError("Could not open the ACP worker's stdio")
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return nil, acpInternalError("Could not open the ACP worker's stdio")
		}
		stderr, err := cmd.StderrPipe()
		if err == nil {
			go func() {
				_, _ = io.Copy(os.Stderr, stderr)
			}()
		}
		if err := cmd.Start(); err != nil {
			return nil, acpInternalError("ACP session worker failed to start: " + err.Error())
		}

		clientApp := NewACPApp("tnt-supervisor")
		workerSessionID := sessionID
		clientApp.OnNotification(acpMethodSessionUpdate, func(ctx context.Context, raw json.RawMessage) {
			params := decodeParams(raw)
			workersMu.Lock()
			entry := workers[workerSessionID]
			workersMu.Unlock()
			if entry != nil {
				update, _ := params["update"].(map[string]any)
				kind, _ := update["sessionUpdate"].(string)
				entry.mu.Lock()
				if kind == "config_option_update" {
					entry.configOptions = update["configOptions"]
				}
				if kind == "current_mode_update" {
					if modes, ok := entry.modes.(map[string]any); ok {
						entry.modes = map[string]any{"currentModeId": update["currentModeId"], "availableModes": modes["availableModes"]}
					}
				}
				entry.mu.Unlock()
			}
			realMu.Lock()
			conn := realConnection
			realMu.Unlock()
			if conn == nil {
				return
			}
			_ = conn.Notify(context.Background(), acpMethodSessionUpdate, params)
		})
		proxyRequest := func(method string) ACPRequestHandler {
			return func(ctx context.Context, raw json.RawMessage) (any, error) {
				realMu.Lock()
				conn := realConnection
				realMu.Unlock()
				if conn == nil {
					return nil, acpInternalError("The ACP client is not connected")
				}
				var params any
				if len(raw) > 0 {
					_ = json.Unmarshal(raw, &params)
				}
				return conn.Request(ctx, method, params)
			}
		}
		for _, method := range []string{
			acpMethodRequestPermission, acpMethodFsReadTextFile, acpMethodFsWriteTextFile,
			acpMethodTerminalCreate, acpMethodTerminalOutput, acpMethodTerminalWaitForExit,
			acpMethodTerminalKill, acpMethodTerminalRelease,
		} {
			clientApp.OnRequest(method, proxyRequest(method))
		}
		conn := clientApp.Connect(&ACPStream{Reader: stdout, Writer: stdin})
		entry := &acpWorkerEntry{
			sessionID: sessionID, cwd: cwd, mcpServers: mcpServers,
			additionalDirectories: additionalDirectories, cmd: cmd, conn: conn, alive: true,
		}
		workersMu.Lock()
		workers[sessionID] = entry
		workersMu.Unlock()
		go func() {
			<-conn.Closed()
			entry.mu.Lock()
			entry.alive = false
			entry.mu.Unlock()
		}()

		version := startup.GetVersion("")
		if _, err := conn.Request(context.Background(), acpMethodInitialize, map[string]any{
			"protocolVersion":    acpProtocolVersion,
			"clientCapabilities": clientCapabilities,
			"clientInfo":         map[string]any{"name": "tnt-supervisor", "version": version},
		}); err != nil {
			stopWorker(entry)
			return nil, acpInternalError("ACP session worker failed to start: " + err.Error())
		}
		catalog[sessionID] = acpCatalogEntry{cwd: cwd, mcpServers: mcpServers, additionalDirectories: additionalDirectories}
		return entry, nil
	}

	ensureWorker := func(sessionID string) (*acpWorkerEntry, error) {
		if err := assertACPSessionID(sessionID); err != nil {
			return nil, err
		}
		workersMu.Lock()
		existing := workers[sessionID]
		workersMu.Unlock()
		if existing != nil {
			existing.mu.Lock()
			alive := existing.alive
			existing.mu.Unlock()
			if alive {
				return existing, nil
			}
			stopWorker(existing)
		}
		known, hasKnown := catalog[sessionID]
		meta := supervisorSessionMetaOf(sessionID)
		if !hasKnown && meta == nil {
			return nil, acpSessionNotFound(sessionID)
		}
		cwd := ""
		if hasKnown {
			cwd = known.cwd
		} else if meta != nil {
			cwd = meta.WorkspaceDirectory
		}
		if cwd == "" {
			return nil, acpSessionNotFound(sessionID)
		}
		entry, err := spawnWorker(sessionID, cwd, known.mcpServers, known.additionalDirectories)
		if err != nil {
			return nil, err
		}
		response, err := connRequestMap(entry.conn, acpMethodSessionResume, map[string]any{
			"sessionId": sessionID, "cwd": cwd, "mcpServers": known.mcpServers, "additionalDirectories": known.additionalDirectories,
		})
		if err != nil {
			stopWorker(entry)
			return nil, err
		}
		entry.mu.Lock()
		entry.modes = response["modes"]
		entry.configOptions = response["configOptions"]
		entry.mu.Unlock()
		return entry, nil
	}

	app.OnRequest(acpMethodInitialize, func(ctx context.Context, raw json.RawMessage) (any, error) {
		params := decodeParams(raw)
		clientCapabilities = params["clientCapabilities"]
		version := startup.GetVersion("")
		return map[string]any{
			"protocolVersion":   acpProtocolVersion,
			"agentInfo":         map[string]any{"name": "tnt", "title": "TNT CLI", "version": version},
			"authMethods":       []any{},
			"agentCapabilities": capabilities(),
		}, nil
	})

	app.OnRequest(acpMethodAuthenticate, func(ctx context.Context, raw json.RawMessage) (any, error) {
		return map[string]any{}, nil
	})

	app.OnRequest(acpMethodSessionNew, func(ctx context.Context, raw json.RawMessage) (any, error) {
		params := decodeParams(raw)
		additionalDirectories := stringSliceParam(params, "additionalDirectories")
		if err := assertAdditionalDirectories(additionalDirectories); err != nil {
			return nil, err
		}
		rawCwd := stringParam(params, "cwd")
		if !filepath.IsAbs(rawCwd) {
			return nil, acpInvalidParams("session/new cwd must be absolute")
		}
		cwd, _ := filepath.Abs(rawCwd)
		info, err := os.Stat(cwd)
		if err != nil || !info.IsDir() {
			return nil, acpInvalidParams("session/new cwd does not exist: " + cwd)
		}
		sessionID := uuid.NewString()
		mcpServers := mcpServersParam(params, "mcpServers")
		entry, err := spawnWorker(sessionID, cwd, mcpServers, additionalDirectories)
		if err != nil {
			return nil, err
		}
		response, err := connRequestMap(entry.conn, acpMethodSessionNew, map[string]any{
			"cwd": cwd, "mcpServers": mcpServers, "additionalDirectories": params["additionalDirectories"],
		})
		if err != nil {
			stopWorker(entry)
			supervisorSessionDelete(sessionID)
			return nil, err
		}
		entry.mu.Lock()
		entry.modes = response["modes"]
		entry.configOptions = response["configOptions"]
		modes, configOptions := entry.modes, entry.configOptions
		entry.mu.Unlock()
		if modes == nil {
			modes = nil
		}
		if configOptions == nil {
			configOptions = nil
		}
		return map[string]any{"sessionId": sessionID, "modes": modes, "configOptions": configOptions}, nil
	})

	loadOrResume := func(method string) ACPRequestHandler {
		return func(ctx context.Context, raw json.RawMessage) (any, error) {
			params := decodeParams(raw)
			sessionID := stringParam(params, "sessionId")
			if err := assertACPSessionID(sessionID); err != nil {
				return nil, err
			}
			additionalDirectories := stringSliceParam(params, "additionalDirectories")
			if err := assertAdditionalDirectories(additionalDirectories); err != nil {
				return nil, err
			}
			workersMu.Lock()
			existing := workers[sessionID]
			workersMu.Unlock()
			if existing != nil {
				existing.mu.Lock()
				alive := existing.alive
				modes, configOptions := existing.modes, existing.configOptions
				existing.mu.Unlock()
				if alive {
					return map[string]any{"modes": modes, "configOptions": configOptions}, nil
				}
			}
			cwd, _ := filepath.Abs(stringParam(params, "cwd"))
			mcpServers := mcpServersParam(params, "mcpServers")
			entry, err := spawnWorker(sessionID, cwd, mcpServers, additionalDirectories)
			if err != nil {
				return nil, err
			}
			response, err := connRequestMap(entry.conn, method, map[string]any{
				"sessionId": sessionID, "cwd": cwd, "mcpServers": mcpServers, "additionalDirectories": params["additionalDirectories"],
			})
			if err != nil {
				stopWorker(entry)
				return nil, err
			}
			entry.mu.Lock()
			entry.modes = response["modes"]
			entry.configOptions = response["configOptions"]
			modes, configOptions := entry.modes, entry.configOptions
			entry.mu.Unlock()
			return map[string]any{"modes": modes, "configOptions": configOptions}, nil
		}
	}
	app.OnRequest(acpMethodSessionLoad, loadOrResume(acpMethodSessionLoad))
	app.OnRequest(acpMethodSessionResume, loadOrResume(acpMethodSessionResume))

	app.OnRequest(acpMethodSessionPrompt, func(ctx context.Context, raw json.RawMessage) (any, error) {
		params := decodeParams(raw)
		entry, err := ensureWorker(stringParam(params, "sessionId"))
		if err != nil {
			return nil, err
		}
		entry.mu.Lock()
		if entry.active {
			entry.mu.Unlock()
			return nil, acpInvalidParams("Session already has an active prompt")
		}
		entry.active = true
		entry.mu.Unlock()
		defer func() {
			entry.mu.Lock()
			entry.active = false
			entry.mu.Unlock()
		}()
		var decoded any
		_ = json.Unmarshal(raw, &decoded)
		response, err := entry.conn.Request(ctx, acpMethodSessionPrompt, decoded)
		if err != nil {
			entry.mu.Lock()
			alive := entry.alive
			entry.mu.Unlock()
			if !alive {
				stopWorker(entry)
				return nil, acpInternalError("ACP session worker exited during the prompt")
			}
			return nil, err
		}
		return response, nil
	})

	app.OnNotification(acpMethodSessionCancel, func(ctx context.Context, raw json.RawMessage) {
		params := decodeParams(raw)
		sessionID := stringParam(params, "sessionId")
		workersMu.Lock()
		entry := workers[sessionID]
		workersMu.Unlock()
		if entry == nil {
			return
		}
		entry.mu.Lock()
		alive := entry.alive
		entry.mu.Unlock()
		if !alive {
			return
		}
		var decoded any
		_ = json.Unmarshal(raw, &decoded)
		if err := entry.conn.Notify(context.Background(), acpMethodSessionCancel, decoded); err != nil {
			util.SessionLog.Warn("Could not forward ACP session cancel", map[string]any{"error": err.Error()})
		}
	})

	app.OnRequest(acpMethodSessionSetMode, func(ctx context.Context, raw json.RawMessage) (any, error) {
		params := decodeParams(raw)
		entry, err := ensureWorker(stringParam(params, "sessionId"))
		if err != nil {
			return nil, err
		}
		var decoded any
		_ = json.Unmarshal(raw, &decoded)
		return entry.conn.Request(ctx, acpMethodSessionSetMode, decoded)
	})

	app.OnRequest(acpMethodSessionSetConfigOption, func(ctx context.Context, raw json.RawMessage) (any, error) {
		params := decodeParams(raw)
		entry, err := ensureWorker(stringParam(params, "sessionId"))
		if err != nil {
			return nil, err
		}
		var decoded any
		_ = json.Unmarshal(raw, &decoded)
		return entry.conn.Request(ctx, acpMethodSessionSetConfigOption, decoded)
	})

	app.OnRequest(acpMethodSessionList, func(ctx context.Context, raw json.RawMessage) (any, error) {
		params := decodeParams(raw)
		cwd := stringParam(params, "cwd")
		var sessions []any
		for _, meta := range readSupervisorSessionIndex() {
			if cwd != "" && meta.WorkspaceDirectory != cwd {
				continue
			}
			item := map[string]any{
				"sessionId": meta.SessionID,
				"cwd":       meta.WorkspaceDirectory,
				"title":     meta.Title,
				"updatedAt": meta.UpdatedAt,
			}
			if known, ok := catalog[meta.SessionID]; ok && len(known.additionalDirectories) > 0 {
				item["additionalDirectories"] = known.additionalDirectories
			}
			sessions = append(sessions, item)
		}
		if sessions == nil {
			sessions = []any{}
		}
		return map[string]any{"sessions": sessions}, nil
	})

	app.OnRequest(acpMethodSessionClose, func(ctx context.Context, raw json.RawMessage) (any, error) {
		sessionID := stringParam(decodeParams(raw), "sessionId")
		if err := assertACPSessionID(sessionID); err != nil {
			return nil, err
		}
		workersMu.Lock()
		entry := workers[sessionID]
		workersMu.Unlock()
		if entry != nil {
			stopWorker(entry)
		}
		delete(catalog, sessionID)
		return map[string]any{}, nil
	})

	app.OnRequest(acpMethodSessionDelete, func(ctx context.Context, raw json.RawMessage) (any, error) {
		sessionID := stringParam(decodeParams(raw), "sessionId")
		if err := assertACPSessionID(sessionID); err != nil {
			return nil, err
		}
		workersMu.Lock()
		entry := workers[sessionID]
		workersMu.Unlock()
		if entry != nil {
			stopWorker(entry)
		}
		delete(catalog, sessionID)
		supervisorSessionDelete(sessionID)
		return map[string]any{}, nil
	})

	connection := app.Connect(CreateStdioStream())
	realMu.Lock()
	realConnection = connection
	realMu.Unlock()

	signalCh := make(chan os.Signal, 1)
	signal.Notify(signalCh, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		<-signalCh
		killAll()
		connection.Close()
	}()
	defer signal.Stop(signalCh)
	defer killAll()

	<-connection.Closed()
	workersMu.Lock()
	entries := make([]*acpWorkerEntry, 0, len(workers))
	for _, entry := range workers {
		entries = append(entries, entry)
	}
	workersMu.Unlock()
	for _, entry := range entries {
		stopWorker(entry)
	}
	return nil
}

func connRequestMap(conn *ACPConnection, method string, params map[string]any) (map[string]any, error) {
	value, err := conn.Request(context.Background(), method, params)
	if err != nil {
		return nil, err
	}
	if record, ok := value.(map[string]any); ok {
		return record, nil
	}
	return map[string]any{}, nil
}

var _ = fmt.Sprintf
