// 团队运行在 SummonTeam 行上绘制的静态因果图：串行波次各成阶段并以 phaseEdge 相连，
// 并行成员共享阶段（无边即同时）；lead 只作为泳道，不作为参与者胶囊。
// 来源：core/session/teamWorkflow.ts
package session

import (
	"fmt"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
)

const (
	leadLaneID          = "main"
	maxGraphMembers     = 16
	maxLabelLength      = 128
	maxRememberedGraphs = 40
)

// TeamWorkflowGraphMember 是团队运行的一名成员。
type TeamWorkflowGraphMember struct {
	Name string `json:"name"`
	// Description 是名册描述；缺失时回退到目标首行。
	Description string `json:"description,omitempty"`
}

// TeamWorkflowGraphInput 是建图输入。
type TeamWorkflowGraphInput struct {
	Team    string
	Goal    string
	Mode    core.TeamRunMode
	Members []TeamWorkflowGraphMember
}

// TeamRunWaveIds 返回每名成员被派发的波次 id。
func TeamRunWaveIds(mode core.TeamRunMode, memberCount int) []string {
	if memberCount <= 0 {
		return []string{}
	}
	ids := make([]string, memberCount)
	if mode == "serial" {
		for index := range ids {
			ids[index] = fmt.Sprintf("wave-%d", index+1)
		}
		return ids
	}
	for index := range ids {
		ids[index] = "wave-1"
	}
	return ids
}

func memberLaneID(index int) string { return fmt.Sprintf("member-%d", index+1) }
func stepID(index int) string       { return fmt.Sprintf("step-%d", index+1) }
func participantID(memberIndex int, waveID string) string {
	return fmt.Sprintf("participant-%d-%s", memberIndex+1, waveID)
}

func goalHead(goal string) string {
	for _, line := range strings.Split(strings.ReplaceAll(goal, "\r\n", "\n"), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func workflowLabelFor(member TeamWorkflowGraphMember, fallback string) string {
	source := strings.TrimSpace(member.Description)
	if source == "" {
		source = strings.TrimSpace(fallback)
	}
	if source == "" {
		source = strings.TrimSpace(member.Name)
	}
	if runes := []rune(source); len(runes) > maxLabelLength {
		source = string(runes[:maxLabelLength])
	}
	if source != "" {
		return source
	}
	name := member.Name
	if runes := []rune(name); len(runes) > maxLabelLength {
		name = string(runes[:maxLabelLength])
	}
	return name
}

func dedupeStrings(values []string) []string {
	seen := map[string]bool{}
	result := []string{}
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			result = append(result, value)
		}
	}
	return result
}

// BuildTeamWorkflowGraph 构造团队运行的有界 causalityGraph 负载。
func BuildTeamWorkflowGraph(input TeamWorkflowGraphInput) ToolCallCreateWorkflowCausalityGraph {
	members := []TeamWorkflowGraphMember{}
	for _, member := range input.Members {
		trimmed := TeamWorkflowGraphMember{Name: strings.TrimSpace(member.Name), Description: member.Description}
		if trimmed.Name == "" {
			continue
		}
		members = append(members, trimmed)
		if len(members) >= maxGraphMembers {
			break
		}
	}
	waveIDs := TeamRunWaveIds(input.Mode, len(members))
	waves := dedupeStrings(waveIDs)
	fallback := goalHead(input.Goal)

	lanes := make([]WorkflowLane, 0, len(members)+1)
	lanes = append(lanes, WorkflowLane{ID: leadLaneID})
	for index, member := range members {
		name := member.Name
		if runes := []rune(name); len(runes) > maxLabelLength {
			name = string(runes[:maxLabelLength])
		}
		lanes = append(lanes, WorkflowLane{ID: memberLaneID(index), Name: name})
	}

	steps := make([]WorkflowStep, 0, len(members))
	for index, member := range members {
		steps = append(steps, WorkflowStep{
			ID:    stepID(index),
			Kind:  "ask",
			Label: workflowLabelFor(member, fallback),
			Lane:  memberLaneID(index),
			Phase: waveIDs[index],
		})
	}

	participants := make([]WorkflowParticipant, 0, len(members))
	for index := range members {
		participants = append(participants, WorkflowParticipant{
			ID:     participantID(index, waveIDs[index]),
			Phase:  waveIDs[index],
			Lane:   memberLaneID(index),
			Steps:  []string{stepID(index)},
			Member: &WorkflowParticipantMember{Index: index, Of: len(members)},
		})
	}

	handoffs := make([]WorkflowHandoff, 0, len(participants)*2)
	for _, participant := range participants {
		// lead 是泳道而非参与者；这些边命名了胶囊层过滤掉的站点，仍记录因果。
		handoffs = append(handoffs,
			WorkflowHandoff{From: leadLaneID, To: participant.ID},
			WorkflowHandoff{From: participant.ID, To: leadLaneID},
		)
	}

	phases := make([]WorkflowPhase, 0, len(waves))
	for _, wave := range waves {
		phases = append(phases, WorkflowPhase{ID: wave, Name: wave})
	}

	phaseEdges := []WorkflowEdge{}
	if input.Mode == "serial" && len(waves) > 1 {
		for index := 1; index < len(waves); index++ {
			phaseEdges = append(phaseEdges, WorkflowEdge{From: waves[index-1], To: waves[index]})
		}
	}

	exits := []string{}
	if len(waves) > 0 {
		exits = append(exits, waves[len(waves)-1])
	}
	return ToolCallCreateWorkflowCausalityGraph{
		Steps:        steps,
		Lanes:        lanes,
		Participants: participants,
		Handoffs:     handoffs,
		Phases:       phases,
		PhaseEdges:   phaseEdges,
		Exits:        exits,
		Sink:         []string{"report"},
	}
}

// TeamWorkflowDisplay 包装为 create_workflow 显示负载。
func TeamWorkflowDisplay(graph ToolCallCreateWorkflowCausalityGraph, ok bool) ToolCallCreateWorkflowDisplay {
	copied := graph
	return ToolCallCreateWorkflowDisplay{
		Kind:           "create_workflow",
		OK:             ok,
		ErrorCount:     0,
		Diagnostics:    []WorkflowDiagnostic{},
		CausalityGraph: &copied,
	}
}

var (
	rememberedGraphMu sync.Mutex
	rememberedGraphs  = map[string]ToolCallCreateWorkflowCausalityGraph{}
	rememberedOrder   = []string{}
)

// RememberTeamWorkflowGraph 记住某次 run 的图（供 app-server 精确绘制），最多保留 40 条。
func RememberTeamWorkflowGraph(runID string, graph ToolCallCreateWorkflowCausalityGraph) {
	rememberedGraphMu.Lock()
	defer rememberedGraphMu.Unlock()
	if _, exists := rememberedGraphs[runID]; !exists {
		rememberedOrder = append(rememberedOrder, runID)
	}
	rememberedGraphs[runID] = graph
	for len(rememberedGraphs) > maxRememberedGraphs && len(rememberedOrder) > 0 {
		oldest := rememberedOrder[0]
		rememberedOrder = rememberedOrder[1:]
		delete(rememberedGraphs, oldest)
	}
}

// TeamWorkflowGraphFor 返回记住的图。
func TeamWorkflowGraphFor(runID string) *ToolCallCreateWorkflowCausalityGraph {
	rememberedGraphMu.Lock()
	defer rememberedGraphMu.Unlock()
	graph, ok := rememberedGraphs[runID]
	if !ok {
		return nil
	}
	copied := graph
	return &copied
}

// ForgetTeamWorkflowGraph 忘掉某次 run 的图。
func ForgetTeamWorkflowGraph(runID string) {
	rememberedGraphMu.Lock()
	defer rememberedGraphMu.Unlock()
	delete(rememberedGraphs, runID)
	for index, id := range rememberedOrder {
		if id == runID {
			rememberedOrder = append(rememberedOrder[:index], rememberedOrder[index+1:]...)
			break
		}
	}
}

// ClearRememberedTeamWorkflowGraphs 是测试接缝：清空记住的图。
func ClearRememberedTeamWorkflowGraphs() {
	rememberedGraphMu.Lock()
	defer rememberedGraphMu.Unlock()
	rememberedGraphs = map[string]ToolCallCreateWorkflowCausalityGraph{}
	rememberedOrder = nil
}
