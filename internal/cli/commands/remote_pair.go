// `tnt --remote`：登录后用二维码把本机设备绑定到手机，之后手机可通过服务端连接请求
// 远程操作本机会话。配对复用服务端已有的 /link-pair/v0 接口：创建 5 分钟有效的配对码 →
// 终端渲染二维码 → 手机扫码认领 → 本机接受连接请求并把会话绑给绑定的设备。
package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"time"

	"rsc.io/qr"

	"github.com/linanwanttodo/TNT/internal/core/auth"
	"github.com/linanwanttodo/TNT/internal/core/session"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/relay"
)

// defaultPairingServer 是未显式配置服务器时连接的默认服务端。
const defaultPairingServer = "https://tnt.linanwanttodo.dpdns.org:8443"

const (
	pairingPath        = "/link-pair/v0/pairing"
	pairingDevicesPath = "/link-pair/v0/devices"
	connectReqPath     = "/link-pair/v0/connect-requests"
)

// pairingPollInterval 是轮询配对状态与连接请求的间隔；测试可改小。
var pairingPollInterval = 2 * time.Second

const remotePairUsage = `Usage: tnt --remote [--session-id <id>]
       tnt remote --pair [--server <url>] [--session-id <id>]

Sign in first, then scan the QR code with the tnt mobile app to bind this device.
Press Ctrl+C to cancel; the code refreshes automatically when it expires.`

// RemotePairOptions 是二维码配对流程的选项。
type RemotePairOptions struct {
	Server    string
	SessionID string
	Stdout    io.Writer
	Stderr    io.Writer
}

// RunRemotePair 解析 `remote --pair` 的参数并执行配对流程。
func RunRemotePair(args []string) int {
	opts := RemotePairOptions{Stdout: os.Stdout, Stderr: os.Stderr}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--pair":
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(opts.Stdout, remotePairUsage)
			return 0
		case arg == "--server":
			if i+1 >= len(args) {
				fmt.Fprintln(opts.Stderr, "error: option '--server' argument missing")
				return 1
			}
			opts.Server = args[i+1]
			i++
		case strings.HasPrefix(arg, "--server="):
			opts.Server = strings.TrimPrefix(arg, "--server=")
		case arg == "--session-id":
			if i+1 >= len(args) {
				fmt.Fprintln(opts.Stderr, "error: option '--session-id' argument missing")
				return 1
			}
			opts.SessionID = args[i+1]
			i++
		case strings.HasPrefix(arg, "--session-id="):
			opts.SessionID = strings.TrimPrefix(arg, "--session-id=")
		default:
			fmt.Fprintf(opts.Stderr, "error: unknown option '%s'\n", arg)
			return 1
		}
	}
	return PairRemote(opts)
}

// PairRemote 校验登录后连接服务器展示配对二维码，绑定完成后等待手机连接会话。
func PairRemote(opts RemotePairOptions) int {
	out, errOut := opts.Stdout, opts.Stderr
	if out == nil {
		out = os.Stdout
	}
	if errOut == nil {
		errOut = os.Stderr
	}
	account, signedIn := signedInAccount()
	if !signedIn {
		fmt.Fprintln(errOut, "Remote control requires a signed-in account.")
		fmt.Fprintln(errOut, "Sign in first by running `tnt` and finishing the login prompt, then run `tnt --remote` again.")
		fmt.Fprintln(errOut, "Local sessions keep working without it; `tnt auth list` shows the current login state.")
		return 1
	}
	server, err := resolvePairingServer(opts.Server)
	if err != nil {
		fmt.Fprintf(errOut, "error: %v\n", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	// 会话过期时先用 refresh_token 续期，续不上就要求重新登录。
	if session := auth.LoadOpenCodeLogin(""); session != nil && session.ExpiresAt > 0 && time.Now().UnixMilli() >= session.ExpiresAt {
		refreshed, err := refreshLoginSession(ctx, *session)
		if err != nil {
			fmt.Fprintln(errOut, "Your login expired. Run `tnt login` to sign in again.")
			return 1
		}
		_ = auth.SaveOpenCodeLogin(refreshed, "")
	}
	fmt.Fprintf(out, "Signed in as %s · server %s\n", account, server)
	return runRemotePair(ctx, newPairClient(server), opts.SessionID, out, errOut)
}

// signedInAccount 报告本机是否已登录，并返回用于展示的账号标识。
func signedInAccount() (string, bool) {
	if saved := auth.LoadOpenCodeLogin(""); saved != nil {
		label := saved.Email
		if label == "" {
			label = saved.AccountID
		}
		if label == "" {
			label = "account"
		}
		return label, true
	}
	store, err := auth.LoadCredentials("")
	if err != nil {
		return "", false
	}
	now := time.Now().UnixMilli()
	for _, cred := range store.List("") {
		if !cred.Active || cred.Type != auth.CredentialTypeOAuth {
			continue
		}
		if cred.ExpiresAt > 0 && now >= cred.ExpiresAt {
			continue
		}
		label := cred.Email
		if label == "" {
			label = cred.ID
		}
		return label, true
	}
	return "", false
}

// resolvePairingServer 决定配对使用的服务端：--server 优先，其次 TNT_API_BASE，最后默认服务器。
func resolvePairingServer(override string) (string, error) {
	raw := strings.TrimSpace(override)
	if raw == "" {
		raw = strings.TrimSpace(coreutil.Env.APIBase)
	}
	if raw == "" {
		raw = defaultPairingServer
	}
	raw = strings.TrimRight(raw, "/")
	if _, err := coreutil.AssertConfiguredHTTPURL(raw); err != nil {
		return "", err
	}
	return raw, nil
}

type pairingCodeResponse struct {
	Code             string `json:"code"`
	ExpiresInSeconds int    `json:"expiresInSeconds"`
	QRPayload        string `json:"qrPayload"`
}

type pairingStatusResponse struct {
	Code     string `json:"code"`
	Status   string `json:"status"`
	DeviceID string `json:"deviceId"`
}

type pairedDevice struct {
	ID          string `json:"id"`
	DeviceID    string `json:"deviceId"`
	DisplayName string `json:"displayName"`
	Platform    string `json:"platform"`
}

func (d pairedDevice) name() string {
	if d.DisplayName != "" {
		return d.DisplayName
	}
	if d.ID != "" {
		return d.ID
	}
	return d.DeviceID
}

type connectRequest struct {
	RequestID string `json:"requestId"`
	SessionID string `json:"sessionId"`
}

type acceptedConnectRequest struct {
	RequestID    string `json:"requestId"`
	SessionID    string `json:"sessionId"`
	RelaySession *struct {
		SID       string `json:"sid"`
		RelayURL  string `json:"relayUrl"`
		Token     string `json:"token"`
		ExpiresAt int64  `json:"expiresAt"`
	} `json:"relaySession"`
}

// pairClient 是 /link-pair/v0 配对接口的客户端。
type pairClient struct {
	base string
	host string
	http *http.Client
}

func newPairClient(server string) *pairClient {
	host := ""
	if parsed, err := url.Parse(server); err == nil {
		host = parsed.Host
	}
	return &pairClient{base: strings.TrimRight(server, "/"), host: host, http: &http.Client{Timeout: 15 * time.Second}}
}

func (c *pairClient) request(ctx context.Context, method, path string, body any) (int, []byte, error) {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, reader)
	if err != nil {
		return 0, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, nil, err
	}
	return resp.StatusCode, raw, nil
}

// pairingError 承载配对接口返回的错误文案。
type pairingError string

func (e pairingError) Error() string { return string(e) }

func responseError(status int, raw []byte) error {
	var body struct {
		Error string `json:"error"`
	}
	detail := strings.TrimSpace(string(raw))
	if json.Unmarshal(raw, &body) == nil && body.Error != "" {
		detail = body.Error
	}
	if detail == "" {
		detail = http.StatusText(status)
	}
	return pairingError(fmt.Sprintf("HTTP %d: %s", status, detail))
}

func (c *pairClient) createCode(ctx context.Context) (pairingCodeResponse, error) {
	status, raw, err := c.request(ctx, http.MethodPost, pairingPath, map[string]any{})
	if err != nil {
		return pairingCodeResponse{}, err
	}
	if status < 200 || status >= 300 {
		return pairingCodeResponse{}, responseError(status, raw)
	}
	var created pairingCodeResponse
	if err := json.Unmarshal(raw, &created); err != nil {
		return pairingCodeResponse{}, err
	}
	if created.Code == "" {
		return pairingCodeResponse{}, pairingError("server returned no pairing code")
	}
	if created.ExpiresInSeconds <= 0 {
		created.ExpiresInSeconds = 300
	}
	return created, nil
}

func (c *pairClient) pairingStatus(ctx context.Context, code string) (pairingStatusResponse, error) {
	status, raw, err := c.request(ctx, http.MethodGet, pairingPath+"?code="+url.QueryEscape(code), nil)
	if err != nil {
		return pairingStatusResponse{}, err
	}
	if status == http.StatusNotFound {
		return pairingStatusResponse{Code: code, Status: "expired"}, nil
	}
	if status < 200 || status >= 300 {
		return pairingStatusResponse{}, responseError(status, raw)
	}
	var parsed pairingStatusResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return pairingStatusResponse{}, err
	}
	if parsed.Status == "" {
		parsed.Status = "pending"
	}
	return parsed, nil
}

func (c *pairClient) deviceByID(ctx context.Context, id string) pairedDevice {
	status, raw, err := c.request(ctx, http.MethodGet, pairingDevicesPath, nil)
	if err == nil && status >= 200 && status < 300 {
		var doc struct {
			Devices []pairedDevice `json:"devices"`
		}
		if json.Unmarshal(raw, &doc) == nil {
			for _, device := range doc.Devices {
				if device.ID == id || device.DeviceID == id {
					return device
				}
			}
		}
	}
	return pairedDevice{ID: id}
}

func (c *pairClient) pendingConnectRequests(ctx context.Context, deviceID string) ([]connectRequest, error) {
	query := url.Values{}
	query.Set("status", "pending")
	if deviceID != "" {
		query.Set("deviceId", deviceID)
	}
	status, raw, err := c.request(ctx, http.MethodGet, connectReqPath+"?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, responseError(status, raw)
	}
	var doc struct {
		Requests []connectRequest `json:"requests"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	return doc.Requests, nil
}

func (c *pairClient) acceptConnectRequest(ctx context.Context, requestID, sessionID string) (acceptedConnectRequest, error) {
	path := connectReqPath + "/" + url.PathEscape(requestID) + "/accept"
	status, raw, err := c.request(ctx, http.MethodPost, path, map[string]string{"sessionId": sessionID})
	if err != nil {
		return acceptedConnectRequest{}, err
	}
	if status < 200 || status >= 300 {
		return acceptedConnectRequest{}, responseError(status, raw)
	}
	var accepted acceptedConnectRequest
	if err := json.Unmarshal(raw, &accepted); err != nil {
		return acceptedConnectRequest{}, err
	}
	if accepted.SessionID == "" {
		accepted.SessionID = sessionID
	}
	return accepted, nil
}

// runRemotePair 是配对主流程：二维码等待绑定 → 显示绑定状态 → 接受手机连接请求。
func runRemotePair(ctx context.Context, client *pairClient, pinnedSession string, out, errOut io.Writer) int {
	device, exitCode := waitForPairedDevice(ctx, client, out, errOut)
	if exitCode != 0 {
		return exitCode
	}
	fmt.Fprintf(out, "\nPaired device: %s (%s · %s)\n", device.name(), device.ID, nonEmpty(device.Platform, "unknown"))
	sessionID, title := remoteSessionChoice(pinnedSession)
	if sessionID != "" {
		fmt.Fprintf(out, "Controlling session: %s %s\n", sessionID, title)
	} else {
		fmt.Fprintln(out, "Controlling session: none yet — start `tnt` in a project folder, then the phone can attach.")
	}
	printSessionList(out)
	fmt.Fprintln(out, "Waiting for the phone to connect (Ctrl+C to stop).")
	watchConnectRequests(ctx, client, device.ID, sessionID, out, errOut)
	if ctx.Err() != nil {
		fmt.Fprintln(out, "\nRemote control stopped.")
		return 130
	}
	return 0
}

func nonEmpty(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// waitForPairedDevice 创建配对码并渲染二维码，过期后自动换新码，直到手机完成绑定或取消。
func waitForPairedDevice(ctx context.Context, client *pairClient, out, errOut io.Writer) (pairedDevice, int) {
	refreshed := false
	for {
		created, err := client.createCode(ctx)
		if err != nil {
			if ctx.Err() != nil {
				fmt.Fprintln(errOut, "\nRemote pairing cancelled.")
				return pairedDevice{}, 130
			}
			fmt.Fprintf(errOut, "error: could not create a pairing code: %v\n", err)
			return pairedDevice{}, 1
		}
		if refreshed {
			fmt.Fprintln(out, "Pairing code expired — generated a new one.")
		}
		refreshed = true
		renderPairingScreen(out, client, created)
		if device, ok := pollPairing(ctx, client, created); ok {
			return device, 0
		}
		if ctx.Err() != nil {
			fmt.Fprintln(errOut, "\nRemote pairing cancelled.")
			return pairedDevice{}, 130
		}
	}
}

// pollPairing 轮询配对码状态：返回 true 表示手机已认领该码。
func pollPairing(ctx context.Context, client *pairClient, created pairingCodeResponse) (pairedDevice, bool) {
	deadline := time.Now().Add(time.Duration(created.ExpiresInSeconds) * time.Second)
	for time.Now().Before(deadline) {
		status, err := client.pairingStatus(ctx, created.Code)
		if err == nil {
			switch status.Status {
			case "paired":
				return client.deviceByID(ctx, status.DeviceID), true
			case "expired":
				return pairedDevice{}, false
			}
		}
		select {
		case <-ctx.Done():
			return pairedDevice{}, false
		case <-time.After(pairingPollInterval):
		}
	}
	return pairedDevice{}, false
}

// renderPairingScreen 打印二维码与配对码；二维码只放协议串，不打印需要复制的链接。
func renderPairingScreen(out io.Writer, client *pairClient, created pairingCodeResponse) {
	payload := created.QRPayload
	if payload == "" {
		payload = "tnt://pair?code=" + url.QueryEscape(created.Code) + "&host=" + url.QueryEscape(client.host)
	}
	fmt.Fprintln(out, "\nScan this QR code with the tnt mobile app to pair this device.")
	if qrText, err := renderQR(payload); err == nil {
		for _, line := range strings.Split(strings.TrimRight(qrText, "\n"), "\n") {
			fmt.Fprintf(out, "  %s\n", line)
		}
	} else {
		fmt.Fprintf(out, "  (QR code unavailable: %v)\n", err)
	}
	ttl := created.ExpiresInSeconds
	fmt.Fprintf(out, "\n  Pairing code: %s · expires in %d:%02d · Ctrl+C to cancel\n", created.Code, ttl/60, ttl%60)
	fmt.Fprintln(out, "  The code refreshes automatically when it expires.")
}

// renderQR 用半块字符渲染二维码；黑模块固定为黑字白底，深色终端也能扫。
func renderQR(payload string) (string, error) {
	code, err := qr.Encode(payload, qr.L)
	if err != nil {
		return "", err
	}
	const border = 2
	size := code.Size + border*2
	black := func(x, y int) bool {
		x, y = x-border, y-border
		return x >= 0 && y >= 0 && x < code.Size && y < code.Size && code.Black(x, y)
	}
	var out strings.Builder
	for y := 0; y < size; y += 2 {
		out.WriteString("\x1b[30;47m")
		for x := 0; x < size; x++ {
			top, bottom := black(x, y), black(x, y+1)
			switch {
			case top && bottom:
				out.WriteString("█")
			case top:
				out.WriteString("▀")
			case bottom:
				out.WriteString("▄")
			default:
				out.WriteString(" ")
			}
		}
		out.WriteString("\x1b[0m\n")
	}
	return out.String(), nil
}

// remoteSessionChoice 选出手机默认操作的会话：显式指定的优先，其次运行中 TUI
// 写入的会话指针，最后取最近的本地会话。
func remoteSessionChoice(pinned string) (string, string) {
	sessions := session.ListSessions(0)
	for _, item := range sessions {
		if pinned != "" && item.SessionID == pinned {
			return item.SessionID, sessionLabel(item.Title, item.FirstUserMessage)
		}
	}
	if pinned != "" {
		return pinned, "(not found locally)"
	}
	if pointer, ok := relay.ReadSessionPointer(); ok {
		for _, item := range sessions {
			if item.SessionID == pointer.SessionID {
				return item.SessionID, sessionLabel(item.Title, item.FirstUserMessage)
			}
		}
		return pointer.SessionID, "(running TUI)"
	}
	if len(sessions) == 0 {
		return "", ""
	}
	return sessions[0].SessionID, sessionLabel(sessions[0].Title, sessions[0].FirstUserMessage)
}

func sessionLabel(title, firstMessage string) string {
	label := strings.TrimSpace(title)
	if label == "" {
		label = strings.TrimSpace(firstMessage)
	}
	if label == "" {
		return "(untitled)"
	}
	return shortenLine(label, 60)
}

func shortenLine(text string, limit int) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit-1]) + "…"
}

func printSessionList(out io.Writer) {
	sessions := session.ListSessions(0)
	if len(sessions) == 0 {
		return
	}
	fmt.Fprintln(out, "Local sessions the phone can attach to:")
	for i, item := range sessions {
		if i >= 5 {
			break
		}
		fmt.Fprintf(out, "  %s  %s\n", item.SessionID, sessionLabel(item.Title, item.FirstUserMessage))
	}
}

// watchConnectRequests 轮询手机发起的连接请求；收到后接受并绑定到本机会话，
// 并把中继授权写入共享文件，由运行中的 TUI 建立宿主端中继循环。
func watchConnectRequests(ctx context.Context, client *pairClient, deviceID, defaultSessionID string, out, errOut io.Writer) {
	latestGrant := ""
	defer func() {
		if latestGrant != "" {
			relay.ClearGrant(latestGrant)
		}
	}()
	for {
		requests, err := client.pendingConnectRequests(ctx, deviceID)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			fmt.Fprintf(errOut, "warning: could not read connect requests: %v\n", err)
		}
		for _, request := range requests {
			sessionID := nonEmpty(request.SessionID, defaultSessionID)
			accepted, err := client.acceptConnectRequest(ctx, request.RequestID, sessionID)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				fmt.Fprintf(errOut, "warning: could not accept connect request %s: %v\n", request.RequestID, err)
				continue
			}
			relayLabel := ""
			if accepted.RelaySession != nil && accepted.RelaySession.SID != "" {
				relayLabel = " · relay " + accepted.RelaySession.SID
				if accepted.RelaySession.Token != "" && accepted.RelaySession.RelayURL != "" {
					grant := relay.Grant{
						SID:       accepted.RelaySession.SID,
						RelayURL:  accepted.RelaySession.RelayURL,
						Token:     accepted.RelaySession.Token,
						SessionID: nonEmpty(accepted.SessionID, sessionID),
						ExpiresAt: accepted.RelaySession.ExpiresAt,
					}
					if err := relay.WriteGrant(grant); err != nil {
						fmt.Fprintf(errOut, "warning: could not hand relay to TUI: %v\n", err)
					} else {
						latestGrant = grant.SID
					}
				}
			}
			fmt.Fprintf(out, "Phone connected to session %s%s\n", nonEmpty(accepted.SessionID, "(none)"), relayLabel)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pairingPollInterval):
		}
	}
}
