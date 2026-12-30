// /loop 处理器：从终端安排周期性 agent 运行。提示词存入自动化注册表，
// 调度器每次触发时把它放进消息队列，运行会像手动输入一样落在当前会话里。
//
// 来源：extensions/cli/src/ui/commands/handlers/loop.ts
package handlers

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/ui"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/services"
)

var (
	loopInPattern        = regexp.MustCompile(`(?i)^in\s+(\d+)\s+(minutes?|mins?|hours?|hrs?)$`)
	loopEveryPattern     = regexp.MustCompile(`(?i)^every\s+(\d+)\s+(minutes?|mins?|hours?|hrs?|days?|weeks?)$`)
	loopHead3Pattern     = regexp.MustCompile(`(?i)^(in|every)\s+\d+\s+\S+`)
	loopCronNumberField  = regexp.MustCompile(`^[\d*,\-/]+$`)
	loopCronFieldPattern = regexp.MustCompile(`(?i)^[\d*?,\-/LW#]+$`)
)

// HandleLoop 处理 /loop 及其子命令。
func HandleLoop(args []string) SlashCommandResult {
	if len(args) == 0 {
		return listAutomationsOutput()
	}

	first := args[0]
	rest := args[1:]
	if first == "off" {
		target := ""
		if len(rest) > 0 {
			target = rest[0]
		}
		if target == "" || target == "all" {
			enabled := []services.Automation{}
			for _, entry := range services.ListAutomations() {
				if entry.Enabled {
					enabled = append(enabled, entry)
				}
			}
			for _, entry := range enabled {
				_, _ = services.SetAutomationEnabled(entry.ID, false)
			}
			return SlashCommandResult{
				Output: i18n.T("automations.disabledAll", map[string]any{"count": len(enabled)}),
			}
		}
		if _, err := services.SetAutomationEnabled(target, false); err != nil {
			return SlashCommandResult{Output: i18n.T("automations.notFound", map[string]any{"id": target})}
		}
		return SlashCommandResult{Output: i18n.T("automations.disabledOne", map[string]any{"id": target})}
	}

	// 计划是多词的（"in 30 minutes"、"every 6 hours"、五段 cron），
	// 所以从前缀切出计划，剩余部分就是提示词。
	spec, prompt := SplitScheduleAndPrompt(args)
	if prompt == "" {
		return SlashCommandResult{Output: i18n.T("automations.missingPrompt", nil)}
	}

	var schedule *services.CreateAutomationInput

	if inMatch := loopInPattern.FindStringSubmatch(spec); inMatch != nil {
		step, _ := strconv.Atoi(inMatch[1])
		if step < 1 {
			return SlashCommandResult{Output: i18n.T("automations.invalidEvery", nil)}
		}
		delayMinutes := float64(step)
		if strings.HasPrefix(strings.ToLower(inMatch[2]), "h") {
			delayMinutes = float64(step * 60)
		}
		recurring := false
		schedule = &services.CreateAutomationInput{
			Prompt:       prompt,
			DelayMinutes: &delayMinutes,
			Recurring:    &recurring,
		}
	} else if everyMatch := loopEveryPattern.FindStringSubmatch(spec); everyMatch != nil {
		step, _ := strconv.Atoi(everyMatch[1])
		if step < 1 {
			return SlashCommandResult{Output: i18n.T("automations.invalidEvery", nil)}
		}
		unitWord := strings.ToLower(everyMatch[2])
		recurring := true
		input := &services.CreateAutomationInput{Prompt: prompt, Recurring: &recurring}
		switch {
		case strings.HasPrefix(unitWord, "h") && step > 24:
			// cron 的小时字段上限 23：超过后间隔规则是唯一诚实的写法，从每次触发锚定。
			input.Interval = &services.AutomationIntervalInput{Unit: "hour", Value: &step}
		case strings.HasPrefix(unitWord, "d"):
			input.Interval = &services.AutomationIntervalInput{Unit: "day", Value: &step}
		case strings.HasPrefix(unitWord, "w"):
			input.Interval = &services.AutomationIntervalInput{Unit: "week", Value: &step}
		case strings.HasPrefix(unitWord, "h"):
			cron := "0 */" + strconv.Itoa(step) + " * * *"
			input.CronExpr = &cron
		default:
			cron := "*/" + strconv.Itoa(step) + " * * * *"
			input.CronExpr = &cron
		}
		schedule = input
	} else if services.IsValidCronExpression(spec) {
		recurring := true
		cron := spec
		schedule = &services.CreateAutomationInput{Prompt: prompt, CronExpr: &cron, Recurring: &recurring}
	} else if loopDigitsPattern.MatchString(spec) {
		// `/loop 20 <prompt>` 读作每 N 分钟，正是人们会敲的写法。
		recurring := true
		cron := "*/" + spec + " * * * *"
		schedule = &services.CreateAutomationInput{Prompt: prompt, CronExpr: &cron, Recurring: &recurring}
	}

	if schedule == nil {
		return SlashCommandResult{Output: i18n.T("automations.invalidSchedule", map[string]any{"spec": spec})}
	}

	title := prompt
	if len([]rune(prompt)) > 48 {
		title = string([]rune(prompt)[:45]) + "..."
	}
	schedule.Title = title

	automation, err := services.CreateAutomation(*schedule)
	if err != nil {
		return SlashCommandResult{Output: err.Error()}
	}

	next := i18n.T("automations.nextUnknown", nil)
	if automation.NextRunAt != nil {
		next = formatLocalTime(*automation.NextRunAt)
	}
	output := cmdGreen(ui.CurrentSymbols().Check+" "+i18n.T("automations.created", nil)) + "\n" +
		cmdDim("  "+cmdCyan(automation.ID)+" "+describeSchedule(*automation)+" · "+cmdDim(next))
	return SlashCommandResult{Output: output}
}

var loopDigitsPattern = regexp.MustCompile(`^\d+$`)

// SplitScheduleAndPrompt 把参数切成计划与提示词。
func SplitScheduleAndPrompt(args []string) (spec string, prompt string) {
	headCount := 3
	if len(args) < headCount {
		headCount = len(args)
	}
	head3 := strings.Join(args[:headCount], " ")
	if loopHead3Pattern.MatchString(head3) {
		rest := []string{}
		if len(args) > 3 {
			rest = args[3:]
		}
		return head3, strings.TrimSpace(strings.Join(rest, " "))
	}

	if len(args) >= 5 {
		head5 := strings.TrimSpace(strings.Join(args[:5], " "))
		fields := strings.Fields(head5)
		looksLikeCron := len(fields) == 5
		hasNumericField := false
		if looksLikeCron {
			for _, field := range fields {
				if loopCronNumberField.MatchString(field) {
					hasNumericField = true
				}
				if !loopCronFieldPattern.MatchString(field) {
					looksLikeCron = false
					break
				}
			}
		}
		if looksLikeCron && hasNumericField && services.IsValidCronExpression(head5) {
			rest := []string{}
			if len(args) > 5 {
				rest = args[5:]
			}
			return head5, strings.TrimSpace(strings.Join(rest, " "))
		}
	}

	rest := args[1:]
	return args[0], strings.TrimSpace(strings.Join(rest, " "))
}

// describeSchedule 给三种计划模式之一生成人类可读标签。
func describeSchedule(automation services.Automation) string {
	schedule := automation.Schedule
	switch schedule.Mode {
	case "cron":
		return schedule.CronExpr
	case "interval":
		key := "automations.everyMany"
		if schedule.Value == 1 {
			key = "automations.everyOne"
		}
		return i18n.T(key, map[string]any{"value": schedule.Value, "unit": schedule.Unit})
	case "once":
		return i18n.T("automations.onceAt", map[string]any{"time": formatLocalTime(schedule.RunOnceAt)})
	default:
		return ""
	}
}

func listAutomationsOutput() SlashCommandResult {
	automations := services.ListAutomations()
	if len(automations) == 0 {
		return SlashCommandResult{Output: cmdDim(i18n.T("automations.listEmpty", nil))}
	}
	symbols := ui.CurrentSymbols()
	lines := make([]string, 0, len(automations))
	for _, automation := range automations {
		state := cmdDim(symbols.Ring)
		if automation.Enabled {
			state = cmdGreen(symbols.Check)
		}
		// 失败的定时任务显示它的重试退避，而不是假装下次触发是正常发生。
		next := cmdDim(i18n.T("automations.paused", nil))
		if automation.Enabled {
			if automation.FailCount != nil && *automation.FailCount > 0 && automation.NextRunAt != nil {
				next = cmdYellow(i18n.T("automations.retrying", map[string]any{
					"attempt": *automation.FailCount,
					"at":      formatLocalTime(*automation.NextRunAt),
				}))
			} else if automation.NextRunAt != nil {
				next = formatLocalTime(*automation.NextRunAt)
			}
		}
		lines = append(lines, "  "+state+" "+cmdCyan(automation.ID)+" "+cmdBold(describeSchedule(automation))+" · "+next+
			"\n    "+cmdDim(automation.Prompt))
	}
	out := []string{i18n.T("automations.listTitle", nil)}
	out = append(out, lines...)
	out = append(out, cmdDim(i18n.T("automations.stopHint", nil)))
	return SlashCommandResult{Output: strings.Join(out, "\n")}
}

// formatLocalTime 把毫秒时间戳格式化为本地时间（对应 JS 的 toLocaleString）。
func formatLocalTime(ms int64) string {
	return time.UnixMilli(ms).Local().Format("2006/01/02 15:04:05")
}
