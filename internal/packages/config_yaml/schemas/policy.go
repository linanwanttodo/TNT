// 配置策略 schema：控制匿名遥测、跨组织、代码库索引与 MCP 服务开关。
//
// 来源：packages/config-yaml/src/schemas/policy.ts
package schemas

import "github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data"

// PolicySchema 对应 TS 的 policySchema（全部字段可选）。
var PolicySchema = data.Schema{
	"allowAnonymousTelemetry": data.Bool().Opt(),
	"allowOtherOrgs":          data.Bool().Opt(),
	"allowCodebaseIndexing":   data.Bool().Opt(),
	"allowMcpServers":         data.Bool().Opt(),
}

// Policy 对应 TS 的 Policy（z.infer<typeof policySchema>）。
type Policy struct {
	AllowAnonymousTelemetry *bool `json:"allowAnonymousTelemetry,omitempty"`
	AllowOtherOrgs          *bool `json:"allowOtherOrgs,omitempty"`
	AllowCodebaseIndexing   *bool `json:"allowCodebaseIndexing,omitempty"`
	AllowMcpServers         *bool `json:"allowMcpServers,omitempty"`
}

// ParsePolicy 校验策略对象。
func ParsePolicy(input map[string]any) (Policy, error) {
	parsed, err := PolicySchema.Parse(input)
	if err != nil {
		return Policy{}, err
	}
	var out Policy
	if err := data.Decode(parsed, &out); err != nil {
		return Policy{}, err
	}
	return out, nil
}
