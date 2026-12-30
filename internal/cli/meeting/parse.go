// `/meeting` 参数解析：与会话宿主分离，语法本身无需房间或模型即可测试。
//
//	/meeting <topic...> [--members a,b,acp:kernel] [--rounds N]
//	                    [--budget USD] [--tokens N] [--shared] [--wait]
//	/meeting say <text...> [--wait]
//	/meeting review [--wait]
//	/meeting summary [--wait]
//	/meeting status
//	/meeting stop [member]
//	/meeting merge <member> [--confirm]
//	/meeting permissions
//	/meeting approve <id> [option]
//	/meeting deny <id>
//
// 来源：extensions/cli/src/meeting/parse.ts
package meeting

import (
	"math"
	"strconv"
	"strings"
)

// DefaultMeetingMembers 是默认的只读倾向面板：查地图、做验证、看外部。
var DefaultMeetingMembers = []string{"explore", "verification", "research"}

// 限制常量。
const (
	DefaultMaxRounds = 6
	MaxRoundsLimit   = 20
	MaxMembersLimit  = 8
)

// MeetingCommand 是解析后的参会命令（TS 联合类型的扁平 Go 表示）。
type MeetingCommand struct {
	MaxUsd    *float64
	MaxTokens *int
	OptionID  *string
	Kind      string // start | say | review | summary | status | stop | merge | permissions | approve | deny | error
	// start / say
	Topic     string
	Text      string
	Member    string
	RequestID string
	Detail    string
	Members   []string
	MaxRounds int
	Isolate   bool
	Wait      bool
	Confirm   bool
}

var subcommands = map[string]bool{
	"say": true, "review": true, "summary": true, "status": true, "stop": true,
	"merge": true, "permissions": true, "approve": true, "deny": true,
}

func parsePositiveInt(raw, flag string) (int, string) {
	value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value != math.Trunc(value) || value < 1 {
		return 0, flag + ` needs a positive whole number, got "` + raw + `"`
	}
	return int(value), ""
}

func parseSubcommand(first string, rest []string) MeetingCommand {
	wait := false
	body := make([]string, 0, len(rest))
	for _, token := range rest {
		if token == "--wait" {
			wait = true
			continue
		}
		body = append(body, token)
	}
	switch first {
	case "stop":
		if len(body) > 0 && body[0] != "" {
			return MeetingCommand{Kind: "stop", Member: strings.Join(body, " ")}
		}
		return MeetingCommand{Kind: "stop"}
	case "review":
		return MeetingCommand{Kind: "review", Wait: wait}
	case "summary":
		return MeetingCommand{Kind: "summary", Wait: wait}
	case "merge":
		confirm := false
		var kept []string
		for _, token := range body {
			if token == "--confirm" {
				confirm = true
				continue
			}
			kept = append(kept, token)
		}
		member := strings.Join(kept, " ")
		if member == "" {
			return MeetingCommand{Kind: "error", Detail: "merge needs a member name"}
		}
		return MeetingCommand{Kind: "merge", Member: member, Confirm: confirm}
	case "permissions":
		return MeetingCommand{Kind: "permissions"}
	case "approve":
		if len(body) == 0 || body[0] == "" {
			return MeetingCommand{Kind: "error", Detail: "approve needs a request id"}
		}
		cmd := MeetingCommand{Kind: "approve", RequestID: body[0]}
		if len(body) > 1 {
			option := body[1]
			cmd.OptionID = &option
		}
		return cmd
	case "deny":
		if len(body) == 0 || body[0] == "" {
			return MeetingCommand{Kind: "error", Detail: "deny needs a request id"}
		}
		return MeetingCommand{Kind: "deny", RequestID: body[0]}
	case "say":
		text := strings.TrimSpace(strings.Join(body, " "))
		if text == "" {
			return MeetingCommand{Kind: "error", Detail: "say needs a message"}
		}
		return MeetingCommand{Kind: "say", Text: text, Wait: wait}
	default:
		return MeetingCommand{Kind: "status"}
	}
}

type startDraft struct {
	members   []string
	maxRounds int
	maxUsd    *float64
	maxTokens *int
}

// applyFlag 应用一个 `--flag value`；返回错误细节，或空串。
func applyFlag(draft *startDraft, flag, value string) string {
	switch flag {
	case "--members":
		parts := strings.Split(value, ",")
		members := make([]string, 0, len(parts))
		for _, part := range parts {
			trimmed := strings.TrimSpace(part)
			if trimmed != "" {
				members = append(members, trimmed)
			}
		}
		draft.members = members
		if len(members) == 0 {
			return "--members needs at least one role"
		}
		if len(members) > MaxMembersLimit {
			return "--members allows at most " + strconv.Itoa(MaxMembersLimit) + " members"
		}
		return ""
	case "--rounds":
		parsed, detail := parsePositiveInt(value, flag)
		if detail != "" {
			return detail
		}
		if parsed > MaxRoundsLimit {
			return "--rounds allows at most " + strconv.Itoa(MaxRoundsLimit)
		}
		draft.maxRounds = parsed
		return ""
	case "--tokens":
		parsed, detail := parsePositiveInt(value, flag)
		if detail != "" {
			return detail
		}
		draft.maxTokens = &parsed
		return ""
	case "--budget":
		parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed <= 0 {
			return `--budget needs a positive USD amount, got "` + value + `"`
		}
		draft.maxUsd = &parsed
		return ""
	default:
		return "unknown flag " + flag
	}
}

// ParseMeetingCommand 解析 `/meeting` 的参数。
func ParseMeetingCommand(args []string) MeetingCommand {
	tokens := make([]string, 0, len(args))
	for _, arg := range args {
		if len(arg) > 0 {
			tokens = append(tokens, arg)
		}
	}
	if len(tokens) == 0 {
		return MeetingCommand{Kind: "status"}
	}
	first := tokens[0]
	rest := tokens[1:]
	if subcommands[first] {
		return parseSubcommand(first, rest)
	}

	draft := startDraft{maxRounds: DefaultMaxRounds}
	wait := false
	isolate := true
	var topicTokens []string

	for i := 0; i < len(tokens); i++ {
		token := tokens[i]
		flag := ""
		inlineValue := ""
		hasInline := false
		if strings.HasPrefix(token, "--") {
			if before, after, found := strings.Cut(token, "="); found {
				flag = before
				inlineValue = after
				hasInline = true
			} else {
				flag = token
			}
		}
		if flag == "" {
			topicTokens = append(topicTokens, token)
			continue
		}
		if flag == "--wait" || flag == "--shared" || flag == "--isolate" {
			if hasInline {
				return MeetingCommand{Kind: "error", Detail: flag + " does not take a value"}
			}
			if flag == "--wait" {
				wait = true
			} else {
				isolate = flag == "--isolate"
			}
			continue
		}
		value := inlineValue
		if !hasInline {
			i++
			if i >= len(tokens) {
				return MeetingCommand{Kind: "error", Detail: flag + " needs a value"}
			}
			value = tokens[i]
		}
		if strings.HasPrefix(value, "--") {
			return MeetingCommand{Kind: "error", Detail: flag + " needs a value"}
		}
		if detail := applyFlag(&draft, flag, value); detail != "" {
			return MeetingCommand{Kind: "error", Detail: detail}
		}
	}

	topic := strings.TrimSpace(strings.Join(topicTokens, " "))
	if topic == "" {
		return MeetingCommand{Kind: "error", Detail: "a topic is required"}
	}
	members := draft.members
	if members == nil {
		members = append([]string(nil), DefaultMeetingMembers...)
	}
	return MeetingCommand{
		Kind:      "start",
		Topic:     topic,
		Members:   members,
		MaxRounds: draft.maxRounds,
		MaxUsd:    draft.maxUsd,
		MaxTokens: draft.maxTokens,
		Isolate:   isolate,
		Wait:      wait,
	}
}
