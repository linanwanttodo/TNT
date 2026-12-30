// 文件用途：各家 provider 的余额/额度查询、厂商解析与排序；没有余额接口的厂商给出页面指引。
// 来源：core/quota/providers.ts
package quota

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/user"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// QuotaAccount 是一个已配置厂商的额度查询凭据。
type QuotaAccount struct {
	Provider string `json:"provider"`
	APIKey   string `json:"apiKey,omitempty"`
	APIBase  string `json:"apiBase,omitempty"`
}

// QuotaStatus 是额度查询结果状态。
type QuotaStatus string

const (
	QuotaStatusOK          QuotaStatus = "ok"
	QuotaStatusUnknown     QuotaStatus = "unknown"
	QuotaStatusNoKey       QuotaStatus = "no-key"
	QuotaStatusUnsupported QuotaStatus = "unsupported"
)

// QuotaLine 是额度面板的一行。
type QuotaLine struct {
	Provider  string      `json:"provider"`
	Label     string      `json:"label"`
	Value     string      `json:"value"`
	Detail    string      `json:"detail,omitempty"`
	Status    QuotaStatus `json:"status"`
	Remaining *float64    `json:"remaining,omitempty"`
	Sort      *int        `json:"sort,omitempty"`
}

// QuotaSortMode 是额度面板的排序方式。
type QuotaSortMode string

const (
	QuotaSortDefault QuotaSortMode = "default"
	QuotaSortName    QuotaSortMode = "name"
	QuotaSortBalance QuotaSortMode = "balance"
)

var displayNames = map[string]string{
	"deepseek":    "DeepSeek",
	"openrouter":  "OpenRouter",
	"opencode-go": "OpenCode Go",
	"opencode":    "OpenCode Zen",
	"moonshot":    "Moonshot Kimi",
	"siliconflow": "SiliconFlow",
	"openai":      "OpenAI",
	"anthropic":   "Anthropic",
	"gemini":      "Google Gemini",
	"zhipu":       "Zhipu GLM",
	"dashscope":   "Qwen / DashScope",
	"minimax":     "MiniMax",
	"xiaomi":      "Xiaomi MiMo",
	"groq":        "Groq",
	"together":    "Together AI",
	"fireworks":   "Fireworks AI",
	"mistral":     "Mistral AI",
	"nebius":      "Nebius AI",
	"stepfun":     "StepFun",
	"baichuan":    "Baichuan",
	"01ai":        "01.AI",
}

var defaultBases = map[string]string{
	"deepseek":    "https://api.deepseek.com",
	"openrouter":  "https://openrouter.ai/api/v1",
	"openai":      "https://api.openai.com/v1",
	"anthropic":   "https://api.anthropic.com",
	"opencode-go": "https://opencode.ai/zen/go/v1",
	"opencode":    "https://opencode.ai/zen/v1",
	"moonshot":    "https://api.moonshot.cn/v1",
	"siliconflow": "https://api.siliconflow.cn/v1",
}

// hostVendors 是 provider 字段泛化时用 host 识别厂商的规则。
var hostVendors = []struct {
	pattern *regexp.Regexp
	vendor  string
}{
	{regexp.MustCompile(`(?i)^api\.deepseek\.com$`), "deepseek"},
	{regexp.MustCompile(`(?i)^openrouter\.ai$`), "openrouter"},
	{regexp.MustCompile(`(?i)^api\.openai\.com$`), "openai"},
	{regexp.MustCompile(`(?i)^api\.anthropic\.com$`), "anthropic"},
	{regexp.MustCompile(`(?i)^generativelanguage\.googleapis\.com$`), "gemini"},
	{regexp.MustCompile(`(?i)^api\.moonshot\.cn$`), "moonshot"},
	{regexp.MustCompile(`(?i)^api\.siliconflow\.cn$`), "siliconflow"},
	{regexp.MustCompile(`(?i)^api\.z\.ai$`), "zhipu"},
	{regexp.MustCompile(`(?i)^open\.bigmodel\.cn$`), "zhipu"},
	{regexp.MustCompile(`(?i)^dashscope\.aliyuncs\.com$`), "dashscope"},
	{regexp.MustCompile(`(?i)^api\.minimax`), "minimax"},
	{regexp.MustCompile(`(?i)^api\.xiaomimimo\.com$`), "xiaomi"},
	{regexp.MustCompile(`(?i)^api\.groq\.com$`), "groq"},
	{regexp.MustCompile(`(?i)^api\.together\.xyz$`), "together"},
	{regexp.MustCompile(`(?i)^api\.fireworks\.ai$`), "fireworks"},
	{regexp.MustCompile(`(?i)^api\.mistral\.ai$`), "mistral"},
	{regexp.MustCompile(`(?i)^api\.tokenfactory\.nebius\.com$`), "nebius"},
	{regexp.MustCompile(`(?i)^api\.stepfun\.com$`), "stepfun"},
	{regexp.MustCompile(`(?i)^api\.baichuan-ai\.com$`), "baichuan"},
	{regexp.MustCompile(`(?i)^api\.lingyiwanwu\.com$`), "01ai"},
}

var checkConsole = map[string]string{
	"openai":    "platform.openai.com/usage",
	"anthropic": "console.anthropic.com/settings/usage",
	"gemini":    "aistudio.google.com/usage",
	"zhipu":     "open.bigmodel.cn/usercenter",
	"dashscope": "bailian.console.aliyun.com",
	"minimax":   "platform.minimaxi.com",
	"xiaomi":    "platform.xiaomimimo.com",
	"groq":      "console.groq.com/settings/billing",
	"together":  "api.together.ai/settings/billing",
	"fireworks": "fireworks.ai/account/billing",
	"mistral":   "console.mistral.ai/billing",
	"nebius":    "console.nebius.ai",
	"stepfun":   "platform.stepfun.com",
	"baichuan":  "platform.baichuan-ai.com",
	"01ai":      "platform.lingyiwanwu.com",
}

// fetchFunc 对应可注入的 fetch：默认使用 http.DefaultClient.Do。
type fetchFunc func(req *http.Request) (*http.Response, error)

// FetchFunc 是导出的 fetch 注入类型，供测试与调用方替换网络层。
type FetchFunc = fetchFunc

func hostOf(apiBase string) string {
	if apiBase == "" {
		return ""
	}
	parsed, err := url.Parse(apiBase)
	if err != nil || parsed.Host == "" {
		return ""
	}
	return strings.ToLower(parsed.Hostname())
}

// ResolveQuotaProvider 解析实际查询额度的厂商；预设 provider=openai + 厂商 URL 时以 URL 为准。
func ResolveQuotaProvider(provider string, apiBase string) string {
	normalized := strings.ToLower(strings.TrimSpace(provider))
	host := hostOf(apiBase)
	path := ""
	if parsed, err := url.Parse(apiBase); err == nil && apiBase != "" {
		path = strings.ToLower(parsed.Path)
	}
	if host == "opencode.ai" {
		if strings.Contains(path, "/go") {
			return "opencode-go"
		}
		return "opencode"
	}
	if normalized == "opencode" {
		if strings.Contains(path, "/go") {
			return "opencode-go"
		}
		return "opencode"
	}
	if host != "" {
		for _, entry := range hostVendors {
			if entry.pattern.MatchString(host) {
				return entry.vendor
			}
		}
	}
	switch normalized {
	case "qwen", "dashscope":
		return "dashscope"
	case "01.ai", "lingyiwanwu":
		return "01ai"
	case "google", "google-generative-ai":
		return "gemini"
	case "glm":
		return "zhipu"
	}
	if normalized != "" {
		return normalized
	}
	return "unknown"
}

// QuotaLabel 返回厂商展示名；未知厂商原样返回。
func QuotaLabel(provider string) string {
	if label, ok := displayNames[provider]; ok {
		return label
	}
	return provider
}

func baseOf(account QuotaAccount, provider string) string {
	base := account.APIBase
	if base == "" {
		base = defaultBases[provider]
	}
	return strings.TrimRight(base, "/")
}

func authHeaders(account QuotaAccount) map[string]string {
	return map[string]string{"Authorization": "Bearer " + account.APIKey}
}

func getJSON(target string, headers map[string]string, fetch fetchFunc) any {
	req, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		return nil
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := fetch(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil
	}
	var parsed any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil
	}
	return parsed
}

func asObject(value any) map[string]any {
	if object, ok := value.(map[string]any); ok {
		return object
	}
	return nil
}

func field(object map[string]any, key string) (any, bool) {
	if object == nil {
		return nil, false
	}
	value, ok := object[key]
	return value, ok
}

func jsString(value any) string {
	switch v := value.(type) {
	case nil:
		return "null"
	case string:
		return v
	case bool:
		if v {
			return "true"
		}
		return "false"
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case json.Number:
		return v.String()
	default:
		return fmt.Sprint(v)
	}
}

func jsTruthy(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case string:
		return v != ""
	case bool:
		return v
	case float64:
		return v != 0 && !math.IsNaN(v)
	default:
		return true
	}
}

func toNumber(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, !math.IsNaN(v)
	case json.Number:
		parsed, err := v.Float64()
		return parsed, err == nil
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return 0, false
		}
		return parsed, !math.IsNaN(parsed)
	case int:
		return float64(v), true
	default:
		return 0, false
	}
}

func numberOrZero(value any) float64 {
	if parsed, ok := toNumber(value); ok {
		return parsed
	}
	return 0
}

func finitePointer(value any) *float64 {
	parsed, ok := toNumber(value)
	if !ok || math.IsInf(parsed, 0) || math.IsNaN(parsed) {
		return nil
	}
	return &parsed
}

func newLine(provider string, status QuotaStatus, value string, detail string, remaining *float64) QuotaLine {
	return QuotaLine{
		Provider:  provider,
		Label:     QuotaLabel(provider),
		Value:     value,
		Detail:    detail,
		Status:    status,
		Remaining: remaining,
	}
}

func notAvailable(provider string, status QuotaStatus, detail string) QuotaLine {
	return newLine(provider, status, i18n.T("quota.notAvailable", nil), detail, nil)
}

func deepseekQuota(account QuotaAccount, fetch fetchFunc) QuotaLine {
	const provider = "deepseek"
	if account.APIKey == "" {
		return notAvailable(provider, QuotaStatusNoKey, i18n.T("quota.noKey", nil))
	}
	body := asObject(getJSON(baseOf(account, provider)+"/user/balance", authHeaders(account), fetch))
	var info map[string]any
	if infos, ok := field(body, "balance_infos"); ok {
		if list, ok := infos.([]any); ok && len(list) > 0 {
			info = asObject(list[0])
		}
	}
	if info == nil {
		return notAvailable(provider, QuotaStatusUnknown, i18n.T("quota.unavailable", nil))
	}
	totalBalance, _ := field(info, "total_balance")
	currency, _ := field(info, "currency")
	value := strings.TrimSpace(jsString(totalBalance) + " " + jsString(currency))
	detail := ""
	if topped, ok := field(info, "topped_up_balance"); ok && jsTruthy(topped) {
		granted, _ := field(info, "granted_balance")
		detail = "topped up " + jsString(topped) + ", granted " + jsString(granted)
	}
	remaining := finitePointer(totalBalance)
	return newLine(provider, QuotaStatusOK, value, detail, remaining)
}

func openrouterQuota(account QuotaAccount, fetch fetchFunc) QuotaLine {
	const provider = "openrouter"
	if account.APIKey == "" {
		return notAvailable(provider, QuotaStatusNoKey, i18n.T("quota.noKey", nil))
	}
	body := asObject(getJSON(baseOf(account, provider)+"/credits", authHeaders(account), fetch))
	data := asObject(func() any {
		value, _ := field(body, "data")
		return value
	}())
	if data == nil {
		return notAvailable(provider, QuotaStatusUnknown, i18n.T("quota.unavailable", nil))
	}
	totalCredits, _ := field(data, "total_credits")
	totalUsage, _ := field(data, "total_usage")
	total := numberOrZero(totalCredits)
	used := numberOrZero(totalUsage)
	left := total - used
	value := fmt.Sprintf("$%.2f left", left)
	detail := fmt.Sprintf("total $%.2f, used $%.2f", total, used)
	return newLine(provider, QuotaStatusOK, value, detail, &left)
}

func moonshotQuota(account QuotaAccount, fetch fetchFunc) QuotaLine {
	const provider = "moonshot"
	if account.APIKey == "" {
		return notAvailable(provider, QuotaStatusNoKey, i18n.T("quota.noKey", nil))
	}
	body := asObject(getJSON(baseOf(account, provider)+"/users/me/balance", authHeaders(account), fetch))
	raw, _ := field(body, "data")
	info := asObject(raw)
	if info == nil {
		return notAvailable(provider, QuotaStatusUnknown, i18n.T("quota.unavailable", nil))
	}
	availableValue, hasAvailable := field(info, "available_balance")
	display := "?"
	if hasAvailable && availableValue != nil {
		display = jsString(availableValue)
	}
	parts := []string{}
	if voucher, ok := field(info, "voucher_balance"); ok && voucher != nil {
		parts = append(parts, "voucher "+jsString(voucher))
	}
	if cash, ok := field(info, "cash_balance"); ok && cash != nil {
		parts = append(parts, "cash "+jsString(cash))
	}
	detail := ""
	if len(parts) > 0 {
		detail = strings.Join(parts, ", ")
	}
	remaining := finitePointer(availableValue)
	return newLine(provider, QuotaStatusOK, display+" available", detail, remaining)
}

func siliconflowQuota(account QuotaAccount, fetch fetchFunc) QuotaLine {
	const provider = "siliconflow"
	if account.APIKey == "" {
		return notAvailable(provider, QuotaStatusNoKey, i18n.T("quota.noKey", nil))
	}
	body := asObject(getJSON(baseOf(account, provider)+"/user/info", authHeaders(account), fetch))
	raw, _ := field(body, "data")
	info := asObject(raw)
	if info == nil {
		return notAvailable(provider, QuotaStatusUnknown, i18n.T("quota.unavailable", nil))
	}
	balance, hasBalance := field(info, "balance")
	if !hasBalance || balance == nil {
		balance, hasBalance = field(info, "totalBalance")
	}
	if !hasBalance || balance == nil {
		return notAvailable(provider, QuotaStatusUnknown, i18n.T("quota.unavailable", nil))
	}
	detail := ""
	if charge, ok := field(info, "chargeBalance"); ok && charge != nil {
		detail = "recharged " + jsString(charge)
	}
	return newLine(provider, QuotaStatusOK, jsString(balance), detail, finitePointer(balance))
}

// openCodeSessionID 是 OpenCode 按设备统计免费额度的会话 id，与 adapter 请求头一致。
func openCodeSessionID() string {
	if installID := os.Getenv("TNT_INSTALL_ID"); installID != "" {
		return installID
	}
	username := "tnt"
	if current, err := user.Current(); err == nil && current.Username != "" {
		username = current.Username
	}
	hostname, _ := os.Hostname()
	sum := sha256.Sum256([]byte(hostname + ":" + username))
	return hex.EncodeToString(sum[:])[:32]
}

func opencodeQuota(account QuotaAccount, fetch fetchFunc, goProvider bool) QuotaLine {
	provider := "opencode"
	if goProvider {
		provider = "opencode-go"
	}
	if !goProvider {
		return notAvailable(provider, QuotaStatusUnsupported, i18n.T("quota.opencodeZen", nil))
	}
	if account.APIKey == "" {
		return notAvailable(provider, QuotaStatusNoKey, i18n.T("quota.opencodeGoLogin", nil))
	}
	headers := authHeaders(account)
	headers["x-opencode-session"] = openCodeSessionID()
	body := asObject(getJSON(baseOf(account, provider)+"/usage", headers, fetch))
	if body == nil {
		return notAvailable(provider, QuotaStatusUnknown, i18n.T("quota.unavailable", nil))
	}
	usage := body
	if raw, ok := field(body, "usage"); ok {
		if nested := asObject(raw); nested != nil {
			usage = nested
		}
	}
	parts := []string{}
	for _, key := range []string{"rolling", "weekly", "monthly"} {
		raw, ok := field(usage, key)
		if !ok {
			continue
		}
		window := asObject(raw)
		if window == nil {
			continue
		}
		percentValue, _ := field(window, "percent")
		percent, ok := percentValue.(float64)
		if !ok {
			continue
		}
		left := math.Max(0, 100-percent)
		rounded := strconv.FormatFloat(math.Round(left*10)/10, 'f', -1, 64)
		parts = append(parts, key+" "+rounded+"% left")
	}
	status := QuotaStatusUnknown
	value := i18n.T("quota.notAvailable", nil)
	detail := i18n.T("quota.unavailable", nil)
	if len(parts) > 0 {
		status = QuotaStatusOK
		value = strings.Join(parts, " · ")
		detail = i18n.T("quota.opencodeGoPlan", nil)
	}
	return newLine(provider, status, value, detail, nil)
}

// unsupportedQuota 为没有余额接口的厂商给出控制台链接或无接口说明。
func unsupportedQuota(provider string) QuotaLine {
	consoleURL, ok := checkConsole[provider]
	detail := i18n.T("quota.noBalanceApi", nil)
	if ok {
		detail = i18n.T("quota.checkConsole", map[string]any{"url": consoleURL})
	}
	return notAvailable(provider, QuotaStatusUnsupported, detail)
}

// QuotaProviderOrder 是默认展示顺序。
func QuotaProviderOrder() []string {
	return []string{"deepseek", "moonshot", "siliconflow", "openrouter", "opencode-go", "opencode"}
}

// FetchQuotaLine 查询单个账户的额度行；默认网络实现是 http.DefaultClient。
func FetchQuotaLine(account QuotaAccount, fetchImpl ...FetchFunc) QuotaLine {
	fetch := http.DefaultClient.Do
	if len(fetchImpl) > 0 && fetchImpl[0] != nil {
		fetch = fetchImpl[0]
	}
	provider := ResolveQuotaProvider(account.Provider, account.APIBase)
	resolved := account
	resolved.Provider = provider
	switch provider {
	case "deepseek":
		return deepseekQuota(resolved, fetch)
	case "openrouter":
		return openrouterQuota(resolved, fetch)
	case "moonshot":
		return moonshotQuota(resolved, fetch)
	case "siliconflow":
		return siliconflowQuota(resolved, fetch)
	case "opencode-go":
		return opencodeQuota(resolved, fetch, true)
	case "opencode":
		return opencodeQuota(resolved, fetch, false)
	default:
		return unsupportedQuota(provider)
	}
}

func compareLabels(a, b string) int {
	if result := strings.Compare(strings.ToLower(a), strings.ToLower(b)); result != 0 {
		return result
	}
	return strings.Compare(a, b)
}

// SortQuotaLines 返回按指定模式排序的新切片（不修改入参）。
func SortQuotaLines(lines []QuotaLine, mode QuotaSortMode) []QuotaLine {
	order := QuotaProviderOrder()
	rank := func(provider string) int {
		for index, candidate := range order {
			if candidate == provider {
				return index
			}
		}
		return len(order)
	}
	sorted := append([]QuotaLine(nil), lines...)
	switch mode {
	case QuotaSortName:
		sort.SliceStable(sorted, func(i, j int) bool {
			return compareLabels(sorted[i].Label, sorted[j].Label) < 0
		})
	case QuotaSortBalance:
		sort.SliceStable(sorted, func(i, j int) bool {
			a, b := sorted[i], sorted[j]
			if a.Remaining != nil && b.Remaining != nil {
				return *a.Remaining > *b.Remaining
			}
			if (a.Remaining != nil) != (b.Remaining != nil) {
				return a.Remaining != nil
			}
			return compareLabels(a.Label, b.Label) < 0
		})
	default:
		sort.SliceStable(sorted, func(i, j int) bool {
			if ra, rb := rank(sorted[i].Provider), rank(sorted[j].Provider); ra != rb {
				return ra < rb
			}
			return compareLabels(sorted[i].Label, sorted[j].Label) < 0
		})
	}
	return sorted
}

// FetchQuotasOptions 是批量查询额度选项。
type FetchQuotasOptions struct {
	FetchImpl FetchFunc
	Sort      QuotaSortMode
}

// FetchQuotas 并发查询账号额度，按解析后的厂商去重后排序返回。
func FetchQuotas(accounts []QuotaAccount, options ...FetchQuotasOptions) []QuotaLine {
	opts := FetchQuotasOptions{}
	if len(options) > 0 {
		opts = options[0]
	}
	fetch := opts.FetchImpl
	if fetch == nil {
		fetch = http.DefaultClient.Do
	}
	seen := map[string]struct{}{}
	unique := []QuotaAccount{}
	for _, account := range accounts {
		key := ResolveQuotaProvider(account.Provider, account.APIBase)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		unique = append(unique, account)
	}
	lines := make([]QuotaLine, len(unique))
	done := make(chan struct{}, len(unique))
	for index, account := range unique {
		go func(index int, account QuotaAccount) {
			lines[index] = FetchQuotaLine(account, fetch)
			done <- struct{}{}
		}(index, account)
	}
	for range unique {
		<-done
	}
	sortMode := opts.Sort
	if sortMode == "" {
		sortMode = QuotaSortDefault
	}
	return SortQuotaLines(lines, sortMode)
}
