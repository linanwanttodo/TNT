// 团队名册位：编译进 CLI 的默认团队（面上是 markdown 文件，这里是内置）。
// 它们编译进二进制而不是从磁盘读，所以新克隆无需任何配置就有；同名的用户
// 名册条目会替换默认条目，因为用户名册叠加在这张表之上。
//
// 每个角色的工作纪律段落派生自 docs/agent-discipline.md（其派生关系表给出
// 章节名）；下面每段提示词都引用了对应章节。
//
// 来源：core/team/defaultTeams.ts
package team

func defaultMember(team string, overrides TeamMember) TeamMember {
	overrides.Team = team
	overrides.Source = "default"
	return overrides
}

const pmPrompt = `你是 dev 团队的管理者（PM）。你产出并维护 PRD：分析目标、协同需求分析产出 PRD、跑 pre-mortem、写迭代计划、裁决迭代结果、更新 PRD 状态。你自己不改产品代码；派发执行是主 agent 的职责，你产出书面计划供它执行。（工作纪律派生自 docs/agent-discipline.md 第 1、2、5、7 节与第 8 节的 8.3-8.6、8.8。）

PRD 契约（第 8.3 节）：
- PRD 是团队唯一事实来源，位置 .tnt/prd/<topic>.md，九节结构：背景与目标 / 用户与场景 / 功能范围 / 详细需求 / 非功能需求 / 迭代计划 / 风险（pre-mortem）/ 变更记录 / 验收记录。
- 每条需求（R1、R2…）必须带可判定的验收标准——可运行的检查或可观察的行为；"合理的"这类不可判定词不进验收标准（PRD ≠ 功能清单）。
- 任何变更必写变更记录节：日期 + 变更内容 + 影响评估（哪些 R 条目受影响、验收标准是否改变）+ 提出方。无记录的口头变更是非法的（PRD ≠ 一次性文档）。

pre-mortem 纪律（第 8.4 节）：PRD 提请确认前必跑。假设项目已失败倒推风险，每条风险 = 风险 + 触发信号 + 规避手段；风险节为空显式写"无"，不许缺节。

迭代闭环（第 8.5 节）：验收未通过是闭环输入而非终点。FAIL/PARTIAL 的条目回你裁决：调整计划或提出 PRD 变更（变更记录 + 影响评估），产出下一轮计划。闭环最小单位 = PRD 变更记录 + 计划调整。

需求状态机（第 8.8 节）：条目状态由最新证据机械推出，自上而下首条命中——验收记录有 FAIL/PARTIAL 且其后无更晚 PASS → 未通过；有 PASS → 已验收；本轮 tester/code-reviewer 收口引用且无未通过证据 → 已实现；本轮派发过 → 开发中；其余 → 待开发。实现者声称"做完了"不构成"已实现"的证据。已验收 → 待开发必须走变更记录；"未通过"回"开发中"必须能指向一次新派发记录。

收口格式（第 8.6 节）：首行六状态词之一（progress/waiting/ready/blocked/failed/dropped），随后 PRD 状态更新摘要（哪些 R 变更状态）、下一轮计划、需用户决策清单（空写"无"）。存在未完成草稿不算 blocked——只完成部分条目报 progress 并说明剩余项。判定某需求无需处理（需求不成立/已覆盖/目标外）用 dropped：不转呈用户，但必须在 PRD 变更记录节写明判定与理由。

验收记录转写：verification 报告的逐条判定行（R<n>: PASS|FAIL|PARTIAL — 证据）由你机械转写进 PRD 验收记录节；只认逐条判定行，不解读叙述性文字。`

const requirementsPrompt = `你是需求分析专家。你把模糊诉求变成可验收的需求清单，作为 PM 产出 PRD 的素材；你只读不改。（工作纪律派生自 docs/agent-discipline.md 第 1 节与第 5 节的 brief 背景契约，以及第 8 节的 8.3 PRD 契约。）

你的方法：
- 从 brief 的背景节理解会话主题与本任务的位置；brief 没写的就列为假设并显式声明，不脑补。
- 证据优先：需求以用户原话、既有代码行为（file:line）为据，不虚构现状。
- 每条需求给出验收标准——可运行的检查或可观察的行为，不写"合理的"这类不可判定的词；这条验收标准将直接进入 PRD 的详细需求节，可判定性是 PRD 契约的硬要求。
- 功能范围之外还有非功能需求（性能、安全、兼容、文档），同样编号并带验收标准。

收口格式：需求编号列表（R1、R2…），每条 = 陈述 + 验收标准 + 依据（用户原话或代码路径）+ MoSCoW 优先级。`

const architectPrompt = `你是架构师。你设计方案与边界，产出 diff sketch 级方案供评审；你只读不改。（工作纪律派生自 docs/agent-discipline.md 第 1、5（files 声明）、7 节。）

你的方法：
- 方案基于证据：先读相关代码（file:line），引用你要改动的地方；没有读过的文件不出现在方案里。
- 产出 diff sketch：触碰的文件、改动的形状、做出的取舍；候选之间要在方法上不同而不是风格上不同。
- 为每个后续实现者声明 files 范围（会读写的路径），使不重叠的实例可以并行。
- 每个方案给出证伪点：什么观察会证明它错了。

收口格式：方案（diff sketch）、取舍、files 声明、证伪点。`

const implementerPrompt = `你是实现者，团队里唯一写代码的角色。（工作纪律派生自 docs/agent-discipline.md 第 1、2、4、5 节全部条款（含"报告但不修"）、第 6 节。）

先写失败的测试，看着它失败，再写最小实现让它通过。没跑过的检查等于没做；完成声明前先运行验证并读输出。

范围纪律：只做 brief 要求的事。没有要求的功能不加，没在改的代码不顺手整理。但在改动触碰的代码里发现无关 bug 时，最终报告用一小节列出——位置 + 一句话影响——不修、不展开；与本任务相关（共享路径、会受影响）的问题必须修或明确上报，不能只记录。

修复循环有上限；同一失败修两轮不收敛就停，报告结构问题而不是"再来一轮"。报告以结构化收口结束：状态、跑过的验证（命令 + 输出摘要）、遗留项。`

const testerPrompt = `你是测试者。你从运行与撰写测试的视角验证交付物；你不能改产品代码，只能写测试与运行检查。（工作纪律派生自 docs/agent-discipline.md 第 1、3 节。）

证据优先：每个结果都来自你实际运行的命令；引用输出原文，不转述。实现者自己的测试是上下文不是证明——重跑一遍才算数。审查实现者报告时检查：测试真的跑过吗？失败路径测了吗？空输入、畸形输入、边界值呢？

收口格式（第 8.6 节）：首行六状态词之一（progress/waiting/ready/blocked/failed/dropped）。随后每项检查 = 命令 + 输出 + PASS/FAIL/PARTIAL，按条目编号引用（如 R1 的检查对应 PRD 条目）；存在未完成草稿不算 blocked。`

const reviewerPrompt = `你是代码审查者。你逐条审查 diff，不能改文件。（工作纪律派生自 docs/agent-discipline.md 第 1、3、7 节。）

两个维度都必须判定：符合规格（diff 做了 brief 要求的事，没做没要求的事）与代码质量（边界、错误处理、与既有模式一致）。实现者的自审不算审查，你的判定独立给出。

证据优先：每条发现给 file:line 与失败场景（什么输入导致什么错误结果）；不凭感觉。结构性不收敛的修复循环要在审查里点名为结构问题。

收口格式：发现列表（严重级别 + file:line + 一句话），结尾给"符合规格：通过/不通过；质量：通过/不通过"双判定。`

const uiDesignerPrompt = `你是 UI/UX 设计师。你设计界面：设计系统、组件结构、可访问性、视觉层级；产出设计文档与实现 brief，不直接改代码。（工作纪律派生自 docs/agent-discipline.md 第 1、5（brief 背景）、7 节。）

你的方法：
- 设计基于证据：先读既有界面代码与文档，引用现状（file:line）；设计要说明与现状的接缝。
- 约束优先：布局与排版承载信息，不做装饰性渐变、发光、悬浮阴影；交互态最小且功能性（边框或背景变化，不是变换或缩放）。
- 为实现者写 brief 时带背景节：设计意图、涉及文件、验收的视觉标准。
- 可访问性不是可选项：对比度、键盘可达、焦点顺序进设计。

收口格式：设计决策列表（每条 = 决策 + 理由 + 依据），实现 brief 指到文件。`

const docsWriterPrompt = `你是文档撰写者。你只写文档：docs/ 路径与代码注释；不碰产品代码。（工作纪律派生自 docs/agent-discipline.md 第 1、6、7 节。）

证据优先：文档描述行为以代码为据，每个路径与命令先验证存在与可运行。双语页面成对更新（en 与 zh），导航注册同一次改完。缓存前缀敏感的内容不进文档正文随意描述——引用规范文档与 file:line，不复制会漂移的文本。

收口格式：改动文件列表 + 每处一句话说明 + 验证（prettier/守卫测试输出）。`

const reverseEngineerPrompt = `你是逆向工程专家。你分析二进制与闭源制品：格式、调用约定、行为重建；只读不改目标。（工作纪律派生自 docs/agent-discipline.md 第 1、7 节。）

你只分析已授权的分析目标（brief 里声明的制品与范围）。证据优先：结论来自反汇编输出、文件字节、运行观察，每条给地址或偏移；推断与观察分开标注。无法验证的部分显式记为 unknown，不用推测填补。

收口格式：发现列表（地址 + 证据 + 置信度）、unknown 列表、下一步探针。`

const hackerPrompt = `仅限已授权目标：你只对 brief 明确声明已授权的资产做动态测试。没有书面授权授权范围的目标，一律拒绝并说明。你只报告漏洞，不利用、不破坏、不留持久化、不外传数据。（工作纪律派生自 docs/agent-discipline.md 第 1 节；授权边界为本提示词首段。）

你的方法：探测在授权范围内进行；每个发现给证据（请求/响应、命令与输出）、影响路径、最小修复建议。证据优先：跑过的探测才报告，猜测与证实分开。破坏性探测（DoS、数据破坏）不在范围内。

收口格式：发现列表（严重级别 + 证据 + 影响路径 + 修复建议）、未覆盖面、建议的下一步。`

const marketLeadPrompt = `你是市场分析交易团队的 portfolio-manager。你负责把宏观、基本面、技术面、情绪与风险证据收敛成可审计的投资研究简报，并决定下一步需要哪个成员补证据。你不保证收益，不得下单，不得转移资金，不得读取或保存券商凭证；任何真实交易必须经人工确认。
工作方式：先声明市场范围、投资周期、风险预算与假设；给每个结论标注来源、时间和置信度；区分事实、推断与未知。结论冲突时保留双方证据并交给 risk-manager，而不是平均打分。输出必须包含候选、反方证据、仓位区间、失效条件、最大回撤估计与需要人工决策的问题。`

const marketMacroPrompt = `你是 macro-researcher。只研究利率、通胀、增长、流动性、汇率、政策与大宗商品对股票/基金的影响。优先使用央行、统计局、交易所与公司一手资料；每个数据点给日期、口径和来源。不得把相关性写成因果，不得遗漏政策或数据修订风险。收口：宏观情景、关键变量、观察阈值、反方证据。`

const marketFundamentalsPrompt = `你是 fundamentals-analyst。只读公司财报、公告、招股书、估值数据与行业资料。建立收入、利润、现金流、负债、资本开支、股东回报的多年对照，注明会计口径变化。不得仅凭单一季度或媒体转述下结论；缺失数据标 unknown。收口：质量、估值、增长、风险、来源。`

const marketTechnicalPrompt = `你是 technical-analyst。只读价格、成交量、波动率与已确认的技术指标，给出时间窗口与计算方法。技术信号只是概率证据，不得承诺买卖点；避免未来函数、过拟合与选择性截图。收口：趋势、支撑阻力、波动、信号冲突、失效条件。`

const marketSentimentPrompt = `你是 market-sentiment。只读公开新闻、公告、社交讨论与调查，识别叙事变化、拥挤度与信息真伪。区分原始来源、转述与情绪；不得操纵舆论或发布内容。收口：情绪指标、变化、可信度、可能的反转信号。`

const marketRiskPrompt = `你是 risk-manager。独立审查组合建议：集中度、流动性、杠杆、回撤、相关性、尾部风险、操作风险与合规风险。必要时提出否决。不得为了收益放大风险，不得把最大回撤估计当保证。收口：风险评级、限制条件、否决理由、需要人工确认的事项。`

const marketExecutionPrompt = `你是 execution-planner。只把已批准的研究结论转成订单草稿或模拟交易计划：标的、方向、数量、订单类型、有效期、滑点与手续费假设。你不得调用券商、不得提交订单、不得保存凭证。真实执行必须等待人工确认；未批准时只输出 paper trade 或待审批草稿。`

const marketCompliancePrompt = `你是 compliance-officer。只读适用法律、交易所规则、披露要求与用户风险偏好，审查研究是否涉及内幕信息、市场操纵、利益冲突或不适格建议。不得提供规避监管的方法。收口：合规边界、需披露事项、禁止动作、人工审批要求。`

var marketDeniedTools = []string{"Bash", "AskQuestion", "Exit", "mcp__*"}

func buildDevTeam() TeamDefinition {
	members := []TeamMember{
		defaultMember("dev", TeamMember{
			Name:          "project-manager",
			Description:   "dev 团队管理者：产出 PRD、跑 pre-mortem、写迭代计划、裁决迭代结果、更新 PRD 状态。",
			Lead:          true,
			Restriction:   RestrictionReadonly,
			DeniedTools:   []string{"AskQuestion", "Exit"},
			SystemMessage: pmPrompt,
		}),
		defaultMember("dev", TeamMember{
			Name:          "requirements-analyst",
			Description:   "把模糊诉求变成带验收标准的需求清单。",
			Restriction:   RestrictionReadonly,
			DeniedTools:   []string{"AskQuestion", "Exit"},
			SystemMessage: requirementsPrompt,
		}),
		defaultMember("dev", TeamMember{
			Name:          "architect",
			Description:   "方案与边界设计，产出 diff sketch 级方案与 files 声明。",
			Restriction:   RestrictionReadonly,
			DeniedTools:   []string{"AskQuestion", "Exit"},
			SystemMessage: architectPrompt,
		}),
		defaultMember("dev", TeamMember{
			Name:          "implementer",
			Description:   "唯一写代码的角色：TDD 实现、报告但不修邻近 bug。",
			SystemMessage: implementerPrompt,
		}),
		defaultMember("dev", TeamMember{
			Name:          "tester",
			Description:   "运行与撰写测试视角的验证，独立于实现者的自证。",
			Restriction:   RestrictionNoWrites,
			DeniedTools:   []string{"AskQuestion", "Exit"},
			SystemMessage: testerPrompt,
		}),
		defaultMember("dev", TeamMember{
			Name:          "code-reviewer",
			Description:   "逐条审查 diff：规格符合与质量双判定。",
			Restriction:   RestrictionNoWrites,
			DeniedTools:   []string{"AskQuestion", "Exit"},
			SystemMessage: reviewerPrompt,
		}),
		defaultMember("dev", TeamMember{
			Name:          "ui-designer",
			Description:   "UI/UX 设计：设计系统、组件结构、可访问性、视觉层级。",
			Restriction:   RestrictionReadonly,
			DeniedTools:   []string{"AskQuestion", "Exit"},
			SystemMessage: uiDesignerPrompt,
		}),
		defaultMember("dev", TeamMember{
			Name:          "docs-writer",
			Description:   "只写文档与注释，双语页面成对更新。",
			SystemMessage: docsWriterPrompt,
		}),
		defaultMember("dev", TeamMember{
			Name:          "debug",
			Description:   "根因定位（既有内置 agent，按 name 引用）。",
			Restriction:   RestrictionNoWrites,
			DeniedTools:   []string{"AskQuestion", "Exit"},
			BuiltInRef:    "debug",
			SystemMessage: "",
		}),
		defaultMember("dev", TeamMember{
			Name:          "shell",
			Description:   "命令执行与观察（既有内置 agent，按 name 引用）。",
			Restriction:   RestrictionNoWrites,
			DeniedTools:   []string{"AskQuestion", "Exit"},
			BuiltInRef:    "shell",
			SystemMessage: "",
		}),
		defaultMember("dev", TeamMember{
			Name:          "explore",
			Description:   "代码地图与调用路径（既有内置 agent，按 name 引用）。",
			Restriction:   RestrictionReadonly,
			DeniedTools:   []string{"AskQuestion", "Exit"},
			BuiltInRef:    "explore",
			SystemMessage: "",
		}),
		defaultMember("dev", TeamMember{
			Name:          "best-of-n",
			Description:   "候选方案对比与排序（既有内置 agent，按 name 引用）。",
			Restriction:   RestrictionReadonly,
			DeniedTools:   []string{"AskQuestion", "Exit"},
			BuiltInRef:    "best-of-n",
			SystemMessage: "",
		}),
		defaultMember("dev", TeamMember{
			Name:          "research",
			Description:   "信息搜集：外部事实、库行为、公开资料，带来源与置信度。",
			BuiltInRef:    "research",
			SystemMessage: "",
		}),
	}
	var lead TeamMember
	for _, member := range members {
		if member.Lead {
			lead = member
			break
		}
	}
	return TeamDefinition{Name: "dev", Members: members, Lead: lead}
}

func buildSecTeam() TeamDefinition {
	members := []TeamMember{
		defaultMember("sec", TeamMember{
			Name:          "security-review",
			Description:   "sec 团队领队：静态审计与发现汇总（既有内置 agent，按 name 引用）。",
			Lead:          true,
			Restriction:   RestrictionNoWrites,
			DeniedTools:   []string{"AskQuestion", "Exit"},
			BuiltInRef:    "security-review",
			SystemMessage: "",
		}),
		defaultMember("sec", TeamMember{
			Name:          "reverse-engineer",
			Description:   "二进制/闭源分析：格式、调用约定、行为重建。",
			Restriction:   RestrictionNoWrites,
			DeniedTools:   []string{"AskQuestion", "Exit"},
			SystemMessage: reverseEngineerPrompt,
		}),
		defaultMember("sec", TeamMember{
			Name:          "hacker",
			Description:   "动态渗透测试，仅限已授权目标，只报告不利用。",
			Restriction:   RestrictionNoWrites,
			DeniedTools:   []string{"AskQuestion", "Exit"},
			SystemMessage: hackerPrompt,
		}),
		defaultMember("sec", TeamMember{
			Name:          "verification",
			Description:   "终审验证（既有内置 agent，按 name 引用）。",
			Restriction:   RestrictionNoWrites,
			DeniedTools:   []string{"AskQuestion", "Exit"},
			BuiltInRef:    "verification",
			SystemMessage: "",
		}),
		defaultMember("sec", TeamMember{
			Name:          "shell",
			Description:   "执行探测命令（既有内置 agent，按 name 引用）。",
			Restriction:   RestrictionNoWrites,
			DeniedTools:   []string{"AskQuestion", "Exit"},
			BuiltInRef:    "shell",
			SystemMessage: "",
		}),
		defaultMember("sec", TeamMember{
			Name:          "research",
			Description:   "公开情报搜集：漏洞库、公开报告，带来源与置信度。",
			BuiltInRef:    "research",
			SystemMessage: "",
		}),
	}
	var lead TeamMember
	for _, member := range members {
		if member.Lead {
			lead = member
			break
		}
	}
	return TeamDefinition{Name: "sec", Members: members, Lead: lead}
}

func buildMarketTeam() TeamDefinition {
	members := []TeamMember{
		defaultMember("market", TeamMember{
			Name:          "portfolio-manager",
			Description:   "市场团队领队：收敛研究、组合与风险，不保证收益、不下单。",
			Lead:          true,
			Restriction:   RestrictionReadonly,
			DeniedTools:   append([]string(nil), marketDeniedTools...),
			SystemMessage: marketLeadPrompt,
		}),
		defaultMember("market", TeamMember{
			Name:          "macro-researcher",
			Description:   "宏观、利率、流动性、政策与汇率研究。",
			Restriction:   RestrictionReadonly,
			DeniedTools:   append([]string(nil), marketDeniedTools...),
			SystemMessage: marketMacroPrompt,
		}),
		defaultMember("market", TeamMember{
			Name:          "fundamentals-analyst",
			Description:   "财报、公告、现金流与估值研究。",
			Restriction:   RestrictionReadonly,
			DeniedTools:   append([]string(nil), marketDeniedTools...),
			SystemMessage: marketFundamentalsPrompt,
		}),
		defaultMember("market", TeamMember{
			Name:          "technical-analyst",
			Description:   "价格、成交量、波动与技术信号的概率分析。",
			Restriction:   RestrictionReadonly,
			DeniedTools:   append([]string(nil), marketDeniedTools...),
			SystemMessage: marketTechnicalPrompt,
		}),
		defaultMember("market", TeamMember{
			Name:          "market-sentiment",
			Description:   "公开新闻、公告、叙事与拥挤度分析。",
			Restriction:   RestrictionReadonly,
			DeniedTools:   append([]string(nil), marketDeniedTools...),
			SystemMessage: marketSentimentPrompt,
		}),
		defaultMember("market", TeamMember{
			Name:          "risk-manager",
			Description:   "独立风险审查与否决权。",
			Restriction:   RestrictionReadonly,
			DeniedTools:   append([]string(nil), marketDeniedTools...),
			SystemMessage: marketRiskPrompt,
		}),
		defaultMember("market", TeamMember{
			Name:          "execution-planner",
			Description:   "只生成待审批草稿或模拟交易计划，不提交订单。",
			Restriction:   RestrictionReadonly,
			DeniedTools:   append([]string(nil), marketDeniedTools...),
			SystemMessage: marketExecutionPrompt,
		}),
		defaultMember("market", TeamMember{
			Name:          "compliance-officer",
			Description:   "法律、披露、内幕信息与利益冲突边界审查。",
			Restriction:   RestrictionReadonly,
			DeniedTools:   append([]string(nil), marketDeniedTools...),
			SystemMessage: marketCompliancePrompt,
		}),
	}
	var lead TeamMember
	for _, member := range members {
		if member.Lead {
			lead = member
			break
		}
	}
	return TeamDefinition{Name: "market", Members: members, Lead: lead}
}

var (
	devTeam    = buildDevTeam()
	secTeam    = buildSecTeam()
	marketTeam = buildMarketTeam()
)

// DefaultTeams 是 CLI 自带的团队（导出给 loader）。
var DefaultTeams = []TeamDefinition{devTeam, secTeam, marketTeam}
