// 订阅 workflow 运行登记表的进度指示器：把运行记录转换为进度视图数据。
//
// 来源：extensions/cli/src/ui/components/WorkflowProgressIndicator.tsx
package components

import (
	"github.com/linanwanttodo/TNT/internal/core/workflow"
)

// workflowProgressRunFromRecord 把登记表记录转换为展示用的进度运行。
func workflowProgressRunFromRecord(record *workflow.WorkflowRunRecord) WorkflowProgressRun {
	currentPhase := record.CurrentPhase
	if currentPhase == "" && len(record.Phases) > 0 {
		currentPhase = record.Phases[len(record.Phases)-1]
	}
	run := WorkflowProgressRun{
		RunID:          record.RunID,
		Name:           record.Name,
		Status:         record.Status,
		StartedAt:      record.StartedAt,
		AgentsStarted:  record.AgentsStarted,
		AgentsFinished: record.AgentsFinished,
	}
	if record.FinishedAt != 0 {
		finished := record.FinishedAt
		run.FinishedAt = &finished
	}
	if currentPhase != "" {
		run.CurrentPhase = currentPhase
		started := 0
		finished := 0
		for _, agent := range record.Agents {
			if agent.Phase != currentPhase {
				continue
			}
			started++
			if agent.Status != "running" {
				finished++
			}
		}
		run.PhaseAgentsStarted = &started
		run.PhaseAgentsFinished = &finished
	}
	if record.AgentsFailed != 0 {
		failed := record.AgentsFailed
		run.AgentsFailed = &failed
	}
	tokens := record.TokensUsed
	if record.Result != nil {
		tokens = record.Result.Usage.PromptTokens + record.Result.Usage.CompletionTokens
	}
	if tokens != 0 {
		run.Tokens = &tokens
	}
	return run
}

// WorkflowProgressRunsFromRecords 把登记表快照转换成进度运行列表。
func WorkflowProgressRunsFromRecords(records []*workflow.WorkflowRunRecord) []WorkflowProgressRun {
	runs := make([]WorkflowProgressRun, 0, len(records))
	for _, record := range records {
		if record == nil {
			continue
		}
		runs = append(runs, workflowProgressRunFromRecord(record))
	}
	return runs
}

// RenderWorkflowProgressIndicator 从登记表快照渲染当前进度行。
func RenderWorkflowProgressIndicator(now int64) []string {
	return RenderWorkflowProgress(WorkflowProgressRunsFromRecords(workflow.ListWorkflowRuns()), now)
}
