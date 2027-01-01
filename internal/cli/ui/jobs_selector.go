// 后台任务选择器：列表查看任务状态/耗时/命令，回车进入详情，x 仅停止选中的任务；
// 详情每秒刷新一次输出与状态。
//
// 来源：extensions/cli/src/ui/JobsSelector.tsx
package ui

import (
	"fmt"
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// JobsSource 抽象 BackgroundJobService 的读取与取消接口。
type JobsSource interface {
	GetAllJobs() []coreservices.BackgroundJob
	GetJob(jobID string) *coreservices.BackgroundJob
	CancelJob(jobID, sessionID string) bool
}

// JobsSelectorOptions 是回调与服务注入。
type JobsSelectorOptions struct {
	OnCancel func()
	Service  JobsSource
	Now      func() time.Time
}

type jobsSelectorTickMsg struct{}

// JobsSelectorModel 是后台任务选择器的 Bubble Tea 模型。
type JobsSelectorModel struct {
	opts          JobsSelectorOptions
	selectedIndex int
	viewMode      string // "list" | "detail"
	selectedJob   *coreservices.BackgroundJob
	jobs          []coreservices.BackgroundJob
}

// NewJobsSelectorModel 创建模型并拉取一次任务列表。
func NewJobsSelectorModel(opts JobsSelectorOptions) *JobsSelectorModel {
	model := &JobsSelectorModel{opts: opts, viewMode: "list"}
	if model.service() != nil {
		model.jobs = model.service().GetAllJobs()
	}
	return model
}

func (m *JobsSelectorModel) service() JobsSource {
	if m.opts.Service != nil {
		return m.opts.Service
	}
	return coreservices.BackgroundJobServiceInstance
}

func (m *JobsSelectorModel) now() time.Time {
	if m.opts.Now != nil {
		return m.opts.Now()
	}
	return time.Now()
}

func (m *JobsSelectorModel) Init() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return jobsSelectorTickMsg{} })
}

func (m *JobsSelectorModel) refresh() {
	service := m.service()
	if service == nil {
		return
	}
	if m.viewMode == "detail" && m.selectedJob != nil {
		if fresh := service.GetJob(m.selectedJob.ID); fresh != nil {
			m.selectedJob = fresh
		}
		return
	}
	m.jobs = service.GetAllJobs()
}

// Update 处理每秒刷新与按键导航。
func (m *JobsSelectorModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(jobsSelectorTickMsg); ok {
		m.refresh()
		return m, tea.Tick(time.Second, func(time.Time) tea.Msg { return jobsSelectorTickMsg{} })
	}
	key, ok := uiKeyFromMessage(msg)
	if !ok {
		return m, nil
	}
	if m.viewMode == "detail" {
		if key.escape || key.input == "b" {
			m.viewMode = "list"
			m.selectedJob = nil
			return m, nil
		}
		if key.input == "x" && m.selectedJob != nil {
			service := m.service()
			if service != nil {
				job := service.GetJob(m.selectedJob.ID)
				if job != nil && (job.Status == coreservices.BackgroundJobRunning || job.Status == coreservices.BackgroundJobPending) {
					service.CancelJob(m.selectedJob.ID, "")
				}
			}
			return m, nil
		}
		return m, nil
	}
	if key.escape || (key.ctrl && key.input == "c") {
		if m.opts.OnCancel != nil {
			m.opts.OnCancel()
		}
		return m, nil
	}
	if key.input == "x" && m.selectedIndex >= 0 && m.selectedIndex < len(m.jobs) {
		if service := m.service(); service != nil {
			service.CancelJob(m.jobs[m.selectedIndex].ID, "")
			m.jobs = service.GetAllJobs()
		}
		return m, nil
	}
	if key.up {
		if len(m.jobs) > 0 {
			if m.selectedIndex > 0 {
				m.selectedIndex--
			} else {
				m.selectedIndex = len(m.jobs) - 1
			}
		}
		return m, nil
	}
	if key.down {
		if len(m.jobs) > 0 {
			if m.selectedIndex < len(m.jobs)-1 {
				m.selectedIndex++
			} else {
				m.selectedIndex = 0
			}
		}
		return m, nil
	}
	if key.returnKey && m.selectedIndex >= 0 && m.selectedIndex < len(m.jobs) {
		job := m.jobs[m.selectedIndex]
		m.selectedJob = &job
		m.viewMode = "detail"
	}
	return m, nil
}

func jobsStatusColor(theme uiThemeTokens, status string) string {
	switch status {
	case "running", "pending":
		return theme.StatusWarning
	case "completed":
		return theme.StatusSuccess
	default:
		return theme.StatusError
	}
}

func jobsFormatDuration(job coreservices.BackgroundJob, now time.Time) string {
	end := now
	if job.EndTime != nil {
		end = *job.EndTime
	}
	seconds := math.Round(end.Sub(job.StartTime).Seconds())
	return fmt.Sprintf("%.0fs", seconds)
}

// View 渲染列表或详情。
func (m *JobsSelectorModel) View() tea.View { return tea.NewView(m.render()) }

func (m *JobsSelectorModel) render() string {
	theme := uiDefaultTheme
	if len(m.jobs) == 0 {
		return strings.Join([]string{
			uiStyle(i18n.T("jobs.title", nil), theme.Accent, "", true, false, false, false, false),
			"",
			uiStyle(i18n.T("jobs.none", nil), theme.TextSecondary, "", false, false, false, false, false),
			"",
			uiStyle(i18n.T("jobs.backHint", nil), theme.TextSecondary, "", false, false, false, false, false),
		}, "\n")
	}
	if m.viewMode == "detail" && m.selectedJob != nil {
		job := m.selectedJob
		truncated := util.TruncateOutputFromStart(job.Output, util.TruncationLimits{MaxLines: 10, MaxChars: 2000})
		lastOutput := truncated.Output
		lines := []string{
			uiStyle(i18n.T("jobs.detailTitle", nil), theme.Accent, "", true, false, false, false, false),
			uiStyle(i18n.T("jobs.listHint", nil), theme.TextSecondary, "", false, false, false, false, false),
			"",
			uiStyle(i18n.T("jobs.id", nil), theme.TextSecondary, "", false, false, false, false, false) + " " + uiStyle(job.ID, theme.BorderFocus, "", false, false, false, false, false),
			uiStyle(i18n.T("jobs.status", nil), theme.TextSecondary, "", false, false, false, false, false) + " " + uiStyle(job.Status, jobsStatusColor(theme, job.Status), "", false, false, false, false, false),
			uiStyle(i18n.T("jobs.duration", nil), theme.TextSecondary, "", false, false, false, false, false) + " " + jobsFormatDuration(*job, m.now()),
			uiStyle(i18n.T("jobs.command", nil), theme.TextSecondary, "", false, false, false, false, false) + " " + job.Command,
		}
		if job.ExitCode != nil {
			color := theme.StatusError
			if *job.ExitCode == 0 {
				color = theme.StatusSuccess
			}
			lines = append(lines, uiStyle(i18n.T("jobs.exitCode", nil), theme.TextSecondary, "", false, false, false, false, false)+" "+
				uiStyle(fmt.Sprintf("%d", *job.ExitCode), color, "", false, false, false, false, false))
		}
		if job.Error != "" {
			lines = append(lines, uiStyle(i18n.T("jobs.error", nil), theme.TextSecondary, "", false, false, false, false, false)+" "+
				uiStyle(job.Error, theme.StatusError, "", false, false, false, false, false))
		}
		lines = append(lines, "", uiStyle(i18n.T("jobs.outputTail", nil), theme.TextSecondary, "", false, false, false, false, false))
		if lastOutput == "" {
			lastOutput = i18n.T("jobs.noOutput", nil)
		}
		lines = append(lines, lastOutput)
		return strings.Join(lines, "\n")
	}

	lines := []string{
		uiStyle(i18n.T("jobs.titleWithCount", map[string]any{"count": len(m.jobs)}), theme.Accent, "", true, false, false, false, false),
		uiStyle(i18n.T("jobs.listNavHint", nil), theme.TextSecondary, "", false, false, false, false, false),
		"",
	}
	selected := uiSelected()
	for index, job := range m.jobs {
		isSelected := index == m.selectedIndex
		prefix := "  "
		prefixColor := ""
		if isSelected {
			prefix = selected + " "
			prefixColor = theme.BorderFocus
		}
		command := job.Command
		runes := []rune(command)
		if len(runes) > 30 {
			command = string(runes[:30]) + "..."
		}
		lines = append(lines,
			uiStyle(prefix, prefixColor, "", false, false, false, false, false)+
				uiStyle(uiPadRight(job.Status, 10), jobsStatusColor(theme, job.Status), "", false, false, false, false, false)+
				uiStyle(job.ID, theme.BorderFocus, "", false, false, false, false, false)+" "+
				uiStyle("("+jobsFormatDuration(job, m.now())+")", theme.TextSecondary, "", false, false, false, false, false)+" "+
				command)
	}
	return strings.Join(lines, "\n")
}
