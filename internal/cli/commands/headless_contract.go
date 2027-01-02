// 无头机读契约：权限拒绝清单、就绪缺口与退出码分层。
// 输出字段：permission_denials / readiness / --fail-on-unverified。
package commands

import (
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/loop"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

// ExitUnverified 是 --fail-on-unverified 的退出码：模型结束但工作被拒绝
// 或最终就绪检查未满足。与 1（运行失败）区分，方便自动化分类。
const ExitUnverified = 3

// PermissionDenial 是一次被权限门禁拒绝的工具调用。
type PermissionDenial struct {
	ToolName  string `json:"tool_name"`
	ToolUseID string `json:"tool_use_id"`
	Code      string `json:"code"`
}

// HeadlessRunState 收集一次无头运行对外报告的权限与就绪结论。
type HeadlessRunState struct {
	mu             sync.Mutex
	denials        []PermissionDenial
	readiness      *loop.FinalReadiness
	permissionMode string
	started        time.Time
}

// NewHeadlessRunState 创建一次无头运行的状态收集器。
func NewHeadlessRunState(permissionMode string) *HeadlessRunState {
	return &HeadlessRunState{permissionMode: permissionMode, started: time.Now()}
}

// NoteDenial 记录一次被拒绝的调用；code 是稳定拒绝码。
func (s *HeadlessRunState) NoteDenial(toolName, toolCallID, code string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.denials = append(s.denials, PermissionDenial{ToolName: toolName, ToolUseID: toolCallID, Code: code})
	s.mu.Unlock()
}

// Denials 返回拒绝清单副本；没有拒绝时是空切片而不是 nil，JSON 里始终是数组。
func (s *HeadlessRunState) Denials() []PermissionDenial {
	if s == nil {
		return []PermissionDenial{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]PermissionDenial{}, s.denials...)
}

// SetReadiness 记录最终就绪检查未满足的缺口。
func (s *HeadlessRunState) SetReadiness(readiness *loop.FinalReadiness) {
	if s == nil || readiness == nil {
		return
	}
	s.mu.Lock()
	s.readiness = &loop.FinalReadiness{
		Attempts: readiness.Attempts,
		Missing:  append([]string(nil), readiness.Missing...),
	}
	s.mu.Unlock()
}

// Readiness 返回就绪缺口副本；已满足时为 nil。
func (s *HeadlessRunState) Readiness() *loop.FinalReadiness {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.readiness == nil {
		return nil
	}
	return &loop.FinalReadiness{
		Attempts: s.readiness.Attempts,
		Missing:  append([]string(nil), s.readiness.Missing...),
	}
}

// PermissionMode 是本次运行落定的权限姿态。
func (s *HeadlessRunState) PermissionMode() string {
	if s == nil {
		return ""
	}
	return s.permissionMode
}

// DurationMS 是运行至今的毫秒数。
func (s *HeadlessRunState) DurationMS() int64 {
	if s == nil || s.started.IsZero() {
		return 0
	}
	return time.Since(s.started).Milliseconds()
}

// UnverifiedBy 返回让工作未完成的拒绝码；没有权限拒绝时为空。
func (s *HeadlessRunState) UnverifiedBy() string {
	for _, denial := range s.Denials() {
		if denial.Code == permissions.RefusalUnattended {
			return denial.Code
		}
	}
	return ""
}

// HeadlessExitCode 按语义分层返回退出码：0 成功；1 运行失败或截断
// （保留 TNT 现有约定）；--fail-on-unverified 且工作被拒绝或就绪未满足时返回 3。
func HeadlessExitCode(
	termination *loop.TerminationReason,
	saveFailed bool,
	readiness *loop.FinalReadiness,
	denials []PermissionDenial,
	failOnUnverified bool,
) int {
	code := loop.ExitCodeForTermination(termination)
	if saveFailed {
		return 1
	}
	if code != 0 {
		return code
	}
	if !failOnUnverified {
		return 0
	}
	if readiness != nil {
		return ExitUnverified
	}
	for _, denial := range denials {
		if denial.Code == permissions.RefusalUnattended {
			return ExitUnverified
		}
	}
	return 0
}

// resultMeta 组装 result 行所需的运行结论。
func (s *HeadlessRunState) resultMeta() ResultMeta {
	return ResultMeta{
		DurationMS:        s.DurationMS(),
		NumTurns:          1,
		SessionID:         session.GetCurrentSessionID(),
		PermissionMode:    s.PermissionMode(),
		PermissionDenials: s.Denials(),
		Readiness:         s.Readiness(),
		UnverifiedBy:      s.UnverifiedBy(),
	}
}

// formatDenialWarning 在文本输出时把被拒绝的调用写到 stderr，stdout 仍只有答案。
func formatDenialWarning(denials []PermissionDenial) string {
	names := make([]string, 0, len(denials))
	seen := map[string]bool{}
	for _, denial := range denials {
		if seen[denial.ToolName] {
			continue
		}
		seen[denial.ToolName] = true
		names = append(names, denial.ToolName)
	}
	return i18n.T("headless.permissionDenied", map[string]any{"count": len(denials), "tools": strings.Join(names, ", ")}) + "\n"
}

// EnrichJSONOutput 把 permission_denials/readiness 并入 `--format json` 的答案对象。
// 没有可报告内容时原样返回，保持 TNT 现有“合法 JSON 答案原样输出”的契约。
func (s *HeadlessRunState) EnrichJSONOutput(payload string) string {
	denials := s.Denials()
	readiness := s.Readiness()
	if len(denials) == 0 && readiness == nil {
		return payload
	}
	var parsed any
	if err := json.Unmarshal([]byte(payload), &parsed); err == nil {
		if object, ok := parsed.(map[string]any); ok {
			addHeadlessMeta(object, denials, readiness)
			if encoded, err := json.Marshal(object); err == nil {
				return string(encoded)
			}
		}
	}
	wrapped := map[string]any{"response": payload, "status": "success"}
	addHeadlessMeta(wrapped, denials, readiness)
	encoded, _ := json.Marshal(wrapped)
	return string(encoded)
}

func addHeadlessMeta(object map[string]any, denials []PermissionDenial, readiness *loop.FinalReadiness) {
	if denials == nil {
		denials = []PermissionDenial{}
	}
	object["permission_denials"] = denials
	if readiness != nil {
		object["readiness"] = readiness
	}
}
