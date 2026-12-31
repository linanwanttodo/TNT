// 文件说明：Hub 核心实现，管理会话、客户端连接、消息处理、状态广播与事件序列。
package hub

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/linanwanttodo/TNT/internal/server/bus"
	"github.com/linanwanttodo/TNT/internal/server/e2ee"
	"github.com/linanwanttodo/TNT/internal/server/obs"
	"github.com/linanwanttodo/TNT/internal/server/protocol"
	"github.com/linanwanttodo/TNT/internal/server/store"
)

// Turn 表示会话中的一条消息轮次，包含文本、附件以及助手回合产生的改动信息。
type Turn struct {
	ID          string           `json:"id"`
	Role        string           `json:"role"`
	Text        string           `json:"text"`
	CreatedAt   int64            `json:"createdAt"`
	Attachments []TurnAttachment `json:"attachments,omitempty"`
	// RunTurnID 记录生成该助手回合的运行标识，用于定位回合前快照。
	RunTurnID string `json:"runTurnId,omitempty"`
	// Changes 保存该回合产生的文件改动与统一差异，供前端展示与回退。
	Changes []Change `json:"changes,omitempty"`
}

// Session 表示一个会话：包含基础信息、消息轮次以及父子会话关系。
type Session struct {
	// Preference 保存会话级提示词偏好（模型 / 模式 / 强度等），对应 setPreference 动作。
	Preference   map[string]any `json:"preference,omitempty"`
	ID           string         `json:"id"`
	ParentChatID string         `json:"parentChatId,omitempty"`
	Title        string         `json:"title"`
	Repo         string         `json:"repo"`
	Status       string         `json:"status"`
	Agent        string         `json:"agent"`
	Model        string         `json:"model"`
	// DefaultChat 记录会话的默认聊天 ID。
	DefaultChat string `json:"defaultChat,omitempty"`
	// PendingMessages 保存排队/引导中的消息列表。
	PendingMessages []map[string]any `json:"pendingMessages,omitempty"`
	Turns           []Turn           `json:"turns"`
	UpdatedAt       int64            `json:"updatedAt"`
	IsArchived      bool             `json:"isArchived,omitempty"`
	// IsRead 记录会话是否已读，对应 AHP 的 session/isReadChanged 事件。
	IsRead bool `json:"isRead,omitempty"`
	// DraftPlan 保存会话级的草稿计划开关状态，对应 setDraftPlan 动作。
	DraftPlan bool `json:"draftPlan,omitempty"`
	// AgentExplicit 标记创建会话时是否显式指定了智能体。
	// 仅显式选择时，缺失的提供方二进制才会上报创建失败；未指定时保留模拟回复。
	AgentExplicit bool `json:"-"`
}

// Client 表示一个已连接的 WebSocket 客户端及其订阅的频道集合。
type Client struct {
	conn  *websocket.Conn
	ws    *wsCodec
	send  chan []byte
	done  chan struct{}
	subs  map[string]bool
	email string

	// resync 相关字段用于记录发送队列溢出，由写循环补发重同步通知。
	resyncMu      sync.Mutex
	resyncPending bool
	resyncDropped int
}

// activeRun 记录当前正在执行的回合及其取消函数。
type activeRun struct {
	turnID string
	cancel context.CancelFunc
}

// loggedEvent 是带序列号与频道归属的事件日志条目。
type loggedEvent struct {
	Seq     int64          `json:"seq"`
	Channel string         `json:"channel,omitempty"`
	Event   protocol.Event `json:"event"`
}

// Hub 管理全部会话、客户端连接、运行中的回合、检查点与事件日志。
type Hub struct {
	mu       sync.Mutex
	sessions map[string]*Session
	order    []string
	clients  map[*Client]bool
	// channels 按频道维护订阅者集合，广播时只遍历目标频道订阅者。
	channels     map[string]map[*Client]struct{}
	nextID       int
	runs         map[string]*activeRun
	pendingInput map[string]map[string]any
	acpSessions  map[string]string
	checkpoints  map[string][]*Checkpoint
	// turnBaselines 保存每个进行中回合开始前的工作区文件哈希。
	turnBaselines map[string]map[string]string
	// attachments 保存附件 ID 到元数据记录的映射。
	attachments map[string]*AttachmentRecord
	// attachmentStore 是附件二进制内容的存储适配器（本地文件系统或 S3）。
	attachmentStore attachmentStorage

	dataDir      string
	statePath    string
	workspaceDir string
	// db 是持久化会话状态的 SQLite 存储连接。
	db store.Repository

	serverSeq int64
	eventLog  []loggedEvent

	// 会话状态持久化的版本与串行化保护，持久化 IO 不持有 h.mu。
	stateVersion     uint64
	persistedVersion uint64
	persistMu        sync.Mutex

	// 小帧合并（chat/delta 等）的待发送批次。
	deltaMu    sync.Mutex
	deltas     map[deltaKey]*deltaBatch
	deltaOrder uint64

	tokenValidator func(token string) bool
	eventHook      func(ev protocol.Event)
	// quotaChecker 在创建会话或发送消息前校验用户配额。
	quotaChecker func(email string) *protocol.Error

	// e2eeMu 保护主机 Noise 静态密钥与“强制加密”机器设置。
	e2eeMu            sync.RWMutex
	hostKey           e2ee.KeyPair
	requireEncryption bool
	// envRequireEncryption 由 BAREZEN_REQUIRE_ENCRYPTION 设置，为真时始终强制加密且不受持久化开关影响。
	envRequireEncryption bool

	// instanceID 是当前实例的唯一标识，用于总线事件去重与路由键取值。
	instanceID string
	// 以下字段仅在启用共享总线时生效，未启用时保持 nil 或零值。
	bus            bus.Bus
	busCancel      context.CancelFunc
	ownedRoutes    map[string]bool
	presenceTTL    time.Duration
	routeTTL       time.Duration
	heartbeatEvery time.Duration
}

// maxEventLog 限制内存中保留的事件日志条数。
const maxEventLog = 500

// 单条普通 WebSocket 消息的最大字节数，超过后返回 JSON-RPC 错误。
const maxWSMessageBytes = 256 * 1024

// 读取层的硬上限，用于容忍附件消息的 base64 负载并防止内存被无限占用。
const maxWSReadLimit = 32 * 1024 * 1024

// 单条 WebSocket 消息的写入超时，避免慢客户端无限期阻塞写循环。
const wsWriteTimeout = 10 * time.Second

// dataDir 返回数据目录，优先使用 BAREZEN_DATA_DIR，缺省为 data。
func dataDir() string {
	if v := os.Getenv("BAREZEN_DATA_DIR"); v != "" {
		return v
	}
	return "data"
}

// New 创建并初始化 Hub，包括打开 SQLite 存储、加载会话与附件元数据。
func New() *Hub {
	h := &Hub{
		sessions:       map[string]*Session{},
		clients:        map[*Client]bool{},
		channels:       map[string]map[*Client]struct{}{},
		deltas:         map[deltaKey]*deltaBatch{},
		runs:           map[string]*activeRun{},
		pendingInput:   map[string]map[string]any{},
		acpSessions:    map[string]string{},
		checkpoints:    map[string][]*Checkpoint{},
		turnBaselines:  map[string]map[string]string{},
		attachments:    map[string]*AttachmentRecord{},
		ownedRoutes:    map[string]bool{},
		dataDir:        dataDir(),
		presenceTTL:    30 * time.Second,
		routeTTL:       60 * time.Second,
		heartbeatEvery: 10 * time.Second,
	}
	h.instanceID = newInstanceID()
	// 根据 BAREZEN_S3_* 环境变量选择对象存储，未配置时使用本地 data/attachments。
	h.attachmentStore = newAttachmentStorage(h.dataDir)
	h.statePath = filepath.Join(h.dataDir, "sessions.json")
	if v := os.Getenv("BAREZEN_WORKSPACE_DIR"); v != "" {
		h.workspaceDir = v
	} else {
		h.workspaceDir = filepath.Join(h.dataDir, "workspace")
	}
	_ = os.MkdirAll(h.workspaceDir, 0o755)
	// 环境变量可在部署层强制加密，优先级高于 e2ee.json 中的持久化开关。
	h.envRequireEncryption = requireEncryptionFromEnv()
	// 加载或生成主机 Noise 静态密钥以及按机器保存的强制加密设置。
	h.loadE2EEState()

	// 打开 SQLite 存储并自动执行迁移与旧数据导入。
	if db, err := store.Open(h.dataDir); err != nil {
		Logf("hub: open store: %v", err)
	} else {
		h.db = db
	}

	h.load()
	// 加载已持久化的附件元数据索引。
	h.loadAttachments()
	if len(h.sessions) == 0 {
		h.seed()
	}
	// 配置了 BAREZEN_REDIS_ADDR 时启用跨实例共享总线；未配置时保持单进程内存行为。
	if addr := strings.TrimSpace(os.Getenv("BAREZEN_REDIS_ADDR")); addr != "" {
		rb, err := bus.NewRedis(addr)
		if err != nil {
			Logf("hub: redis bus disabled: %v", err)
		} else {
			h.AttachBus(rb)
			Logf("hub: redis bus enabled at %s", addr)
		}
	}
	return h
}

func (h *Hub) seed() {
	now := time.Now().UnixMilli()
	for _, s := range []struct{ id, title, repo, status, agent, model string }{
		{"s-1", "Java EE 课程设计提交历史与版本标签", "demo", "idle", "claude-code", "claude-opus-5-5"},
		{"s-2", "Greet the user", "demo", "idle", "codex", "gpt-6-1-sol"},
		{"s-3", "Fix payment flow bug", "petclinic", "running", "claude-code", "claude-opus-5-5"},
		{"s-4", "Build inbox filter chips", "mobile-app", "waiting_for_input", "claude-code", "claude-sonnet-5-5"},
	} {
		h.sessions[s.id] = &Session{ID: s.id, Title: s.title, Repo: s.repo, Status: s.status, Agent: s.agent, Model: s.model, UpdatedAt: now, Turns: []Turn{
			{ID: s.id + "-t1", Role: "user", Text: "Describe the current state of " + s.title + ".", CreatedAt: now - 60_000},
			{ID: s.id + "-t2", Role: "assistant", Text: "I'm ready. Send a message to start a new turn.", CreatedAt: now - 30_000},
		}}
		h.order = append(h.order, s.id)
		h.nextID = 4
	}
	h.mu.Lock()
	snap := h.snapshotLocked()
	h.mu.Unlock()
	h.persist(snap)
}

// SetTokenValidator 配置 authenticate 方法使用的账号存储令牌校验函数。
func (h *Hub) SetTokenValidator(fn func(token string) bool) {
	h.mu.Lock()
	h.tokenValidator = fn
	h.mu.Unlock()
}

// SetEventHook 注册每次广播事件时都会调用的回调函数。
func (h *Hub) SetEventHook(fn func(ev protocol.Event)) {
	h.mu.Lock()
	h.eventHook = fn
	h.mu.Unlock()
}

// SetQuotaChecker 注册用户配额校验函数，用于在创建会话和发送消息时拦截超额请求。
func (h *Hub) SetQuotaChecker(fn func(email string) *protocol.Error) {
	h.mu.Lock()
	h.quotaChecker = fn
	h.mu.Unlock()
}

// checkQuota 对当前连接用户执行配额校验，未登录或未配置校验器时直接放行。
func (h *Hub) checkQuota(c *Client) *protocol.Error {
	if c.email == "" {
		return nil
	}
	h.mu.Lock()
	fn := h.quotaChecker
	h.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(c.email)
}

func (h *Hub) serveWs(conn *websocket.Conn, email string) {
	// 先设置读取硬上限，避免超大负载占满内存导致进程崩溃。
	conn.SetReadLimit(maxWSReadLimit)
	// 预读首帧：识别 Noise XX 握手并升级为加密通道；强制加密时拒绝明文连接。
	codec, first, err := h.acceptWS(conn)
	if err != nil {
		log.Printf("ws: 拒绝连接: %v", err)
		_ = conn.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.ClosePolicyViolation, "e2ee required"),
			time.Now().Add(time.Second))
		_ = conn.Close()
		return
	}
	c := newClient(conn, email)
	c.ws = codec
	h.addClient(c)
	// 启用共享总线时登记当前用户在本实例的在线状态键。
	h.trackPresence(email)
	// 累计已建立的 WebSocket 连接数。
	obs.AddWSConnection()
	go c.writeLoop()
	defer func() {
		h.removeClient(c)
		// 本地不再有该用户的连接时移除本实例的在线状态键。
		h.trackPresence(email)
		// 关闭 done 通知写循环退出，避免 WebSocket 断开后 writeLoop goroutine 泄漏。
		close(c.done)
		conn.Close()
	}()
	for {
		var data []byte
		if first != nil {
			data, first = first, nil
		} else {
			var err error
			data, err = codec.readMessage()
			if err != nil {
				if errors.Is(err, websocket.ErrReadLimit) {
					log.Printf("ws: 消息超过 %d 字节硬上限，连接已关闭", maxWSReadLimit)
				} else if errors.Is(err, e2ee.ErrDecrypt) {
					log.Printf("ws: 端到端加密帧解密失败，连接已关闭")
				}
				return
			}
		}
		var req protocol.Request
		if err := json.Unmarshal(data, &req); err != nil {
			// 超限且无法解析的消息同样按过大负载拒绝。
			if len(data) > maxWSMessageBytes {
				c.reply(protocol.Response{JSONRPC: "2.0", Error: &protocol.Error{Code: protocol.ErrInvalidRequest, Message: "payload too large"}})
				continue
			}
			c.reply(protocol.Response{JSONRPC: "2.0", Error: &protocol.Error{Code: protocol.ErrParseError, Message: "invalid json"}})
			continue
		}
		// 普通消息超过 256KB 直接返回错误；仅携带附件的请求允许更大的负载。
		if len(data) > maxWSMessageBytes && !requestCarriesAttachments(req) {
			c.reply(protocol.Response{ID: req.ID, JSONRPC: "2.0", Error: &protocol.Error{Code: protocol.ErrInvalidRequest, Message: "payload too large"}})
			continue
		}
		h.handle(c, req)
	}
}

// ActiveTurns 返回当前正在执行的回合数量。
func (h *Hub) ActiveTurns() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.runs)
}

// WaitActiveTurns 等待所有进行中的回合结束，直到全部结束或 ctx 取消/超时。
func (h *Hub) WaitActiveTurns(ctx context.Context) error {
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		if h.ActiveTurns() == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

// CancelActiveTurns 取消全部进行中的回合，返回取消的回合数量。
func (h *Hub) CancelActiveTurns() int {
	h.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(h.runs))
	for _, run := range h.runs {
		if run.cancel != nil {
			cancels = append(cancels, run.cancel)
		}
	}
	h.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	return len(cancels)
}

// CloseClients 向所有在线客户端发送关闭帧并关闭底层连接，返回受影响的连接数。
func (h *Hub) CloseClients() int {
	h.mu.Lock()
	clients := make([]*Client, 0, len(h.clients))
	for c := range h.clients {
		clients = append(clients, c)
	}
	h.mu.Unlock()
	for _, c := range clients {
		_ = c.conn.WriteControl(websocket.CloseMessage,
			websocket.FormatCloseMessage(websocket.CloseGoingAway, "server shutting down"),
			time.Now().Add(time.Second))
		_ = c.conn.Close()
	}
	return len(clients)
}

func (c *Client) writeLoop() {
	for {
		select {
		case <-c.done:
			return
		case msg := <-c.send:
			// 每条消息写入前刷新写超时，超时即退出写循环并关闭连接。
			_ = c.conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
			if err := c.ws.writeMessage(msg); err != nil {
				return
			}
			// 队列曾溢出时补发一次重同步通知，提示客户端调用 reconnect 补齐事件。
			if dropped, ok := c.takeResync(); ok {
				if err := c.ws.writeMessage(resyncFrame(dropped)); err != nil {
					return
				}
			}
		}
	}
}

func (c *Client) reply(resp protocol.Response) {
	resp.JSONRPC = "2.0"
	b, _ := json.Marshal(resp)
	c.enqueue(b)
}

func eventChannel(ev protocol.Event) string {
	if v, ok := ev.Params["chat"].(string); ok && v != "" {
		return protocol.ChannelChat + v
	}
	if v, ok := ev.Params["session"].(string); ok && v != "" {
		return protocol.ChannelSession + v
	}
	return protocol.ChannelRoot
}

func (h *Hub) handle(c *Client, req protocol.Request) {
	switch req.Method {
	case protocol.MethodInitialize:
		result := map[string]any{
			"protocolVersion": protocol.ProtocolVersion,
			"serverInfo":      map[string]any{"name": "tnt", "version": "0.2.0"},
			"snapshots":       []any{},
		}
		if c.email != "" {
			result["authenticated"] = true
			result["email"] = c.email
		}
		// 返回配置快照并广播配置与终端列表变更，便于客户端对齐根状态。
		cfg := map[string]any{
			"protocolVersion": protocol.ProtocolVersion,
			"workspace":       h.workspaceDir,
			"agents":          Agents(),
			"skills":          ListSkills(h.workspaceDir),
		}
		result["config"] = cfg
		c.reply(protocol.Response{ID: req.ID, Result: result})
		h.broadcast(protocol.EventMessage("root/configChanged", map[string]any{"config": cfg, "replace": true}))
		h.broadcast(protocol.EventMessage("root/terminalsChanged", map[string]any{"terminals": []any{}}))
		h.broadcast(protocol.EventMessage("session/serverToolsChanged", map[string]any{"tools": []any{}}))
	case protocol.MethodReconnect:
		h.reconnect(c, req)
	case protocol.MethodAuthenticate:
		h.authenticate(c, req)
	case protocol.MethodPing:
		c.reply(protocol.Response{ID: req.ID, Result: map[string]any{}})
	case protocol.MethodListSessions:
		parentChatID := firstNonEmptyParam(req.Params, "parentChatId", "parentId", "parent", "chat", "session")
		h.mu.Lock()
		items := make([]*Session, 0, len(h.order))
		for _, id := range h.order {
			s := h.sessions[id]
			if s == nil {
				continue
			}
			// 指定父会话时仅返回其子会话，否则仅返回顶层会话
			if parentChatID != "" {
				if s.ParentChatID != parentChatID {
					continue
				}
			} else if s.ParentChatID != "" {
				continue
			}
			items = append(items, s)
		}
		h.mu.Unlock()
		c.reply(protocol.Response{ID: req.ID, Result: map[string]any{"items": toWireSessions(items)}})
	case protocol.MethodSearchSessions:
		q := firstNonEmptyParam(req.Params, "q", "query")
		c.reply(protocol.Response{ID: req.ID, Result: map[string]any{"query": q, "items": h.SearchSessions(q)}})
	case protocol.MethodCreateSession:
		h.createSession(c, req)
	case protocol.MethodDisposeSession:
		h.disposeSession(c, req)
	case protocol.MethodSubscribe:
		ch, _ := req.Params["channel"].(string)
		h.subscribeChannel(c, ch)
		var result map[string]any = map[string]any{}
		if id := channelSessionID(ch); id != "" {
			h.mu.Lock()
			s := h.sessions[id]
			var turns []Turn
			if s != nil {
				turns = s.Turns
			}
			h.mu.Unlock()
			if s != nil {
				// 订阅本地会话时刷新其路由键，标记该会话由当前实例承载。
				h.touchRoute(id)
				result["snapshot"] = map[string]any{"turns": toWireTurns(turns), "turnsNextCursor": ""}
			}
		}
		c.reply(protocol.Response{ID: req.ID, Result: result})
	case protocol.MethodUnsubscribe:
		ch, _ := req.Params["channel"].(string)
		h.unsubscribeChannel(c, ch)
		c.reply(protocol.Response{ID: req.ID, Result: map[string]any{}})
	case protocol.MethodFetchTurns:
		h.fetchTurns(c, req)
	case protocol.MethodResourceRead:
		h.resourceRead(c, req)
	case protocol.MethodResourceWrite:
		h.resourceWrite(c, req)
	case protocol.MethodResourceDelete:
		h.resourceDelete(c, req)
	case protocol.MethodDisposeTerminal:
		h.disposeTerminal(c, req)
	case protocol.MethodResourceRequest:
		h.resourceRequest(c, req)
	case protocol.MethodResourceList:
		h.resourceList(c, req)
	case protocol.MethodResourceCopy:
		h.resourceCopy(c, req)
	case protocol.MethodResourceMove:
		h.resourceMove(c, req)
	case protocol.MethodDispatchAction:
		h.dispatch(c, req)
	default:
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrMethodNotFound, Message: "Method not found: " + req.Method}})
	}
}

func channelSessionID(ch string) string {
	for _, p := range []string{protocol.ChannelChat, protocol.ChannelSession} {
		if len(ch) > len(p) && ch[:len(p)] == p {
			return ch[len(p):]
		}
	}
	return ""
}

func (h *Hub) fetchTurns(c *Client, req protocol.Request) {
	ch, _ := req.Params["channel"].(string)
	id := channelSessionID(ch)
	if id == "" {
		id = ch
	}
	h.mu.Lock()
	s := h.sessions[id]
	var turns []Turn
	if s != nil {
		turns = s.Turns
	}
	h.mu.Unlock()
	if s != nil {
		wire := toWireTurns(turns)
		h.broadcast(protocol.EventMessage("chat/turnsLoaded", map[string]any{"chat": id, "turns": wire, "turnsNextCursor": ""}))
		c.reply(protocol.Response{ID: req.ID, Result: map[string]any{"turns": wire, "turnsNextCursor": ""}})
	} else {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrChannelUnknown, Message: "unknown channel"}})
	}
}

func (h *Hub) createSession(c *Client, req protocol.Request) {
	// 创建会话前先校验用户当日配额。
	if qerr := h.checkQuota(c); qerr != nil {
		c.reply(protocol.Response{ID: req.ID, Error: qerr})
		return
	}
	prompt, _ := req.Params["prompt"].(string)
	repo, _ := req.Params["repo"].(string)
	agentID, _ := req.Params["agentId"].(string)
	if agentID == "" {
		agentID, _ = req.Params["agent"].(string)
	}
	modelID, _ := req.Params["modelId"].(string)
	if modelID == "" {
		modelID, _ = req.Params["model"].(string)
	}
	parentChatID := firstNonEmptyParam(req.Params, "parentChatId", "parentId", "parent")
	// 客户端可显式指定激活工作区，路径存在且为目录时切换会话运行的工作目录。
	if workspace, _ := req.Params["workspace"].(string); strings.TrimSpace(workspace) != "" {
		if info, err := os.Stat(strings.TrimSpace(workspace)); err == nil && info.IsDir() {
			h.SetWorkspaceDir(strings.TrimSpace(workspace))
		}
	}
	// 指定了父会话但父会话不存在时返回错误
	if parentChatID != "" {
		h.mu.Lock()
		parentExists := h.sessions[parentChatID] != nil
		h.mu.Unlock()
		if !parentExists {
			c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrSessionNotFound, Message: "parent session not found"}})
			return
		}
	}
	s := h.createSessionRecord(prompt, repo, agentID, modelID, parentChatID)
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{"session": toWireSession(s)}})
}

func (h *Hub) createSessionRecord(prompt, repo, agentID, modelID, parentChatID string) *Session {
	h.mu.Lock()
	h.nextID++
	id := fmt.Sprintf("s-%d", h.nextID)
	for h.sessions[id] != nil {
		h.nextID++
		id = fmt.Sprintf("s-%d", h.nextID)
	}
	title := "New task"
	if prompt != "" {
		title = prompt
		if len([]rune(title)) > 48 {
			title = string([]rune(title)[:48]) + "…"
		}
	}
	if repo == "" {
		repo = "demo"
	}
	// 记录调用方是否显式选择了智能体，供运行器决定失败还是模拟回复。
	explicit := strings.TrimSpace(agentID) != ""
	agentID, modelID = ResolveAgentModel(agentID, modelID)
	s := &Session{ID: id, ParentChatID: parentChatID, Title: title, Repo: repo, Status: "idle", Agent: agentID, Model: modelID, UpdatedAt: time.Now().UnixMilli(), Turns: []Turn{}, AgentExplicit: explicit}
	h.sessions[id] = s
	h.order = append([]string{id}, h.order...)
	snap := h.snapshotLocked()
	h.mu.Unlock()
	// 新建会话立即登记路由键，便于其他实例定位其承载实例。
	h.touchRoute(id)
	h.persist(snap)
	ws := toWireSession(s)
	// 子会话不进入顶层会话列表，而是通过父频道通知 subagent/started
	if parentChatID != "" {
		h.emitSubagent("subagent/started", parentChatID, s, map[string]any{"sessionId": s.ID})
		return s
	}
	h.broadcast(protocol.EventMessage("sessionAdded", map[string]any{"channel": protocol.ChannelRoot, "session": ws, "summary": ws}))
	h.broadcast(protocol.EventMessage("sessionSummaryChanged", map[string]any{"channel": protocol.ChannelRoot, "session": ws, "summary": ws}))
	// 会话就绪与默认聊天追加事件，供客户端渲染首个聊天面板。
	h.broadcast(protocol.EventMessage("session/ready", map[string]any{"session": s.ID, "chat": s.ID}))
	h.broadcast(protocol.EventMessage("session/chatAdded", map[string]any{"session": s.ID, "summary": ws}))
	// 通知已连接客户端重新读取智能体与配置目录。
	h.broadcast(protocol.EventMessage("root/agentsChanged", map[string]any{"agents": Agents()}))
	return s
}

var (
	errSessionNotFound = errors.New("session not found")
	errTurnInProgress  = errors.New("turn already in progress")
)

// CreateSessionAndPrompt 创建一个新会话并以给定提示词启动回合，
// 是服务端定时调度执行智能体提示词的入口。
func (h *Hub) CreateSessionAndPrompt(repo, prompt string) (string, error) {
	if strings.TrimSpace(prompt) == "" {
		return "", errors.New("prompt is required")
	}
	s := h.createSessionRecord(prompt, repo, "", "", "")
	if _, err := h.startTurn(s.ID, prompt); err != nil {
		return s.ID, err
	}
	return s.ID, nil
}

func (h *Hub) disposeSession(c *Client, req protocol.Request) {
	id, _ := req.Params["session"].(string)
	if id == "" {
		id, _ = req.Params["sessionId"].(string)
	}
	if id == "" {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrInvalidRequest, Message: "missing session"}})
		return
	}
	if _, ok := h.DeleteSession(id); !ok {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrSessionNotFound, Message: "session not found"}})
		return
	}
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{}})
}

// DeleteSession 删除指定会话及其子会话，取消运行中的回合并广播 sessionRemoved 事件。
// 会话不存在时返回 false；成功时返回被删除的全部会话 ID。
func (h *Hub) DeleteSession(id string) ([]string, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, false
	}
	h.mu.Lock()
	if h.sessions[id] == nil {
		h.mu.Unlock()
		return nil, false
	}
	removed := h.snapshotSessionLocked(id)
	removeIDs := map[string]bool{id: true}
	// 父会话被删除时一并删除其子会话，避免残留孤儿会话
	for childID, child := range h.sessions {
		if child.ParentChatID == id {
			removeIDs[childID] = true
		}
	}
	order := make([]string, 0, len(h.order))
	for _, o := range h.order {
		if !removeIDs[o] {
			order = append(order, o)
		}
	}
	h.order = order
	for rid := range removeIDs {
		delete(h.sessions, rid)
		if run := h.runs[rid]; run != nil {
			run.cancel()
			delete(h.runs, rid)
		}
		delete(h.pendingInput, rid)
	}
	snap := h.snapshotLocked()
	h.mu.Unlock()
	h.persist(snap)
	h.notifySubagent(removed, true)
	ids := make([]string, 0, len(removeIDs))
	for rid := range removeIDs {
		ids = append(ids, rid)
	}
	sort.Strings(ids)
	for _, rid := range ids {
		// 同时携带 session 与 sessionId，兼容新旧前端的事件字段读取方式。
		h.broadcast(protocol.EventMessage("sessionRemoved", map[string]any{"session": rid, "sessionId": rid}))
		h.broadcast(protocol.EventMessage("session/chatRemoved", map[string]any{"session": rid, "chat": rid}))
		h.broadcast(protocol.EventMessage("changeset/cleared", map[string]any{"chat": rid}))
		h.dropRoute(rid)
	}
	return ids, true
}

func (h *Hub) authenticate(c *Client, req protocol.Request) {
	token, _ := req.Params["token"].(string)
	if token == "" {
		token, _ = req.Params["accessToken"].(string)
	}
	h.mu.Lock()
	validator := h.tokenValidator
	h.mu.Unlock()
	if token == "" || validator == nil || !validator(token) {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrAuthRequired, Message: "authentication required"}})
		return
	}
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{"authenticated": true}})
}

func (h *Hub) reconnect(c *Client, req protocol.Request) {
	// 先把尚未合并完成的小帧写入事件日志，保证重连补发不丢事件。
	h.flushAllDeltas()
	since := numberParam(req.Params, "serverSeq")
	channels := stringSliceParam(req.Params, "channels")
	if len(channels) == 0 {
		channels = stringSliceParam(req.Params, "subscriptions")
	}
	h.mu.Lock()
	current := h.serverSeq
	actions := make([]map[string]any, 0)
	for _, e := range h.eventLog {
		if e.Seq > since {
			actions = append(actions, map[string]any{
				"seq":     e.Seq,
				"channel": e.Channel,
				"event":   e.Event,
			})
		}
	}
	gap := since > 0 && len(h.eventLog) > 0 && since < h.eventLog[0].Seq-1
	missing := make([]string, 0)
	for _, ch := range channels {
		known := true
		if id := channelSessionID(ch); id != "" {
			known = h.sessions[id] != nil
		} else if ch == protocol.ChannelRoot {
			known = true
		} else {
			known = false
		}
		if gap || !known {
			missing = append(missing, ch)
		}
	}
	h.mu.Unlock()
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{
		"actions":   actions,
		"missing":   missing,
		"serverSeq": current,
	}})
}

func numberParam(params map[string]any, key string) int64 {
	switch v := params[key].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	case json.Number:
		n, _ := v.Int64()
		return n
	}
	return 0
}

func stringSliceParam(params map[string]any, key string) []string {
	raw, ok := params[key].([]any)
	if !ok {
		if ss, ok := params[key].([]string); ok {
			return ss
		}
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		if s, ok := v.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

func (h *Hub) dispatch(c *Client, req protocol.Request) {
	ch, _ := req.Params["channel"].(string)
	action, _ := req.Params["action"].(map[string]any)
	kind, _ := action["type"].(string)
	if kind == "" {
		if k, ok := action["kind"].(string); ok {
			kind = k
		}
	}
	chatID := channelSessionID(ch)
	if chatID == "" {
		chatID, _ = req.Params["session"].(string)
	}
	switch kind {
	case "sendMessage", "startTurn", "prompt", "sendPrompt":
		h.actionSendMessage(c, req, chatID, ch, action)
	case "stopTurn", "cancelTurn", "cancel":
		h.actionCancel(c, req, chatID, action)
	case "rename":
		h.actionRename(c, req, chatID, action)
	case "setArchived", "setListedArchived":
		h.actionSetArchived(c, req, chatID, action)
	case "completeInput":
		h.actionCompleteInput(c, req, chatID, action)
	case "requestInput":
		h.actionRequestInput(c, req, chatID, action)
	case "confirm":
		h.actionConfirm(c, req, chatID, action)
	case "rewind":
		h.actionRewind(c, req, chatID, action)
	case "setRead", "markRead", "markUnread":
		h.actionSetRead(c, req, chatID, action, kind)
	case "setPreference", "setSessionPreference", "configure":
		h.actionSetPreference(c, req, chatID, action)
	case "markDone":
		h.actionSetArchivedFlag(c, req, chatID, true)
	case "reopen", "reopenSession":
		h.actionSetArchivedFlag(c, req, chatID, false)
	case "setDraftPlan":
		h.actionSetDraftPlan(c, req, chatID, action)
	case "stopAsyncTask":
		h.actionStopAsyncTask(c, req, chatID, action)
	case "queueMessage", "setPendingMessage":
		h.actionQueueMessage(c, req, chatID, action)
	case "removePendingMessage":
		h.actionRemovePendingMessage(c, req, chatID, action)
	case "reorderQueue":
		h.actionReorderQueue(c, req, chatID, action)
	case "setBackgroundWork":
		h.actionBackgroundWork(c, req, chatID, action, false)
	case "removeBackgroundWork":
		h.actionBackgroundWork(c, req, chatID, action, true)
	case "setWorkingDirectory":
		h.actionWorkingDirectory(c, req, chatID, action, "set")
	case "removeWorkingDirectory":
		h.actionWorkingDirectory(c, req, chatID, action, "remove")
	case "replaceWorkingDirectory":
		h.actionWorkingDirectory(c, req, chatID, action, "replace")
	case "updateCustomization":
		h.actionCustomization(c, req, chatID, action, "update")
	case "removeCustomization":
		h.actionCustomization(c, req, chatID, action, "remove")
	case "toggleCustomization":
		h.actionCustomization(c, req, chatID, action, "toggle")
	case "setCustomizations":
		h.actionCustomization(c, req, chatID, action, "set")
	case "startMcpServer", "stopMcpServer", "backgroundMcpServer", "setMcpServerState":
		mcpKind := map[string]string{"startMcpServer": "start", "stopMcpServer": "stop", "backgroundMcpServer": "background"}[kind]
		h.actionMcpServer(c, req, chatID, action, mcpKind)
	case "setDefaultChat":
		h.actionSetDefaultChat(c, req, chatID, action)
	case "setActiveClient":
		h.actionActiveClient(c, req, chatID, action, false)
	case "removeActiveClient":
		h.actionActiveClient(c, req, chatID, action, true)
	case "setAnnotation":
		h.actionAnnotations(c, req, chatID, action, "set")
	case "updateAnnotation":
		h.actionAnnotations(c, req, chatID, action, "update")
	case "removeAnnotation":
		h.actionAnnotations(c, req, chatID, action, "remove")
	case "setAnnotationEntry":
		h.actionAnnotations(c, req, chatID, action, "entrySet")
	case "removeAnnotationEntry":
		h.actionAnnotations(c, req, chatID, action, "entryDrop")
	case "setCanvasState":
		h.actionCanvasState(c, req, chatID, action)
	case "skillList", "listSkills":
		h.broadcast(protocol.EventMessage("session/serverToolsChanged", map[string]any{"skills": ListSkills(h.workspaceDir)}))
		c.reply(protocol.Response{ID: req.ID, Result: map[string]any{"skills": ListSkills(h.workspaceDir)}})
	case "setDraft", "saveDraft":
		h.broadcast(protocol.EventMessage("chat/draftChanged", map[string]any{"chat": chatID, "draft": action["draft"]}))
		c.reply(protocol.Response{ID: req.ID, Result: map[string]any{}})
	case "resumeTurn", "setMovable":
		h.broadcast(protocol.EventMessage("chat/turnResume", map[string]any{"chat": chatID, "turnId": action["turnId"]}))
		h.broadcast(protocol.EventMessage("chat/movableChanged", map[string]any{"chat": chatID, "movable": action["movable"]}))
		c.reply(protocol.Response{ID: req.ID, Result: map[string]any{}})
	case "setCanvases":
		h.broadcast(protocol.EventMessage("chat/canvasesChanged", map[string]any{"chat": chatID, "canvases": action["canvases"]}))
		c.reply(protocol.Response{ID: req.ID, Result: map[string]any{}})
	default:
		c.reply(protocol.Response{ID: req.ID, Result: map[string]any{}})
	}
}

func (h *Hub) actionSendMessage(c *Client, req protocol.Request, chatID, ch string, action map[string]any) {
	// 发送消息前先校验用户当日配额。
	if qerr := h.checkQuota(c); qerr != nil {
		c.reply(protocol.Response{ID: req.ID, Error: qerr})
		return
	}
	text, _ := action["text"].(string)
	if text == "" {
		text, _ = action["message"].(string)
	}
	// 先校验并暂存附件，超限或 MIME 不允许时直接拒绝请求。
	staged, err := stageIncomingAttachments(action["attachments"])
	if err != nil {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrInvalidRequest, Message: err.Error()}})
		return
	}
	if chatID == "" || (text == "" && len(staged) == 0) {
		c.reply(protocol.Response{ID: req.ID, Result: map[string]any{}})
		return
	}
	// 校验目标会话是否存在，避免把附件写到未知会话目录。
	h.mu.Lock()
	sessionExists := h.sessions[chatID] != nil
	h.mu.Unlock()
	if !sessionExists {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrChannelUnknown, Message: "unknown session"}})
		return
	}
	// 将附件落盘并生成描述信息。
	attachments, err := h.storeAttachments(chatID, staged)
	if err != nil {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrInternalError, Message: "failed to store attachments"}})
		return
	}
	turn, err := h.prepareTurn(chatID, text, attachments...)
	if err != nil {
		switch {
		case errors.Is(err, errSessionNotFound):
			c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrChannelUnknown, Message: "unknown session"}})
		case errors.Is(err, errTurnInProgress):
			c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrTurnInProgress, Message: "turn already in progress"}})
		default:
			c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrInvalidRequest, Message: err.Error()}})
		}
		return
	}
	// 先回复 RPC 再发送回合事件，避免等待响应的客户端错过同一连接上的事件。
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{"attachments": attachments}})
	h.launchTurn(turn, text, attachments)
}

type pendingTurn struct {
	chatID    string
	turnID    string
	turnIndex int
	startedAt int64
	ctx       context.Context
}

func (h *Hub) startTurn(chatID, text string) (string, error) {
	turn, err := h.prepareTurn(chatID, text)
	if err != nil {
		return "", err
	}
	h.launchTurn(turn, text, nil)
	return turn.turnID, nil
}

func (h *Hub) prepareTurn(chatID, text string, attachments ...TurnAttachment) (pendingTurn, error) {
	if chatID == "" || (text == "" && len(attachments) == 0) {
		return pendingTurn{}, errors.New("missing session or text")
	}
	h.mu.Lock()
	s := h.sessions[chatID]
	if s == nil {
		h.mu.Unlock()
		return pendingTurn{}, errSessionNotFound
	}
	if h.runs[chatID] != nil {
		h.mu.Unlock()
		return pendingTurn{}, errTurnInProgress
	}
	now := time.Now().UnixMilli()
	userTurn := Turn{ID: fmt.Sprintf("%s-t%d", chatID, len(s.Turns)+1), Role: "user", Text: text, CreatedAt: now, Attachments: attachments}
	s.Turns = append(s.Turns, userTurn)
	s.Status = "running"
	s.UpdatedAt = now
	turnID := fmt.Sprintf("turn-%d", now)
	turnIndex := len(s.Turns)
	ctx, cancel := context.WithCancel(context.Background())
	h.runs[chatID] = &activeRun{turnID: turnID, cancel: cancel}
	snap := h.snapshotLocked()
	child := h.snapshotSessionLocked(chatID)
	h.mu.Unlock()
	h.persist(snap)
	h.notifySubagent(child, false)
	// 回合准备成功并登记运行标记后计入开始次数。
	obs.AddTurnStarted()
	return pendingTurn{chatID: chatID, turnID: turnID, turnIndex: turnIndex, startedAt: now, ctx: ctx}, nil
}

func (h *Hub) launchTurn(turn pendingTurn, text string, attachments []TurnAttachment) {
	message := map[string]any{"text": text}
	if len(attachments) > 0 {
		message["attachments"] = attachments
	}
	// 在广播回合开始前记录工作区基线，确保捕获的是编辑前状态。
	h.beginTurnSnapshot(turn.turnID)
	h.broadcast(protocol.EventMessage("chat/turnStarted", map[string]any{"chat": turn.chatID, "turnId": turn.turnID, "startedAt": turn.startedAt, "message": message}))
	h.broadcast(protocol.EventMessage("session/activityChanged", map[string]any{"session": turn.chatID, "activity": "running"}))
	h.broadcast(protocol.EventMessage("chat/activityChanged", map[string]any{"chat": turn.chatID, "activity": "running"}))
	h.broadcast(protocol.EventMessage("root/activeSessionsChanged", map[string]any{"activeSessions": []string{turn.chatID}}))
	go h.runTurn(turn.ctx, turn.chatID, turn.turnID, turn.turnIndex, text)
}

func (h *Hub) actionCancel(c *Client, req protocol.Request, chatID string, action map[string]any) {
	var turnID string
	var duration int64
	if chatID != "" {
		h.mu.Lock()
		s := h.sessions[chatID]
		if s != nil {
			s.Status = "idle"
			s.UpdatedAt = time.Now().UnixMilli()
		}
		if run := h.runs[chatID]; run != nil {
			turnID = run.turnID
			run.cancel()
		}
		snap := h.snapshotLocked()
		child := h.snapshotSessionLocked(chatID)
		h.mu.Unlock()
		h.persist(snap)
		h.notifySubagent(child, true)
		if turnID == "" {
			turnID, _ = action["turnId"].(string)
		}
		h.broadcast(protocol.EventMessage("chat/turnCancelled", map[string]any{"chat": chatID, "turnId": turnID, "duration": duration}))
		// 取消后追加截断事件与会话活跃度变化，便于列表刷新。
		h.broadcast(protocol.EventMessage("chat/truncated", map[string]any{"chat": chatID, "turnId": turnID}))
		h.broadcast(protocol.EventMessage("session/activityChanged", map[string]any{"session": chatID}))
	}
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{}})
}

func (h *Hub) actionRename(c *Client, req protocol.Request, chatID string, action map[string]any) {
	title, _ := action["title"].(string)
	if title == "" {
		title, _ = action["name"].(string)
	}
	if chatID == "" || title == "" {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrInvalidRequest, Message: "missing title"}})
		return
	}
	h.mu.Lock()
	s := h.sessions[chatID]
	if s == nil {
		h.mu.Unlock()
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrSessionNotFound, Message: "session not found"}})
		return
	}
	s.Title = title
	s.UpdatedAt = time.Now().UnixMilli()
	snap := h.snapshotLocked()
	child := h.snapshotSessionLocked(chatID)
	h.mu.Unlock()
	h.persist(snap)
	h.notifySubagent(child, false)
	h.broadcast(protocol.EventMessage("session/titleChanged", map[string]any{"session": chatID, "chat": chatID, "title": title}))
	h.broadcast(protocol.EventMessage("session/chatUpdated", map[string]any{"session": chatID, "chat": chatID, "title": title, "changes": []string{"title"}}))
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{"title": title}})
}

func (h *Hub) actionSetArchived(c *Client, req protocol.Request, chatID string, action map[string]any) {
	archived, ok := action["isArchived"].(bool)
	if !ok {
		archived, _ = action["archived"].(bool)
	}
	if chatID == "" {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrInvalidRequest, Message: "missing session"}})
		return
	}
	h.mu.Lock()
	s := h.sessions[chatID]
	if s == nil {
		h.mu.Unlock()
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrSessionNotFound, Message: "session not found"}})
		return
	}
	s.IsArchived = archived
	s.UpdatedAt = time.Now().UnixMilli()
	snap := h.snapshotLocked()
	child := h.snapshotSessionLocked(chatID)
	h.mu.Unlock()
	h.persist(snap)
	h.notifySubagent(child, false)
	h.broadcast(protocol.EventMessage("session/isArchivedChanged", map[string]any{"session": chatID, "chat": chatID, "isArchived": archived}))
	h.broadcast(protocol.EventMessage("chat/isArchivedChanged", map[string]any{"chat": chatID, "session": chatID, "isArchived": archived}))
	h.broadcast(protocol.EventMessage("session/chatsReordered", map[string]any{"session": chatID}))
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{"isArchived": archived}})
}

func (h *Hub) actionRequestInput(c *Client, req protocol.Request, chatID string, action map[string]any) {
	request, _ := action["request"].(map[string]any)
	requestID, _ := action["requestId"].(string)
	if request == nil {
		request = map[string]any{}
	}
	if requestID == "" {
		requestID, _ = request["id"].(string)
	}
	if requestID == "" {
		requestID = fmt.Sprintf("input-%d", time.Now().UnixMilli())
	}
	if _, ok := request["id"]; !ok {
		request["id"] = requestID
	}
	if chatID == "" {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrChannelUnknown, Message: "unknown session"}})
		return
	}
	h.mu.Lock()
	s := h.sessions[chatID]
	if s == nil {
		h.mu.Unlock()
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrSessionNotFound, Message: "session not found"}})
		return
	}
	h.pendingInput[chatID] = request
	s.Status = "waiting_for_input"
	s.UpdatedAt = time.Now().UnixMilli()
	snap := h.snapshotLocked()
	child := h.snapshotSessionLocked(chatID)
	h.mu.Unlock()
	h.persist(snap)
	h.notifySubagent(child, false)
	h.broadcast(protocol.EventMessage("chat/inputRequested", map[string]any{"chat": chatID, "requestId": requestID, "request": request}))
	// 会话级待输入集合事件：让未打开该聊天的客户端也会显示待处理标记。
	h.broadcast(protocol.EventMessage("session/inputNeededSet", map[string]any{"session": chatID, "request": request}))
	h.broadcast(protocol.EventMessage("session/activityChanged", map[string]any{"session": chatID, "activity": "waiting_for_input"}))
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{"requestId": requestID}})
}

func (h *Hub) actionCompleteInput(c *Client, req protocol.Request, chatID string, action map[string]any) {
	requestID, _ := action["requestId"].(string)
	if requestID == "" {
		if r, ok := action["request"].(map[string]any); ok {
			requestID, _ = r["id"].(string)
		}
	}
	response, _ := action["response"].(string)
	if response == "" {
		response = "answered"
	}
	answers, _ := action["answers"].(map[string]any)
	if chatID == "" {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrChannelUnknown, Message: "unknown session"}})
		return
	}
	h.mu.Lock()
	s := h.sessions[chatID]
	if s == nil {
		h.mu.Unlock()
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrSessionNotFound, Message: "session not found"}})
		return
	}
	if requestID == "" {
		if pending := h.pendingInput[chatID]; pending != nil {
			requestID, _ = pending["id"].(string)
		}
	}
	delete(h.pendingInput, chatID)
	if s.Status == "waiting_for_input" {
		s.Status = "idle"
	}
	s.UpdatedAt = time.Now().UnixMilli()
	snap := h.snapshotLocked()
	child := h.snapshotSessionLocked(chatID)
	h.mu.Unlock()
	h.persist(snap)
	h.notifySubagent(child, false)
	h.broadcast(protocol.EventMessage("chat/inputAnswerChanged", map[string]any{"chat": chatID, "requestId": requestID, "answers": answers}))
	h.broadcast(protocol.EventMessage("chat/inputCompleted", map[string]any{"chat": chatID, "requestId": requestID, "response": response, "answers": answers}))
	// 输入完成后移除会话级待输入标记。
	h.broadcast(protocol.EventMessage("session/inputNeededRemoved", map[string]any{"session": chatID, "id": requestID}))
	h.broadcast(protocol.EventMessage("session/activityChanged", map[string]any{"session": chatID}))
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{}})
}

func (h *Hub) actionConfirm(c *Client, req protocol.Request, chatID string, action map[string]any) {
	turnID, _ := action["turnId"].(string)
	toolCallID, _ := action["toolCallId"].(string)
	approved, ok := action["approved"].(bool)
	if !ok {
		if confirmed, has := action["confirmed"].(string); has {
			approved = confirmed == "approved" || confirmed == "approve" || confirmed == "confirmed"
		} else if optionID, has := action["selectedOptionId"].(string); has && optionID != "" {
			// 未给 approved 时按选中选项的 kind 推断：deny 选项视为拒绝。
			approved = !strings.HasPrefix(optionID, "deny")
		} else {
			approved = true
		}
	}
	if chatID == "" {
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrChannelUnknown, Message: "unknown session"}})
		return
	}
	h.mu.Lock()
	if h.sessions[chatID] == nil {
		h.mu.Unlock()
		c.reply(protocol.Response{ID: req.ID, Error: &protocol.Error{Code: protocol.ErrSessionNotFound, Message: "session not found"}})
		return
	}
	h.mu.Unlock()
	payload := map[string]any{"chat": chatID, "turnId": turnID, "toolCallId": toolCallID, "approved": approved}
	// 透传客户端选择的确认选项与拒绝原因，Air 的 ChatToolCallDenied 会携带这些字段。
	if optionID, _ := action["selectedOptionId"].(string); optionID != "" {
		payload["selectedOptionId"] = optionID
	}
	if reason, _ := action["reason"].(string); reason != "" {
		payload["reason"] = reason
	}
	if reasonMsg, _ := action["reasonMessage"].(string); reasonMsg != "" {
		payload["reasonMessage"] = reasonMsg
	}
	// Air 的审批允许编辑工具入参后再放行。
	if edited, ok := action["editedToolInput"]; ok {
		payload["editedToolInput"] = edited
	}
	if suggestion, _ := action["userSuggestion"].(string); suggestion != "" {
		payload["userSuggestion"] = suggestion
	}
	h.broadcast(protocol.EventMessage("chat/toolCallConfirmed", payload))
	// 审批完成后广播授权已解决，客户端据此关闭审批卡片。
	h.broadcast(protocol.EventMessage("chat/toolCallAuthResolved", map[string]any{
		"chat": chatID, "turnId": turnID, "toolCallId": toolCallID, "approved": approved,
	}))
	h.broadcast(protocol.EventMessage("chat/toolCallResultConfirmed", map[string]any{
		"chat": chatID, "turnId": turnID, "toolCallId": toolCallID, "approved": approved,
	}))
	c.reply(protocol.Response{ID: req.ID, Result: map[string]any{"approved": approved}})
}

// requestCarriesAttachments 判断请求是否携带附件，附件消息允许超过普通负载上限。
func requestCarriesAttachments(req protocol.Request) bool {
	action, ok := req.Params["action"].(map[string]any)
	if !ok {
		return false
	}
	items, ok := action["attachments"].([]any)
	return ok && len(items) > 0
}

// ServeWS 提供无需认证身份的 AHP WebSocket 接口。
func (h *Hub) ServeWS(conn *websocket.Conn) { h.serveWs(conn, "") }

// ServeWSAs 为已认证邮箱用户提供 AHP WebSocket 接口。
func (h *Hub) ServeWSAs(conn *websocket.Conn, email string) { h.serveWs(conn, email) }

// firstNonEmptyParam 返回参数列表中第一个非空字符串参数。
func firstNonEmptyParam(params map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := params[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// snapshotSessionLocked 在持有锁时复制会话，供锁外发送事件使用。
func (h *Hub) snapshotSessionLocked(id string) *Session {
	s := h.sessions[id]
	if s == nil {
		return nil
	}
	cp := *s
	cp.Turns = append([]Turn(nil), s.Turns...)
	return &cp
}

// subagentSummary 构造子会话摘要，供 UI 子代理面板渲染。
func subagentSummary(s *Session) map[string]any {
	return map[string]any{
		"id":           s.ID,
		"parentChatId": s.ParentChatID,
		"title":        s.Title,
		"status":       s.Status,
		"agent":        s.Agent,
		"model":        s.Model,
		"repo":         s.Repo,
		"updatedAt":    s.UpdatedAt,
	}
}

// emitSubagent 向父会话频道发送子代理事件。
func (h *Hub) emitSubagent(method, parentChatID string, s *Session, extra map[string]any) {
	if parentChatID == "" || s == nil {
		return
	}
	params := map[string]any{
		"chat":         parentChatID,
		"parentChatId": parentChatID,
		"subagent":     subagentSummary(s),
		"session":      toWireSession(s),
	}
	for k, v := range extra {
		params[k] = v
	}
	h.broadcast(protocol.EventMessage(method, params))
}

// notifySubagent 在子会话状态变化时通知父会话频道；finished 为真表示本轮已结束。
func (h *Hub) notifySubagent(s *Session, finished bool) {
	if s == nil || s.ParentChatID == "" {
		return
	}
	method := "subagent/updated"
	if finished {
		method = "subagent/finished"
	}
	h.emitSubagent(method, s.ParentChatID, s, nil)
}

// Logf 输出带格式的 Hub 日志。
func Logf(format string, args ...any) { log.Printf(format, args...) }
