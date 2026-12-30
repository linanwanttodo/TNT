// 检索基准的标注数据。
//
// 真值是一对 (file, marker) 而不是行号：marker 是指向文件里只出现一次的短语，harness 在
// 运行时把它解析成行号。夹具一改，标注就跟着走，不会悄悄留下过期行号；marker 不再唯一或
// 消失时 "解析到唯一一行" 的用例会失败。
//
// 轨道按工具的答案形态划分，避免两个工具在量同一件事：
//   - symbol       代码里确实存在的标识符
//   - phrase       只活在注释或文档里的措辞
//   - near-miss    查询词也出现在干扰文件里，答案顺序决定分数
//   - cross-file   定义与调用点，两者都属于答案
//   - file-pattern 哪些文件匹配路径 glob
//
// 来源：extensions/cli/eval/retrieval/labels.ts
package retrieval

// Track 是查询的类别。
type Track string

const (
	TrackSymbol      Track = "symbol"
	TrackPhrase      Track = "phrase"
	TrackNearMiss    Track = "near-miss"
	TrackCrossFile   Track = "cross-file"
	TrackFilePattern Track = "file-pattern"
)

// ToolName 是被测工具名。
type ToolName string

const (
	ToolCodebaseSearch ToolName = "CodebaseSearch"
	ToolSearch         ToolName = "Search"
	ToolGlob           ToolName = "Glob"
)

// RecallAt 是一个工具最多返回多少个文件后答案不再计入。
const RecallAt = 8

// Expectation 是一条标注。
type Expectation struct {
	// File 相对语料根，正斜杠。
	File string `json:"file"`
	// Marker 在 File 中被标注行上唯一的短语。
	Marker string `json:"marker"`
}

// EvalQuery 是一条评测查询。
type EvalQuery struct {
	ID    string   `json:"id"`
	Track Track    `json:"track"`
	Tool  ToolName `json:"tool"`
	// Query 是模型会传给工具的文本。
	Query string `json:"query"`
	// AnyOf 为真时任一标注命中即可——两个文件都确实回答了同一问题时使用。
	AnyOf  bool          `json:"anyOf,omitempty"`
	Expect []Expectation `json:"expect"`
}

const (
	cacheFile    = "src/cache/ttlCache.ts"
	cacheSpec    = "src/cache/ttlCache.test.ts"
	flightFile   = "src/cache/singleFlight.ts"
	refundFile   = "src/billing/refund.ts"
	gatewayFile  = "src/billing/gatewayClient.ts"
	retryFile    = "src/billing/retryPolicy.ts"
	ordersFile   = "src/orders/orderService.ts"
	pagingFile   = "src/orders/pagination.ts"
	settingsFile = "src/config/settings.ts"
	clockFile    = "src/util/clock.ts"
	archFile     = "docs/architecture.md"
	runbookFile  = "docs/runbook.md"
)

func exp(file, marker string) Expectation { return Expectation{File: file, Marker: marker} }

// Queries 是标注的查询集合。
var Queries = []EvalQuery{
	// --- CodebaseSearch, symbols ---
	{ID: "cb-refund-limit", Track: TrackSymbol, Tool: ToolCodebaseSearch, Query: "PARTIAL_REFUND_LIMIT",
		Expect: []Expectation{exp(refundFile, "export const PARTIAL_REFUND_LIMIT")}},
	{ID: "cb-backoff", Track: TrackSymbol, Tool: ToolCodebaseSearch, Query: "withBackoff",
		Expect: []Expectation{exp(retryFile, "export async function withBackoff")}},
	{ID: "cb-cursor", Track: TrackSymbol, Tool: ToolCodebaseSearch, Query: "cursorFor",
		Expect: []Expectation{exp(pagingFile, "export function cursorFor")}},
	{ID: "cb-ttl-default", Track: TrackSymbol, Tool: ToolCodebaseSearch, Query: "DEFAULT_TTL_MS",
		Expect: []Expectation{exp(cacheFile, "export const DEFAULT_TTL_MS")}},
	{ID: "cb-settings", Track: TrackSymbol, Tool: ToolCodebaseSearch, Query: "loadSettings",
		Expect: []Expectation{exp(settingsFile, "export function loadSettings")}},

	// --- CodebaseSearch, wording that only exists in prose ---
	{ID: "cb-cache-forgets", Track: TrackPhrase, Tool: ToolCodebaseSearch, Query: "map that forgets its own entries",
		Expect: []Expectation{exp(cacheFile, "A map that forgets its own entries")}},
	{ID: "cb-second-approver", Track: TrackPhrase, Tool: ToolCodebaseSearch, Query: "refund needs a second approver", AnyOf: true,
		Expect: []Expectation{
			exp(refundFile, "A refund above the limit needs a second approver"),
			exp(archFile, "needs a second approver"),
		}},
	{ID: "cb-one-load-per-key", Track: TrackPhrase, Tool: ToolCodebaseSearch, Query: "one in-flight load per key", AnyOf: true,
		Expect: []Expectation{
			exp(flightFile, "One in-flight load per key"),
			exp(archFile, "keeps one in-flight"),
		}},
	{ID: "cb-advance-clock", Track: TrackPhrase, Tool: ToolCodebaseSearch, Query: "a clock the tests can advance",
		Expect: []Expectation{exp(clockFile, "A clock the tests can advance")}},
	{ID: "cb-idempotency", Track: TrackPhrase, Tool: ToolCodebaseSearch, Query: "charged once per idempotency key",
		Expect: []Expectation{exp(gatewayFile, "The card is charged once per idempotency key")}},

	// --- CodebaseSearch, with a distractor in the same run ---
	{ID: "cb-ttl-expiry", Track: TrackNearMiss, Tool: ToolCodebaseSearch, Query: "drops a value written before the window",
		Expect: []Expectation{exp(cacheSpec, "drops a value written before the window")}},
	{ID: "cb-ttl-window", Track: TrackNearMiss, Tool: ToolCodebaseSearch, Query: "ttl expiry older than window",
		Expect: []Expectation{exp(cacheFile, "one older than the ttl drops it")}},
	{ID: "cb-refund-limit-why", Track: TrackNearMiss, Tool: ToolCodebaseSearch, Query: "refund limit control not a tuning knob",
		Expect: []Expectation{exp(runbookFile, "a control, not a tuning knob")}},
	{ID: "cb-retry-wait", Track: TrackNearMiss, Tool: ToolCodebaseSearch, Query: "wait doubles per attempt",
		Expect: []Expectation{exp(retryFile, "Retries a call whose transient failure")}},
	{ID: "cb-decline-not-transient", Track: TrackNearMiss, Tool: ToolCodebaseSearch, Query: "decline that is not transient",
		Expect: []Expectation{exp(runbookFile, "not transient, the retry ceiling will not help")}},

	// --- CodebaseSearch, definition and caller both belong ---
	{ID: "cb-refund-callers", Track: TrackCrossFile, Tool: ToolCodebaseSearch, Query: "issueRefund",
		Expect: []Expectation{
			exp(refundFile, "export async function issueRefund"),
			exp(ordersFile, "await issueRefund"),
		}},
	{ID: "cb-flight-wiring", Track: TrackCrossFile, Tool: ToolCodebaseSearch, Query: "SingleFlight",
		Expect: []Expectation{
			exp(flightFile, "export class SingleFlight"),
			exp(settingsFile, "new SingleFlight(cache)"),
		}},
	{ID: "cb-cache-consumers", Track: TrackCrossFile, Tool: ToolCodebaseSearch, Query: "TtlCache",
		Expect: []Expectation{
			exp(cacheFile, "export class TtlCache"),
			exp(flightFile, "private readonly cache: TtlCache<T>"),
		}},
	{ID: "cb-page-cursor", Track: TrackCrossFile, Tool: ToolCodebaseSearch, Query: "DEFAULT_PAGE_SIZE",
		Expect: []Expectation{
			exp(pagingFile, "export const DEFAULT_PAGE_SIZE"),
			exp(ordersFile, "size = DEFAULT_PAGE_SIZE"),
		}},

	// --- Search: the tool that is asked for exact patterns ---
	{ID: "se-refund-limit", Track: TrackSymbol, Tool: ToolSearch, Query: "PARTIAL_REFUND_LIMIT",
		Expect: []Expectation{
			exp(refundFile, "export const PARTIAL_REFUND_LIMIT"),
			exp(archFile, "`PARTIAL_REFUND_LIMIT`"),
		}},
	{ID: "se-env-var", Track: TrackSymbol, Tool: ToolSearch, Query: "RELAY_TTL_MS",
		Expect: []Expectation{
			exp(settingsFile, "env.RELAY_TTL_MS"),
			exp(runbookFile, "Increase `RELAY_TTL_MS` and restart"),
		}},
	{ID: "se-approver", Track: TrackPhrase, Tool: ToolSearch, Query: "approver", AnyOf: true,
		Expect: []Expectation{
			exp(refundFile, "approver?: string"),
			exp(runbookFile, "Re-issue the refund with an approver"),
		}},
	{ID: "se-doubling", Track: TrackSymbol, Tool: ToolSearch, Query: "2 \\*\\* attempt",
		Expect: []Expectation{exp(retryFile, "BASE_DELAY_MS * 2 ** attempt")}},
	{ID: "se-export-class", Track: TrackCrossFile, Tool: ToolSearch, Query: "^export class",
		Expect: []Expectation{
			exp(cacheFile, "export class TtlCache"),
			exp(gatewayFile, "export class GatewayClient"),
			exp(flightFile, "export class SingleFlight"),
		}},
	{ID: "se-page-size", Track: TrackNearMiss, Tool: ToolSearch, Query: "DEFAULT_PAGE_SIZE",
		Expect: []Expectation{
			exp(pagingFile, "export const DEFAULT_PAGE_SIZE"),
			exp(ordersFile, "size = DEFAULT_PAGE_SIZE"),
		}},
	// 文档里也点名同一个常量；上限是在代码里设的。
	{ID: "se-attempts", Track: TrackNearMiss, Tool: ToolSearch, Query: "MAX_ATTEMPTS",
		Expect: []Expectation{exp(retryFile, "export const MAX_ATTEMPTS = 4;")}},
	{ID: "se-forgets-phrase", Track: TrackPhrase, Tool: ToolSearch, Query: "forgets its own entries", AnyOf: true,
		Expect: []Expectation{
			exp(cacheFile, "A map that forgets its own entries"),
			exp(archFile, "The cache forgets its own entries"),
		}},
	{ID: "se-ttl-usage", Track: TrackCrossFile, Tool: ToolSearch, Query: "TtlCache",
		Expect: []Expectation{
			exp(cacheFile, "export class TtlCache"),
			exp(flightFile, "cache: TtlCache<T>"),
			exp(settingsFile, "new TtlCache<string>"),
		}},

	// --- Glob: which files exist, not what they say ---
	{ID: "gb-cache-files", Track: TrackFilePattern, Tool: ToolGlob, Query: "**/ttlCache*",
		Expect: []Expectation{
			exp(cacheFile, "export class TtlCache"),
			exp(cacheSpec, `describe("TtlCache"`),
		}},
	{ID: "gb-billing-dir", Track: TrackFilePattern, Tool: ToolGlob, Query: "**/billing/*.ts",
		Expect: []Expectation{
			exp(refundFile, "export const PARTIAL_REFUND_LIMIT"),
			exp(gatewayFile, "export class GatewayClient"),
			exp(retryFile, "export const MAX_ATTEMPTS"),
		}},
	{ID: "gb-docs", Track: TrackFilePattern, Tool: ToolGlob, Query: "**/*.md",
		Expect: []Expectation{
			exp(archFile, "# Relay architecture"),
			exp(runbookFile, "# Relay runbook"),
		}},
	{ID: "gb-one-file", Track: TrackFilePattern, Tool: ToolGlob, Query: "**/pagination.ts",
		Expect: []Expectation{exp(pagingFile, "export function cursorFor")}},
}

// Floor 是一个 tool/track 桶的地板。
type Floor struct {
	RecallAt float64
	MRR      float64
}

// Floors 是按 tool/track 的地板，取自真实运行并压在实际测量之下，平台差异不会被读成退化。
// 没有条目的桶会让守卫失败，漏掉一条轨道就过不去。
//
// Search 的答案就是模式匹配到什么，因此它的召回是确定的：含该模式的文件必须出现；它的顺序
// 来自目录遍历，跨平台不可移植，所以 mrr 地板放松。CodebaseSearch 会排序，两半都留足余量。
var Floors = map[string]Floor{
	"CodebaseSearch/symbol":     {RecallAt: 0.8, MRR: 0.5},
	"CodebaseSearch/phrase":     {RecallAt: 0.6, MRR: 0.5},
	"CodebaseSearch/near-miss":  {RecallAt: 0.6, MRR: 0.5},
	"CodebaseSearch/cross-file": {RecallAt: 0.75, MRR: 0.6},
	"Search/symbol":             {RecallAt: 1, MRR: 0.5},
	"Search/phrase":             {RecallAt: 1, MRR: 0.3},
	"Search/near-miss":          {RecallAt: 1, MRR: 0.5},
	"Search/cross-file":         {RecallAt: 1, MRR: 0.3},
	"Glob/file-pattern":         {RecallAt: 1, MRR: 0.75},
}
