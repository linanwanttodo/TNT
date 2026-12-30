// 文件说明：本文件定义 AHP（App Host Protocol）协议常量与基础数据结构。
// AHP 基于 WebSocket 上的 JSON-RPC 2.0，与 Air 移动端协议笔记保持一致。
package protocol

// AHP 协议常量：包含频道地址、方法名、协议版本以及 JSON-RPC 错误码。
// 频道用于标识客户端订阅的资源范围，方法名用于区分请求类型。
const (
	// 频道地址：分别对应根资源、会话、聊天、终端以及变更集。
	ChannelRoot     = "ahp-root://"
	ChannelSession  = "ahp-session:/"
	ChannelChat     = "ahp-chat:/"
	ChannelTerminal = "ahp-terminal:/"
	ChannelChanges  = "ahp-changeset:/"

	// JSON-RPC 方法名：覆盖初始化、重连、订阅、会话与资源操作等能力。
	MethodInitialize     = "initialize"
	MethodReconnect      = "reconnect"
	MethodSubscribe      = "subscribe"
	MethodUnsubscribe    = "unsubscribe"
	MethodPing           = "ping"
	MethodDispatchAction = "dispatchAction"
	MethodFetchTurns     = "fetchTurns"
	MethodCreateSession  = "createSession"
	MethodListSessions   = "listSessions"
	MethodSearchSessions = "searchSessions"
	MethodDisposeSession = "disposeSession"
	MethodAuthenticate   = "authenticate"
	MethodResourceRead   = "resourceRead"
	MethodResourceWrite  = "resourceWrite"
	MethodResourceDelete = "resourceDelete"
	// 以下为补齐 Air AHP 后新增的方法：终端释放与资源授权/列举/复制/移动。
	MethodDisposeTerminal = "disposeTerminal"
	MethodResourceRequest = "resourceRequest"
	MethodResourceList    = "resourceList"
	MethodResourceCopy    = "resourceCopy"
	MethodResourceMove    = "resourceMove"

	// 当前协议版本号。
	ProtocolVersion = "1.0.0"

	// JSON-RPC 标准错误码与业务错误码，供服务端返回给客户端。
	ErrParseError       = -32700
	ErrInvalidRequest   = -32600
	ErrMethodNotFound   = -32601
	ErrInternalError    = -32603
	ErrSessionNotFound  = -32001
	ErrChannelGone      = ErrSessionNotFound
	ErrProviderNotFound = -32002
	ErrSessionExists    = -32003
	ErrTurnInProgress   = -32004
	ErrUnsupportedProto = -32005
	ErrAuthRequired     = -32007
	ErrNotFound         = -32008
	ErrChannelUnknown   = ErrNotFound
	ErrPermissionDenied = -32009
	ErrAlreadyExists    = -32010
	// ErrQuotaExceeded 表示用户当日 token 配额已用尽。
	ErrQuotaExceeded = -32011
)

// Request 表示一条 JSON-RPC 请求，包含协议版本、请求 ID、方法名和参数。
type Request struct {
	JSONRPC string         `json:"jsonrpc"`
	ID      *int64         `json:"id,omitempty"`
	Method  string         `json:"method,omitempty"`
	Params  map[string]any `json:"params,omitempty"`
}

// Response 表示一条 JSON-RPC 响应，成功时携带 Result，失败时携带 Error。
type Response struct {
	JSONRPC string `json:"jsonrpc"`
	ID      *int64 `json:"id,omitempty"`
	Result  any    `json:"result,omitempty"`
	Error   *Error `json:"error,omitempty"`
}

// Error 表示 JSON-RPC 错误对象，Code 为错误码，Message 为说明文本。
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// Event 表示服务端主动推送的 JSON-RPC 通知事件。
type Event struct {
	JSONRPC string         `json:"jsonrpc"`
	Method  string         `json:"method"`
	Params  map[string]any `json:"params"`
}

// EventMessage 构造一条 JSON-RPC 2.0 通知事件，便于服务端统一推送消息。
func EventMessage(method string, params map[string]any) Event {
	return Event{JSONRPC: "2.0", Method: method, Params: params}
}
