// 问答提示：AskQuestion 工具与 QuizService 的多问题提示。
// 支持单选、多选、其他（自定义文本）、纯文本问题、Tab/方向键切换问题与 Esc 取消。
//
// 来源：extensions/cli/src/ui/components/QuizPrompt.tsx
package components

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

// QuizPromptQuestion 是界面理解的一道问题，镜像 QuizService 的问题形状。
type QuizPromptQuestion struct {
	Question      string   `json:"question"`
	Options       []string `json:"options,omitempty"`
	DefaultAnswer string   `json:"defaultAnswer,omitempty"`
	// MultiSelect：Space 切换选项并 Enter 提交勾选集合。
	MultiSelect bool `json:"multiSelect,omitempty"`
	// FreeText：直接输入答案，不展示选项。
	FreeText bool `json:"freeText,omitempty"`
	// Header：短标签，缺省为 Q1、Q2……
	Header string `json:"header,omitempty"`
}

// QuizPromptProps 是问答提示的属性。
type QuizPromptProps struct {
	Question      string
	Options       []string
	DefaultAnswer string
	// Questions 是问题集；为空时使用单问题字段。
	Questions []QuizPromptQuestion
	RequestID string
	OnAnswer  func(requestID string, answer string, isCustomAnswer bool, answers []coreservices.QuizItemAnswer)
	// OnCancel 在 Esc 取消整个问题集时替代 OnAnswer 被调用。
	OnCancel func(requestID string)
}

type quizQuestionState struct {
	cursor         int
	checked        []bool
	otherText      string
	editingOther   bool
	answer         *string
	answerIsCustom bool
	selected       []string
	showRequired   bool
}

func copyChecked(checked []bool) []bool {
	next := make([]bool, len(checked))
	copy(next, checked)
	return next
}

func quizToggleAt(checked []bool, index int) []bool {
	next := copyChecked(checked)
	next[index] = !next[index]
	return next
}

func quizSetAt(checked []bool, index int, value bool) []bool {
	next := copyChecked(checked)
	next[index] = value
	return next
}

func quizIsFreeText(question QuizPromptQuestion) bool {
	return question.FreeText || len(question.Options) == 0
}

func quizInitialState(question QuizPromptQuestion) quizQuestionState {
	options := question.Options
	freeText := quizIsFreeText(question)
	checked := make([]bool, len(options)+1)
	return quizQuestionState{
		cursor:       0,
		checked:      checked,
		editingOther: freeText,
	}
}

func quizNormalizeQuestions(props QuizPromptProps) []QuizPromptQuestion {
	if len(props.Questions) > 0 {
		return props.Questions
	}
	return []QuizPromptQuestion{{
		Question:      props.Question,
		Options:       props.Options,
		DefaultAnswer: props.DefaultAnswer,
	}}
}

// quizFormatAnswer：服务只携带一个字符串，多问题集折叠成可读块；
// 单个问题保持引擎一直收到的精确答案字符串。
func quizFormatAnswer(questions []QuizPromptQuestion, states []quizQuestionState) string {
	if len(questions) == 1 {
		if len(states) > 0 && states[0].answer != nil {
			return *states[0].answer
		}
		return ""
	}
	blocks := make([]string, 0, len(questions))
	for index, question := range questions {
		answer := ""
		if index < len(states) && states[index].answer != nil {
			answer = *states[index].answer
		}
		blocks = append(blocks, fmt.Sprintf("Q: %s\nA: %s", question.Question, answer))
	}
	return strings.Join(blocks, "\n\n")
}

func quizAnswersFor(questions []QuizPromptQuestion, states []quizQuestionState) []coreservices.QuizItemAnswer {
	answers := make([]coreservices.QuizItemAnswer, 0, len(questions))
	for index, question := range questions {
		answer := ""
		isCustom := false
		var selected []string
		if index < len(states) {
			state := states[index]
			if state.answer != nil {
				answer = *state.answer
			}
			isCustom = state.answerIsCustom
			if len(state.selected) > 0 {
				selected = append([]string(nil), state.selected...)
			}
		}
		answers = append(answers, coreservices.QuizItemAnswer{
			Question:       question.Question,
			Answer:         answer,
			IsCustomAnswer: isCustom,
			Selected:       selected,
		})
	}
	return answers
}

func quizNextUnanswered(states []quizQuestionState, from int) int {
	length := len(states)
	if length == 0 {
		return from
	}
	for offset := 1; offset <= length; offset++ {
		index := (from + offset) % length
		if states[index].answer == nil {
			return index
		}
	}
	return from
}

// QuizPrompt 是问答提示的状态模型。
type QuizPrompt struct {
	Props       QuizPromptProps
	questions   []QuizPromptQuestion
	states      []quizQuestionState
	activeIndex int
	submitted   bool
}

// NewQuizPrompt 创建问答提示模型。
func NewQuizPrompt(props QuizPromptProps) *QuizPrompt {
	questions := quizNormalizeQuestions(props)
	states := make([]quizQuestionState, len(questions))
	for i, question := range questions {
		states[i] = quizInitialState(question)
	}
	return &QuizPrompt{
		Props:     props,
		questions: questions,
		states:    states,
	}
}

// Questions 返回归一化后的问题集（测试用）。
func (q *QuizPrompt) Questions() []QuizPromptQuestion { return q.questions }

// ActiveIndex 返回当前问题下标（测试用）。
func (q *QuizPrompt) ActiveIndex() int { return q.activeIndex }

// Submitted 报告是否已提交或取消。
func (q *QuizPrompt) Submitted() bool { return q.submitted }

// Reset 重置状态（对应请求变化时的 useEffect）。
func (q *QuizPrompt) Reset() {
	q.questions = quizNormalizeQuestions(q.Props)
	q.states = make([]quizQuestionState, len(q.questions))
	for i, question := range q.questions {
		q.states[i] = quizInitialState(question)
	}
	q.activeIndex = 0
	q.submitted = false
}

func (q *QuizPrompt) activeQuestion() QuizPromptQuestion {
	if q.activeIndex < 0 || q.activeIndex >= len(q.questions) {
		if len(q.questions) == 0 {
			return QuizPromptQuestion{}
		}
		return q.questions[0]
	}
	return q.questions[q.activeIndex]
}

func (q *QuizPrompt) activeState() quizQuestionState {
	if q.activeIndex < 0 || q.activeIndex >= len(q.states) {
		return quizInitialState(q.activeQuestion())
	}
	return q.states[q.activeIndex]
}

func (q *QuizPrompt) updateActive(updater func(state quizQuestionState) quizQuestionState) {
	if q.activeIndex < 0 || q.activeIndex >= len(q.states) {
		return
	}
	q.states[q.activeIndex] = updater(q.states[q.activeIndex])
}

func (q *QuizPrompt) finish(next []quizQuestionState) {
	q.states = next
	q.submitted = true
	answer := quizFormatAnswer(q.questions, next)
	isCustom := false
	for _, state := range next {
		if state.answerIsCustom {
			isCustom = true
			break
		}
	}
	if q.Props.OnAnswer != nil {
		q.Props.OnAnswer(q.Props.RequestID, answer, isCustom, quizAnswersFor(q.questions, next))
	}
}

func (q *QuizPrompt) commit(answer string, isCustom bool, selected ...string) {
	value := answer
	nextStates := make([]quizQuestionState, len(q.states))
	copy(nextStates, q.states)
	state := nextStates[q.activeIndex]
	state.answer = &value
	state.answerIsCustom = isCustom
	state.selected = append([]string(nil), selected...)
	state.editingOther = false
	state.showRequired = false
	nextStates[q.activeIndex] = state

	allAnswered := true
	for _, item := range nextStates {
		if item.answer == nil {
			allAnswered = false
			break
		}
	}
	if allAnswered {
		q.finish(nextStates)
		return
	}
	q.states = nextStates
	q.activeIndex = quizNextUnanswered(nextStates, q.activeIndex)
}

func (q *QuizPrompt) moveQuestion(delta int) {
	length := len(q.questions)
	if length == 0 {
		return
	}
	q.activeIndex = (q.activeIndex + delta + length) % length
}

func (q *QuizPrompt) moveCursor(delta int) {
	options := q.activeQuestion().Options
	rows := len(options) + 1
	q.updateActive(func(state quizQuestionState) quizQuestionState {
		state.cursor = (state.cursor + delta + rows) % rows
		return state
	})
}

func (q *QuizPrompt) appendOtherText(input string) {
	q.updateActive(func(state quizQuestionState) quizQuestionState {
		state.editingOther = true
		state.otherText += input
		return state
	})
}

func (q *QuizPrompt) deleteOtherText() {
	q.updateActive(func(state quizQuestionState) quizQuestionState {
		runes := []rune(state.otherText)
		if len(runes) > 0 {
			state.otherText = string(runes[:len(runes)-1])
		}
		return state
	})
}

func (q *QuizPrompt) selectedLabels(state quizQuestionState) []string {
	question := q.activeQuestion()
	options := question.Options
	otherIndex := len(options)
	labels := make([]string, 0, len(options)+1)
	for index, option := range options {
		if index < len(state.checked) && state.checked[index] {
			labels = append(labels, option)
		}
	}
	other := strings.TrimSpace(state.otherText)
	if otherIndex < len(state.checked) && state.checked[otherIndex] && other != "" {
		labels = append(labels, other)
	}
	return labels
}

func (q *QuizPrompt) submitSelection() {
	state := q.activeState()
	labels := q.selectedLabels(state)
	if len(labels) == 0 {
		q.updateActive(func(s quizQuestionState) quizQuestionState {
			s.showRequired = true
			return s
		})
		return
	}
	otherIndex := len(q.activeQuestion().Options)
	usesOther := otherIndex < len(state.checked) && state.checked[otherIndex] && strings.TrimSpace(state.otherText) != ""
	q.commit(strings.Join(labels, ", "), usesOther, labels...)
}

func (q *QuizPrompt) commitOther() {
	state := q.activeState()
	question := q.activeQuestion()
	text := strings.TrimSpace(state.otherText)
	if text == "" {
		text = question.DefaultAnswer
	}
	if text == "" {
		otherIndex := len(question.Options)
		q.updateActive(func(s quizQuestionState) quizQuestionState {
			s.editingOther = false
			if otherIndex < len(s.checked) {
				s.checked = quizSetAt(s.checked, otherIndex, false)
			}
			s.showRequired = true
			return s
		})
		return
	}
	multi := question.MultiSelect && !quizIsFreeText(question)
	otherIndex := len(question.Options)
	if multi {
		q.updateActive(func(s quizQuestionState) quizQuestionState {
			s.otherText = text
			s.editingOther = false
			if otherIndex < len(s.checked) {
				s.checked = quizSetAt(s.checked, otherIndex, true)
			}
			return s
		})
		return
	}
	q.commit(text, true)
}

func (q *QuizPrompt) toggleAtCursor() {
	state := q.activeState()
	otherIndex := len(q.activeQuestion().Options)
	if state.cursor == otherIndex {
		q.updateActive(func(s quizQuestionState) quizQuestionState {
			turningOn := !s.checked[otherIndex]
			s.checked = quizToggleAt(s.checked, otherIndex)
			s.editingOther = turningOn
			s.showRequired = false
			return s
		})
		return
	}
	q.updateActive(func(s quizQuestionState) quizQuestionState {
		s.checked = quizToggleAt(s.checked, s.cursor)
		s.showRequired = false
		return s
	})
}

func (q *QuizPrompt) submit() {
	state := q.activeState()
	question := q.activeQuestion()
	options := question.Options
	otherIndex := len(options)
	multi := question.MultiSelect && !quizIsFreeText(question)
	if state.editingOther && state.cursor == otherIndex {
		q.commitOther()
		return
	}
	if state.cursor == otherIndex {
		if multi {
			q.submitSelection()
		} else {
			q.updateActive(func(s quizQuestionState) quizQuestionState {
				s.editingOther = true
				return s
			})
		}
		return
	}
	if multi {
		q.submitSelection()
		return
	}
	if state.cursor >= 0 && state.cursor < len(options) {
		q.commit(options[state.cursor], false)
	}
}

func (q *QuizPrompt) handleOtherEdit(input string, key Key) {
	if key.Return {
		q.commitOther()
		return
	}
	if key.Backspace || key.Delete {
		q.deleteOtherText()
		return
	}
	if key.UpArrow {
		q.moveCursor(-1)
		return
	}
	if key.DownArrow {
		q.moveCursor(1)
		return
	}
	if input != "" && !key.Ctrl && !key.Meta {
		q.appendOtherText(input)
	}
}

func (q *QuizPrompt) handleFreeText(input string, key Key) {
	if key.Return {
		state := q.activeState()
		text := strings.TrimSpace(state.otherText)
		if text == "" {
			text = q.activeQuestion().DefaultAnswer
		}
		if text != "" {
			q.commit(text, true)
		}
		return
	}
	if key.Backspace || key.Delete {
		q.deleteOtherText()
		return
	}
	if input != "" && !key.Ctrl && !key.Meta {
		q.appendOtherText(input)
	}
}

func (q *QuizPrompt) handleQuestionInput(input string, key Key) {
	state := q.activeState()
	question := q.activeQuestion()
	freeText := quizIsFreeText(question)
	if freeText {
		q.handleFreeText(input, key)
		return
	}
	otherIndex := len(question.Options)
	if state.editingOther && state.cursor == otherIndex {
		q.handleOtherEdit(input, key)
		return
	}
	if key.UpArrow {
		q.moveCursor(-1)
		return
	}
	if key.DownArrow {
		q.moveCursor(1)
		return
	}
	if key.Return {
		q.submit()
		return
	}
	multi := question.MultiSelect && !quizIsFreeText(question)
	if multi && input == " " {
		q.toggleAtCursor()
		return
	}
	// 只有光标停在 Other 行时输入才会开始自定义回答；在普通选项上按字母不改写选项。
	if input != "" && !key.Ctrl && !key.Meta && state.cursor == otherIndex {
		q.updateActive(func(s quizQuestionState) quizQuestionState {
			s.editingOther = true
			s.otherText += input
			if multi {
				s.checked = quizSetAt(s.checked, otherIndex, true)
			}
			s.showRequired = false
			return s
		})
	}
}

// HandleKey 处理一次按键（对应 useInput 回调）。
func (q *QuizPrompt) HandleKey(input string, key Key) {
	if q.submitted {
		return
	}
	if key.Escape || (key.Ctrl && input == "c") {
		q.submitted = true
		if q.Props.OnCancel != nil {
			q.Props.OnCancel(q.Props.RequestID)
			return
		}
		cancelled := i18n.T("quiz.cancelled", nil)
		answers := make([]coreservices.QuizItemAnswer, 0, len(q.questions))
		for _, question := range q.questions {
			answers = append(answers, coreservices.QuizItemAnswer{
				Question:       question.Question,
				Answer:         cancelled,
				IsCustomAnswer: true,
			})
		}
		if q.Props.OnAnswer != nil {
			q.Props.OnAnswer(q.Props.RequestID, cancelled, true, answers)
		}
		return
	}
	if key.Tab {
		if key.Shift || key.ShiftTab {
			q.moveQuestion(-1)
		} else {
			q.moveQuestion(1)
		}
		return
	}
	if key.LeftArrow {
		q.moveQuestion(-1)
		return
	}
	if key.RightArrow {
		q.moveQuestion(1)
		return
	}
	q.handleQuestionInput(input, key)
}

// Render 渲染问答提示；已提交时返回空串。
func (q *QuizPrompt) Render() string {
	if q.submitted {
		return ""
	}
	theme := compDefaultTheme
	syms := compSymbols()
	question := q.activeQuestion()
	state := q.activeState()
	options := question.Options
	otherIndex := len(options)
	multi := question.MultiSelect && !quizIsFreeText(question)
	freeText := quizIsFreeText(question)

	hint := i18n.T("quiz.hint", nil)
	if multi {
		hint = i18n.T("quiz.hintMulti", nil)
	} else if freeText {
		hint = i18n.T("quiz.typeAnswer", nil)
	}

	otherHasText := otherIndex < len(state.checked) && state.checked[otherIndex] && strings.TrimSpace(state.otherText) != ""

	lines := make([]string, 0, 12)

	// 问题标签行。
	tabParts := make([]string, 0, len(q.questions))
	for index, item := range q.questions {
		answered := index < len(q.states) && q.states[index].answer != nil
		active := index == q.activeIndex
		label := item.Header
		if label == "" {
			label = fmt.Sprintf("Q%d", index+1)
		}
		mark := syms.Ring
		if answered {
			mark = syms.Check
		}
		color := theme.Text.Secondary
		if active {
			color = theme.Accent
		}
		tabParts = append(tabParts, compStyle(mark+" "+compSanitizeTerminalText(label), color, "", active, false, false, false, !active && !answered))
	}
	lines = append(lines, strings.Join(tabParts, " "))
	lines = append(lines, "")
	lines = append(lines, compStyle("? ", theme.Accent, "", true, false, false, false, false)+compStyle(compSanitizeTerminalText(question.Question), "", "", true, false, false, false, false))

	if freeText {
		lines = append(lines, "  "+compStyle(syms.Selected+" ", theme.Accent, "", false, false, false, false, false)+
			compSanitizeTerminalText(state.otherText)+compStyle("▊", "gray", "", false, false, false, false, false))
		if question.DefaultAnswer != "" && state.otherText == "" {
			lines = append(lines, "")
			lines = append(lines, "  "+compStyle(i18n.T("quiz.pressEnterDefault", map[string]any{"value": question.DefaultAnswer}), "gray", "", false, false, false, false, true))
		}
	} else {
		for index, option := range options {
			focused := index == state.cursor
			marked := index < len(state.checked) && state.checked[index]
			pointer := "  "
			if focused {
				pointer = syms.Selected + " "
			}
			row := "  " + compStyle(pointer, theme.Accent, "", false, false, false, false, false)
			if multi {
				box := "[ ] "
				boxColor := theme.Text.Secondary
				if marked {
					box = "[" + syms.Check + "] "
					boxColor = theme.Accent
				}
				row += compStyle(box, boxColor, "", false, false, false, false, false)
			}
			textColor := theme.Text.Primary
			if focused || (multi && marked) {
				textColor = theme.Accent
			}
			row += compStyle(compSanitizeTerminalText(option), textColor, "", focused, false, false, false, false)
			lines = append(lines, row)
		}
		// Other 行。
		focused := state.cursor == otherIndex
		pointer := "  "
		if focused {
			pointer = syms.Selected + " "
		}
		otherColor := theme.Text.Primary
		if focused {
			otherColor = theme.Accent
		}
		row := "  " + compStyle(pointer, otherColor, "", false, false, false, false, false)
		if multi {
			box := "[ ] "
			boxColor := theme.Text.Secondary
			if otherHasText {
				box = "[" + syms.Check + "] "
				boxColor = theme.Accent
			}
			row += compStyle(box, boxColor, "", false, false, false, false, false)
		}
		row += compStyle(i18n.T("quiz.other", nil), otherColor, "", focused, false, false, false, false)
		if state.editingOther {
			row += ": " + compSanitizeTerminalText(state.otherText)
			if focused {
				row += compStyle("▊", "gray", "", false, false, false, false, false)
			}
		} else {
			row += compStyle(" ("+i18n.T("quiz.otherHint", nil)+")", "gray", "", false, false, false, false, true)
		}
		lines = append(lines, row)
		if state.showRequired {
			lines = append(lines, "")
			lines = append(lines, "  "+compStyle(i18n.T("quiz.selectAtLeastOne", nil), theme.Status.Error, "", false, false, false, false, false))
		}
	}
	lines = append(lines, "")
	lines = append(lines, compStyle(hint, "gray", "", false, false, false, false, true))
	return strings.Join(lines, "\n")
}

// quizQuestionsKey 返回问题集的稳定标识（对应 TS questionsKey）。
func quizQuestionsKey(questions []QuizPromptQuestion) string {
	parts := make([]string, 0, len(questions))
	for _, item := range questions {
		raw, _ := json.Marshal(item)
		parts = append(parts, string(raw))
	}
	return strings.Join(parts, "|")
}
