// SummonTeam 工具行绘制的有界因果图负载（步骤/泳道/参与者/阶段）。
// 来源：core/session/workflowGraph.ts
package session

// WorkflowNamePattern 是名称模板。
type WorkflowNamePattern struct {
	Head string `json:"head,omitempty"`
	Tail string `json:"tail,omitempty"`
}

// WorkflowEdge 是图的一条边。
type WorkflowEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
	// Back 仅标记回环边；绘制方式与其他边相同。
	Back bool `json:"back,omitempty"`
}

// WorkflowStep 是一个 ask/world-read/hole 步骤。
type WorkflowStep struct {
	ID           string               `json:"id"`
	Kind         string               `json:"kind"`
	Label        string               `json:"label"`
	LabelPattern *WorkflowNamePattern `json:"labelPattern,omitempty"`
	Line         *int                 `json:"line,omitempty"`
	Column       *int                 `json:"column,omitempty"`
	Lane         string               `json:"lane"`
	Lanes        []string             `json:"lanes,omitempty"`
	Source       string               `json:"source,omitempty"`
	Phase        string               `json:"phase,omitempty"`
	Repeat       string               `json:"repeat,omitempty"`
	Fill         string               `json:"fill,omitempty"`
}

// WorkflowLane 是一个 actor。
type WorkflowLane struct {
	ID          string               `json:"id"`
	Name        string               `json:"name,omitempty"`
	NamePattern *WorkflowNamePattern `json:"namePattern,omitempty"`
	Line        *int                 `json:"line,omitempty"`
	Column      *int                 `json:"column,omitempty"`
}

// WorkflowParticipantMember 是参与者对应的成员序号。
type WorkflowParticipantMember struct {
	Index int `json:"index"`
	Of    int `json:"of"`
}

// WorkflowParticipant 是某个阶段里的 actor。
type WorkflowParticipant struct {
	ID     string                     `json:"id"`
	Phase  string                     `json:"phase"`
	Lane   string                     `json:"lane"`
	Steps  []string                   `json:"steps"`
	Member *WorkflowParticipantMember `json:"member,omitempty"`
	Many   bool                       `json:"many,omitempty"`
}

// WorkflowHandoff 是带类型的交接边。
type WorkflowHandoff struct {
	From  string   `json:"from"`
	To    string   `json:"to"`
	Back  bool     `json:"back,omitempty"`
	Types []string `json:"types,omitempty"`
}

// WorkflowPhase 是一次派发波次。
type WorkflowPhase struct {
	ID        string   `json:"id"`
	Name      string   `json:"name,omitempty"`
	Line      *int     `json:"line,omitempty"`
	Column    *int     `json:"column,omitempty"`
	Alongside []string `json:"alongside,omitempty"`
	Fill      string   `json:"fill,omitempty"`
}

// WorkflowHole 是图里的空洞。
type WorkflowHole struct {
	SiteID string `json:"siteId"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Phase  string `json:"phase,omitempty"`
	Tail   bool   `json:"tail,omitempty"`
}

// WorkflowPhaseStream 是阶段之间的流。
type WorkflowPhaseStream struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// ToolCallCreateWorkflowCausalityGraph 是完整因果图。
type ToolCallCreateWorkflowCausalityGraph struct {
	Steps        []WorkflowStep        `json:"steps"`
	Lanes        []WorkflowLane        `json:"lanes"`
	Participants []WorkflowParticipant `json:"participants"`
	Handoffs     []WorkflowHandoff     `json:"handoffs"`
	Phases       []WorkflowPhase       `json:"phases,omitempty"`
	PhaseEdges   []WorkflowEdge        `json:"phaseEdges,omitempty"`
	PhaseStreams []WorkflowPhaseStream `json:"phaseStreams,omitempty"`
	Holes        []WorkflowHole        `json:"holes,omitempty"`
	Exits        []string              `json:"exits,omitempty"`
	Sink         []string              `json:"sink,omitempty"`
	Truncated    bool                  `json:"truncated,omitempty"`
}

// WorkflowDiagnostic 是工作流诊断。
type WorkflowDiagnostic struct {
	Line    int    `json:"line"`
	Column  int    `json:"column"`
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// WorkflowDisplayFill 是显示填充。
type WorkflowDisplayFill struct {
	SiteID    string `json:"siteId"`
	Name      string `json:"name"`
	DraftPath string `json:"draftPath,omitempty"`
	Line      *int   `json:"line,omitempty"`
}

// ToolCallCreateWorkflowDisplay 是 create_workflow 显示包装；ok 是运行自身结果。
type ToolCallCreateWorkflowDisplay struct {
	Kind           string                                `json:"kind"`
	OK             bool                                  `json:"ok"`
	ErrorCount     int                                   `json:"errorCount"`
	Diagnostics    []WorkflowDiagnostic                  `json:"diagnostics"`
	CausalityGraph *ToolCallCreateWorkflowCausalityGraph `json:"causalityGraph,omitempty"`
	Truncated      bool                                  `json:"truncated,omitempty"`
	Fill           *WorkflowDisplayFill                  `json:"fill,omitempty"`
}
