// MCP OAuth：令牌/客户端信息的本地存储、本地回环回调服务、授权码 + PKCE 流程。
//
// 本文件替代 @modelcontextprotocol/sdk 的 OAuthClientProvider 与 auth()；
// 只实现 MCP 需要的授权码流程与动态客户端注册的最小版本。
//
// 来源：core/context/mcp/MCPOauth.ts
package mcp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// MCPOauthContext 是一次进行中的 OAuth 授权上下文。
type MCPOauthContext struct {
	ServerID string
	Ide      core.IDE
	State    string
}

// oauthPort 是本地回调服务的固定端口（与客户端注册的 redirect_uri 对齐）。
const oauthPort = 3000

var (
	oauthMu                sync.Mutex
	authenticatingContexts = map[string]MCPOauthContext{}
	stateToServerURL       = map[string]string{}
	serverInstance         *http.Server
	serverListening        bool
)

func createServerForOAuth() *http.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		query, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || query.Get("code") == "" {
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte("Unexpected redirect error:  no query params found"))
			return
		}
		code := query.Get("code")
		var state *string
		if rawState := query.Get("state"); rawState != "" {
			state = &rawState
		}
		go func() {
			_ = handleMCPOauthCode(code, state)
		}()
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`
<!DOCTYPE html>
<html>
<head><title>Authentication Complete</title></head>
<body>Authentication Complete. You can close this page now.</body>
</html>`))
	})
	return &http.Server{Addr: fmt.Sprintf(":%d", oauthPort), Handler: mux}
}

// MCPOauthStorageEntry 是单个 server 的 OAuth 存储项。
type MCPOauthStorageEntry map[string]any

// MCPConnectionOauthProvider 是 MCP 连接的 OAuth 客户端提供者。
type MCPConnectionOauthProvider struct {
	OauthServerURL string
	ide            core.IDE
	globalContext  *util.GlobalContext

	mu          sync.Mutex
	redirectURL string
	initDone    chan struct{}
}

// NewMCPConnectionOauthProvider 创建提供者并异步初始化重定向地址。
func NewMCPConnectionOauthProvider(oauthServerURL string, ide core.IDE) *MCPConnectionOauthProvider {
	provider := &MCPConnectionOauthProvider{
		OauthServerURL: oauthServerURL,
		ide:            ide,
		globalContext:  &util.GlobalContext{},
		redirectURL:    fmt.Sprintf("http://localhost:%d", oauthPort),
		initDone:       make(chan struct{}),
	}
	go provider.initializeRedirectURL()
	return provider
}

// externalURIGetter 是可选能力：宿主提供的外部可访问地址（对应 IDE.getExternalUri）。
type externalURIGetter interface {
	GetExternalURI(ctx context.Context, uri string) (string, error)
}

func (p *MCPConnectionOauthProvider) initializeRedirectURL() {
	defer close(p.initDone)
	if p.ide == nil {
		return
	}
	getter, ok := p.ide.(externalURIGetter)
	if !ok {
		return
	}
	localURI := fmt.Sprintf("http://localhost:%d", oauthPort)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if external, err := getter.GetExternalURI(ctx, localURI); err == nil && external != "" {
		p.mu.Lock()
		p.redirectURL = external
		p.mu.Unlock()
	}
}

// RedirectURL 返回当前重定向地址（初始化未完成时也返回可用地址）。
func (p *MCPConnectionOauthProvider) RedirectURL() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.redirectURL
}

// GetRedirectURLWithState 在重定向地址上附加 state 参数。
func (p *MCPConnectionOauthProvider) GetRedirectURLWithState(state string) string {
	parsed, err := url.Parse(p.RedirectURL())
	if err != nil {
		return p.RedirectURL()
	}
	query := parsed.Query()
	query.Set("state", state)
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

// EnsureRedirectURL 等待后台地址初始化完成后返回重定向地址。
func (p *MCPConnectionOauthProvider) EnsureRedirectURL() string {
	if p.initDone != nil {
		<-p.initDone
	}
	return p.RedirectURL()
}

// ClientMetadata 返回动态客户端注册所需的元数据。
func (p *MCPConnectionOauthProvider) ClientMetadata() map[string]any {
	oauthMu.Lock()
	contextState := ""
	if ctx, ok := authenticatingContexts[p.OauthServerURL]; ok {
		contextState = ctx.State
	}
	oauthMu.Unlock()
	redirectURI := p.RedirectURL()
	if contextState != "" {
		redirectURI = p.GetRedirectURLWithState(contextState)
	}
	return map[string]any{
		"redirect_uris":              []string{redirectURI},
		"token_endpoint_auth_method": "none",
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"response_types":             []string{"code"},
		"client_name":                "TNT",
		"client_uri":                 "https://github.com/linanwanttodo/TNT",
	}
}

func (p *MCPConnectionOauthProvider) storage() map[string]map[string]any {
	raw, ok := p.globalContext.Get("mcpOauthStorage")
	if !ok {
		return map[string]map[string]any{}
	}
	out := map[string]map[string]any{}
	if typed, ok := raw.(map[string]any); ok {
		for server, entry := range typed {
			if m, ok := entry.(map[string]any); ok {
				out[server] = m
			}
		}
	}
	return out
}

func (p *MCPConnectionOauthProvider) getOauthStorage(key string) (any, bool) {
	storage := p.storage()
	entry, ok := storage[p.OauthServerURL]
	if !ok {
		return nil, false
	}
	value, ok := entry[key]
	return value, ok
}

func (p *MCPConnectionOauthProvider) updateOauthStorage(key string, value any) {
	storage := p.storage()
	entry := map[string]any{}
	if existing, ok := storage[p.OauthServerURL]; ok {
		for k, v := range existing {
			entry[k] = v
		}
	}
	entry[key] = value
	// 转回通用 map 再写入，保持与 JSON 文件一致的结构。
	storageAny := map[string]any{}
	for server, e := range storage {
		storageAny[server] = map[string]any(e)
	}
	storageAny[p.OauthServerURL] = entry
	_ = p.globalContext.Update("mcpOauthStorage", storageAny)
}

func (p *MCPConnectionOauthProvider) clearOauthStorage() {
	storage := p.storage()
	delete(storage, p.OauthServerURL)
	storageAny := map[string]any{}
	for server, e := range storage {
		storageAny[server] = map[string]any(e)
	}
	_ = p.globalContext.Update("mcpOauthStorage", storageAny)
}

// SaveClientInformation 保存动态注册的客户端信息。
func (p *MCPConnectionOauthProvider) SaveClientInformation(clientInformation map[string]any) {
	p.updateOauthStorage("clientInformation", clientInformation)
}

// ClientInformation 读取客户端信息。
func (p *MCPConnectionOauthProvider) ClientInformation() (map[string]any, bool) {
	value, ok := p.getOauthStorage("clientInformation")
	if !ok {
		return nil, false
	}
	m, ok := value.(map[string]any)
	return m, ok
}

// Tokens 读取已保存的令牌。
func (p *MCPConnectionOauthProvider) Tokens() (map[string]any, bool) {
	value, ok := p.getOauthStorage("tokens")
	if !ok {
		return nil, false
	}
	m, ok := value.(map[string]any)
	return m, ok
}

// SaveTokens 保存令牌。
func (p *MCPConnectionOauthProvider) SaveTokens(tokens map[string]any) {
	p.updateOauthStorage("tokens", tokens)
}

// CodeVerifier 读取 PKCE code verifier。
func (p *MCPConnectionOauthProvider) CodeVerifier() string {
	value, ok := p.getOauthStorage("codeVerifier")
	if !ok {
		return ""
	}
	if s, ok := value.(string); ok {
		return s
	}
	return ""
}

// SaveCodeVerifier 保存 PKCE code verifier。
func (p *MCPConnectionOauthProvider) SaveCodeVerifier(codeVerifier string) {
	p.updateOauthStorage("codeVerifier", codeVerifier)
}

// Clear 清除该 server 的全部 OAuth 存储。
func (p *MCPConnectionOauthProvider) Clear() {
	p.clearOauthStorage()
}

// RedirectToAuthorization 启动本地回调服务（仅 localhost 重定向时）并打开授权页面。
func (p *MCPConnectionOauthProvider) RedirectToAuthorization(ctx context.Context, authorizationURL string) error {
	_, hasExternal := p.ide.(externalURIGetter)
	// 宿主提供外部地址且重定向不指向 localhost 时，由宿主接管回调；否则本地起服务。
	useLocalServer := !hasExternal || strings.Contains(p.RedirectURL(), "localhost")
	if useLocalServer {
		if err := ensureOAuthServer(); err != nil {
			return err
		}
	}
	if p.ide != nil {
		return p.ide.OpenURL(ctx, authorizationURL)
	}
	return nil
}

func ensureOAuthServer() error {
	oauthMu.Lock()
	defer oauthMu.Unlock()
	if serverListening && serverInstance != nil {
		return nil
	}
	if serverInstance == nil {
		serverInstance = createServerForOAuth()
	}
	server := serverInstance
	serverListening = true
	go func() {
		err := server.ListenAndServe()
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			oauthMu.Lock()
			serverListening = false
			oauthMu.Unlock()
		}
	}()
	return nil
}

func closeOAuthServer() {
	oauthMu.Lock()
	server := serverInstance
	serverInstance = nil
	serverListening = false
	oauthMu.Unlock()
	if server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	}
}

// GetOauthToken 返回已为该 MCP server 保存的 access_token；没有返回空串。
func GetOauthToken(mcpServerURL string, ide core.IDE) string {
	provider := NewMCPConnectionOauthProvider(mcpServerURL, ide)
	tokens, ok := provider.Tokens()
	if !ok {
		return ""
	}
	if token, ok := tokens["access_token"].(string); ok {
		return token
	}
	return ""
}

// oauthFlow 是 auth() 的可替换实现（测试注入点）；在 init 中赋值以打破包级初始化环。
var oauthFlow func(ctx context.Context, provider *MCPConnectionOauthProvider, serverURL, authorizationCode string) (string, error)

func init() {
	oauthFlow = func(ctx context.Context, provider *MCPConnectionOauthProvider, serverURL, authorizationCode string) (string, error) {
		return authWithProvider(ctx, provider, serverURL, authorizationCode)
	}
}

// PerformAuth 为某 MCP server 启动 OAuth 授权流程。
func PerformAuth(ctx context.Context, serverID, serverURL string, ide core.IDE) (string, error) {
	provider := NewMCPConnectionOauthProvider(serverURL, ide)
	_ = provider.EnsureRedirectURL()

	state := uuid.NewString()
	oauthMu.Lock()
	authenticatingContexts[serverURL] = MCPOauthContext{ServerID: serverID, Ide: ide, State: state}
	stateToServerURL[state] = serverURL
	oauthMu.Unlock()

	status, err := oauthFlow(ctx, provider, serverURL, "")
	if err != nil {
		oauthMu.Lock()
		delete(authenticatingContexts, serverURL)
		delete(stateToServerURL, state)
		oauthMu.Unlock()
		return "", err
	}
	return status, nil
}

// HandleMCPOauthCode 处理 OAuth 回调收到的授权码。
func HandleMCPOauthCode(ctx context.Context, authorizationCode string, state *string) error {
	return handleMCPOauthCode(authorizationCode, state)
}

func handleMCPOauthCode(authorizationCode string, state *string) error {
	var serverURL string
	var oauthContext *MCPOauthContext

	oauthMu.Lock()
	if state != nil && *state != "" {
		serverURL = stateToServerURL[*state]
		if serverURL != "" {
			if ctx, ok := authenticatingContexts[serverURL]; ok {
				copied := ctx
				oauthContext = &copied
			}
		}
	} else if len(authenticatingContexts) == 1 {
		for key, value := range authenticatingContexts {
			serverURL = key
			copied := value
			oauthContext = &copied
		}
	}
	oauthMu.Unlock()

	if oauthContext == nil || serverURL == "" {
		return errors.New("No matching authenticating context found for state")
	}
	serverID := oauthContext.ServerID
	ide := oauthContext.Ide

	defer func() {
		oauthMu.Lock()
		delete(authenticatingContexts, serverURL)
		if state != nil {
			delete(stateToServerURL, *state)
		}
		oauthMu.Unlock()
	}()

	if serverURL == "" {
		return errors.New("No MCP server url found for authentication")
	}
	if authorizationCode == "" {
		return fmt.Errorf("No MCP authorization code found for %s", serverURL)
	}
	closeOAuthServer()

	provider := NewMCPConnectionOauthProvider(serverURL, ide)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	status, err := oauthFlow(ctx, provider, serverURL, authorizationCode)
	if err != nil {
		if ide != nil {
			_, _ = ide.ShowToast(ctx, "error", "OAuth failed: "+err.Error())
		}
		return err
	}
	if status == "AUTHORIZED" {
		_ = MCPManagerSingletonInstance().RefreshConnection(ctx, serverID)
	}
	return nil
}

// RemoveMCPAuth 清除某 server 的 OAuth 存储。
func RemoveMCPAuth(serverURL string, ide core.IDE) {
	provider := NewMCPConnectionOauthProvider(serverURL, ide)
	provider.Clear()
}

// ---------------------------------------------------------------
// 最小授权码 + PKCE 流程
// ---------------------------------------------------------------

type oauthMetadata struct {
	AuthorizationEndpoint string `json:"authorization_endpoint"`
	TokenEndpoint         string `json:"token_endpoint"`
	RegistrationEndpoint  string `json:"registration_endpoint"`
}

func discoverOAuthMetadata(ctx context.Context, serverURL string) (oauthMetadata, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	candidates := []string{
		strings.TrimRight(serverURL, "/") + "/.well-known/oauth-authorization-server",
		strings.TrimRight(serverURL, "/") + "/.well-known/openid-configuration",
	}
	var lastErr error
	for _, candidate := range candidates {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, candidate, nil)
		if err != nil {
			lastErr = err
			continue
		}
		response, err := client.Do(request)
		if err != nil {
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		response.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if response.StatusCode >= 400 {
			lastErr = fmt.Errorf("metadata request failed: HTTP %d", response.StatusCode)
			continue
		}
		var metadata oauthMetadata
		if err := json.Unmarshal(body, &metadata); err != nil {
			lastErr = err
			continue
		}
		if metadata.AuthorizationEndpoint != "" && metadata.TokenEndpoint != "" {
			return metadata, nil
		}
	}
	if lastErr == nil {
		lastErr = errors.New("no OAuth metadata found")
	}
	return oauthMetadata{}, lastErr
}

func generateCodeVerifier() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func codeChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func authWithProvider(ctx context.Context, provider *MCPConnectionOauthProvider, serverURL, authorizationCode string) (string, error) {
	if _, ok := provider.Tokens(); ok {
		return "AUTHORIZED", nil
	}
	metadata, err := discoverOAuthMetadata(ctx, serverURL)
	if err != nil {
		return "", err
	}
	client := &http.Client{Timeout: 15 * time.Second}

	clientInfo, hasClient := provider.ClientInformation()
	if !hasClient {
		if metadata.RegistrationEndpoint == "" {
			return "", errors.New("OAuth server does not support dynamic client registration")
		}
		payload, _ := json.Marshal(provider.ClientMetadata())
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, metadata.RegistrationEndpoint, strings.NewReader(string(payload)))
		if err != nil {
			return "", err
		}
		request.Header.Set("Content-Type", "application/json")
		response, err := client.Do(request)
		if err != nil {
			return "", err
		}
		body, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
		response.Body.Close()
		if readErr != nil {
			return "", readErr
		}
		if response.StatusCode >= 400 {
			return "", fmt.Errorf("client registration failed: HTTP %d", response.StatusCode)
		}
		if err := json.Unmarshal(body, &clientInfo); err != nil {
			return "", err
		}
		provider.SaveClientInformation(clientInfo)
	}

	if authorizationCode == "" {
		verifier, err := generateCodeVerifier()
		if err != nil {
			return "", err
		}
		provider.SaveCodeVerifier(verifier)
		state := uuid.NewString()
		oauthMu.Lock()
		if existing, ok := authenticatingContexts[serverURL]; ok {
			existing.State = state
			authenticatingContexts[serverURL] = existing
			stateToServerURL[state] = serverURL
		}
		oauthMu.Unlock()

		redirectURI := provider.RedirectURL()
		if ctx, ok := authenticatingContexts[serverURL]; ok && ctx.State != "" {
			redirectURI = provider.GetRedirectURLWithState(ctx.State)
		}
		authorizationURL, err := url.Parse(metadata.AuthorizationEndpoint)
		if err != nil {
			return "", err
		}
		query := authorizationURL.Query()
		query.Set("response_type", "code")
		if clientID, ok := clientInfo["client_id"].(string); ok {
			query.Set("client_id", clientID)
		}
		query.Set("redirect_uri", redirectURI)
		query.Set("code_challenge", codeChallenge(verifier))
		query.Set("code_challenge_method", "S256")
		query.Set("state", state)
		authorizationURL.RawQuery = query.Encode()
		if err := provider.RedirectToAuthorization(ctx, authorizationURL.String()); err != nil {
			return "", err
		}
		return "REDIRECT", nil
	}

	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", authorizationCode)
	form.Set("code_verifier", provider.CodeVerifier())
	form.Set("redirect_uri", provider.RedirectURL())
	if clientID, ok := clientInfo["client_id"].(string); ok {
		form.Set("client_id", clientID)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, metadata.TokenEndpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := client.Do(request)
	if err != nil {
		return "", err
	}
	body, readErr := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	response.Body.Close()
	if readErr != nil {
		return "", readErr
	}
	if response.StatusCode >= 400 {
		return "", fmt.Errorf("token exchange failed: HTTP %d", response.StatusCode)
	}
	var tokens map[string]any
	if err := json.Unmarshal(body, &tokens); err != nil {
		return "", err
	}
	provider.SaveTokens(tokens)
	return "AUTHORIZED", nil
}
