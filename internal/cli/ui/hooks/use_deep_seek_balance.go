// DeepSeek 余额查询：读取官方 GET /user/balance；密钥只发往 api.deepseek.com，
// 不记日志、不从 hook 返回。主机的判断先于 provider id：DeepSeek 官方 API 上的模型
// 也可能经由 Anthropic 兼容路由（provider 为 anthropic、apiBase 带 /anthropic/v1）配置，
// 在那里同样有余额。
//
// 来源：extensions/cli/src/ui/hooks/useDeepSeekBalance.ts
package hooks

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// BalanceModel 是余额查询所需的模型配置切片。
type BalanceModel struct {
	Provider string
	APIBase  string
	APIKey   string
}

// DeepSeekBalance 是一种币种的余额。
type DeepSeekBalance struct {
	Currency string `json:"currency"`
	Total    string `json:"total"`
}

const deepSeekBalanceRefreshMs = 5 * 60 * 1000

// BalanceFetcher 把请求发给服务端；nil 时使用 http.DefaultClient。
type BalanceFetcher func(req *http.Request) (*http.Response, error)

func isDeepSeekHost(hostname string) bool {
	return strings.EqualFold(hostname, "api.deepseek.com")
}

// jsNumberEqualsZero 复刻 TS `Number(value) === 0`：空串为 0，非数字为 NaN（非 0）。
func jsNumberEqualsZero(value string) bool {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return true
	}
	parsed, err := strconv.ParseFloat(trimmed, 64)
	return err == nil && parsed == 0
}

// FetchDeepSeekBalance 查询余额；任何失败都返回空列表（对应 TS 的吞错 []）。
func FetchDeepSeekBalance(model BalanceModel, fetcher BalanceFetcher, signal context.Context) []DeepSeekBalance {
	if model.APIBase == "" || model.APIKey == "" {
		return []DeepSeekBalance{}
	}
	api, err := url.Parse(model.APIBase)
	if err != nil {
		return []DeepSeekBalance{}
	}
	if !isDeepSeekHost(api.Hostname()) {
		return []DeepSeekBalance{}
	}
	if fetcher == nil {
		fetcher = http.DefaultClient.Do
	}
	if signal == nil {
		var cancel context.CancelFunc
		signal, cancel = context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
	}
	target := api.Scheme + "://" + api.Host + "/user/balance"
	req, err := http.NewRequestWithContext(signal, http.MethodGet, target, nil)
	if err != nil {
		return []DeepSeekBalance{}
	}
	req.Header.Set("Authorization", "Bearer "+model.APIKey)

	resp, err := fetcher(req)
	if err != nil {
		return []DeepSeekBalance{}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return []DeepSeekBalance{}
	}
	var body struct {
		BalanceInfos []map[string]any `json:"balance_infos"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return []DeepSeekBalance{}
	}
	out := make([]DeepSeekBalance, 0, len(body.BalanceInfos))
	for _, item := range body.BalanceInfos {
		currency, okCurrency := item["currency"].(string)
		total, okTotal := item["total_balance"].(string)
		if !okCurrency || !okTotal {
			continue
		}
		// DeepSeek 在密钥用尽后返回 "-0.00"：归一化为普通 0.00，状态行不像欠债。
		if jsNumberEqualsZero(total) {
			total = "0.00"
		}
		out = append(out, DeepSeekBalance{Currency: currency, Total: total})
	}
	return out
}

// DeepSeekBalanceWatcher 对应 useDeepSeekBalance：模型变化时立即拉取并每 5 分钟刷新。
type DeepSeekBalanceWatcher struct {
	mu      sync.Mutex
	fetcher BalanceFetcher
	balance []DeepSeekBalance
	cancel  context.CancelFunc
	key     string
}

// UseDeepSeekBalance 创建余额监听器并立即按 model 启动（TS 的 useState + useEffect）。
func UseDeepSeekBalance(model *BalanceModel) *DeepSeekBalanceWatcher {
	return UseDeepSeekBalanceWithFetcher(model, nil)
}

// UseDeepSeekBalanceWithFetcher 允许注入自定义 fetcher（测试用）。
func UseDeepSeekBalanceWithFetcher(model *BalanceModel, fetcher BalanceFetcher) *DeepSeekBalanceWatcher {
	watcher := &DeepSeekBalanceWatcher{fetcher: fetcher, balance: []DeepSeekBalance{}}
	watcher.UpdateModel(model)
	return watcher
}

// UpdateModel 对应模型三元组（provider/apiBase/apiKey）变化时的重订阅。
func (w *DeepSeekBalanceWatcher) UpdateModel(model *BalanceModel) {
	key := ""
	var apiBase, apiKey string
	if model != nil {
		apiBase, apiKey = model.APIBase, model.APIKey
		key = model.Provider + "\x00" + apiBase + "\x00" + apiKey
	}
	w.mu.Lock()
	if w.key == key {
		w.mu.Unlock()
		return
	}
	w.key = key
	if w.cancel != nil {
		w.cancel()
		w.cancel = nil
	}
	if apiBase == "" || apiKey == "" {
		w.balance = []DeepSeekBalance{}
		w.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	w.cancel = cancel
	w.mu.Unlock()

	snapshot := *model
	load := func() {
		next := FetchDeepSeekBalance(snapshot, w.fetcher, ctx)
		if ctx.Err() != nil {
			return
		}
		w.mu.Lock()
		if w.key == key {
			w.balance = next
		}
		w.mu.Unlock()
	}
	go func() {
		load()
		ticker := time.NewTicker(deepSeekBalanceRefreshMs * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				load()
			}
		}
	}()
}

// Balance 返回最近一次成功拉取的余额列表。
func (w *DeepSeekBalanceWatcher) Balance() []DeepSeekBalance {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]DeepSeekBalance(nil), w.balance...)
}

// Stop 停止后台刷新（对应组件卸载清理）。
func (w *DeepSeekBalanceWatcher) Stop() {
	w.mu.Lock()
	cancel := w.cancel
	w.cancel = nil
	w.key = "\x00stopped"
	w.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}
