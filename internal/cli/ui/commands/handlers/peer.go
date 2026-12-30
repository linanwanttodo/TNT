// /peer 处理器：把手动触发转成一条显式 Peer 工具调用指令（newInput 而不是在
// 处理器里跑副本），让探索跟随主回合，停止信号能到达每个副本，综合结果落进
// 用户正在看的对话。
//
// 来源：extensions/cli/src/ui/commands/handlers/peer.ts
package handlers

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// PeerCommandArgs 是 /peer 解析后的参数。
type PeerCommandArgs struct {
	Task          string
	Replicas      *int
	Rounds        *int
	MaxTotalCalls *int
}

// peerNumericFlags 把旗标映射到结构字段。
var peerNumericFlags = map[string]string{
	"--replicas": "replicas",
	"--rounds":   "rounds",
	"--budget":   "maxTotalCalls",
}

// ParsePeerArgs 解析 `/peer [--replicas N] [--rounds N] [--budget N] <question>`。
// 只读取问题开始之前的旗标，因此问题本身含 `--rounds` 时会保留；缺值或非数字的
// 旗标报错而不是静默使用默认值。
func ParsePeerArgs(args []string) (PeerCommandArgs, error) {
	value := PeerCommandArgs{}
	index := 0
	for index < len(args) {
		flag, ok := peerNumericFlags[args[index]]
		if !ok {
			break
		}
		parsed := math.NaN()
		if index+1 < len(args) {
			parsed = jsNumber(args[index+1])
		}
		if math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed <= 0 {
			return PeerCommandArgs{}, &peerArgError{message: i18n.T("peer.flagNeedsNumber", map[string]any{"flag": args[index]})}
		}
		rounded := int(math.Round(parsed))
		switch flag {
		case "replicas":
			value.Replicas = &rounded
		case "rounds":
			value.Rounds = &rounded
		case "maxTotalCalls":
			value.MaxTotalCalls = &rounded
		}
		index += 2
	}
	value.Task = strings.TrimSpace(strings.Join(args[index:], " "))
	if value.Task == "" {
		return PeerCommandArgs{}, &peerArgError{message: i18n.T("peer.usage", nil)}
	}
	return value, nil
}

type peerArgError struct{ message string }

func (e *peerArgError) Error() string { return e.message }

// jsNumber 近似 JS 的 Number(raw)：空串为 0，Infinity/NaN 保留给调用方拒绝。
func jsNumber(raw string) float64 {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0
	}
	value, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		return math.NaN()
	}
	return value
}

type peerToolArgs struct {
	Task          string `json:"task"`
	Replicas      *int   `json:"replicas,omitempty"`
	Rounds        *int   `json:"rounds,omitempty"`
	MaxTotalCalls *int   `json:"max_total_calls,omitempty"`
}

// HandlePeerCommand 构造 Peer 工具指令。
func HandlePeerCommand(args []string) SlashCommandResult {
	parsed, err := ParsePeerArgs(args)
	if err != nil {
		return SlashCommandResult{Output: err.Error(), LocalOnly: true}
	}
	toolArgs := peerToolArgs{
		Task:          parsed.Task,
		Replicas:      parsed.Replicas,
		Rounds:        parsed.Rounds,
		MaxTotalCalls: parsed.MaxTotalCalls,
	}
	encoded, _ := json.Marshal(toolArgs)
	return SlashCommandResult{
		NewInput: strings.Join([]string{
			"The user explicitly requested a peer exploration with /peer. Call the Peer tool now with exactly these arguments:",
			string(encoded),
			"Then report the lead synthesis to the user, including any replica failures or budget limits the result states, and say what you recommend doing next. Do not substitute a single-agent answer for the exploration.",
		}, "\n\n"),
	}
}
