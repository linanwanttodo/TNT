// 文件用途：AskQuestion 工具：向用户提出澄清问题（兼容旧的 question/options 形态与
// 新的 questions 集合形态），并把答案格式化为模型可读文案。
//
// 来源：core/tools/askQuestion.ts
package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/engine"
)

const askQuestionMaxQuestions = 8

// AskQuestionArgs 是 AskQuestion 的参数。
type AskQuestionArgs struct {
	Question      any
	Options       any
	DefaultAnswer any
	Questions     any
}

// AskQuestionItem 是规范化后的单条问题。
type AskQuestionItem struct {
	Question      string
	Options       []string
	HasOptions    bool
	DefaultAnswer *string
	MultiSelect   *bool
	FreeText      *bool
	Header        *string
}

// AskQuestionAnswer 是单题答案。
type AskQuestionAnswer struct {
	Question       string
	Answer         string
	Selected       []string
	IsCustomAnswer bool
}

// AskQuestionOutcome 是问答结果。
type AskQuestionOutcome struct {
	Answers        []AskQuestionAnswer
	Answer         string
	IsCustomAnswer bool
}

// askQuestionFallbackHook 是没有宿主 quiz 端口时的问答去处（CLI 交互）。
// shortcut: core/services/QuizService.ts 未落盘前为空；由宿主注入。
var askQuestionFallbackHook func(ctx context.Context, questions []engine.QuizQuestion, signal context.Context) (engine.QuizAnswer, error)

func askRequiredString(value any, fieldPath string) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("%s must be a non-empty string", fieldPath)
	}
	return text, nil
}

func askStringOptions(value any, fieldPath string) ([]string, error) {
	if value == nil {
		return []string{}, nil
	}
	items, ok := value.([]any)
	if !ok {
		if typed, okStrings := value.([]string); okStrings {
			items = make([]any, len(typed))
			for i, s := range typed {
				items[i] = s
			}
		} else {
			return nil, fmt.Errorf("%s must be an array of strings", fieldPath)
		}
	}
	options := make([]string, 0, len(items))
	for index, item := range items {
		option, ok := item.(string)
		if !ok || option == "" {
			return nil, fmt.Errorf("%s[%d] must be a non-empty string", fieldPath, index)
		}
		options = append(options, option)
	}
	return options, nil
}

func askOptionalString(value any, fieldPath string) (*string, error) {
	if value == nil {
		return nil, nil
	}
	text, ok := value.(string)
	if !ok {
		return nil, fmt.Errorf("%s must be a string", fieldPath)
	}
	return &text, nil
}

func askOptionalBoolean(value any, fieldPath string) (*bool, error) {
	if value == nil {
		return nil, nil
	}
	flag, ok := value.(bool)
	if !ok {
		return nil, fmt.Errorf("%s must be a boolean", fieldPath)
	}
	return &flag, nil
}

func normalizeAskQuestion(value any, fieldPath string) (AskQuestionItem, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return AskQuestionItem{}, fmt.Errorf("%s must be an object", fieldPath)
	}
	question, err := askRequiredString(record["question"], fieldPath+".question")
	if err != nil {
		return AskQuestionItem{}, err
	}
	item := AskQuestionItem{Question: question}
	if optionsValue, exists := record["options"]; exists && optionsValue != nil {
		options, err := askStringOptions(optionsValue, fieldPath+".options")
		if err != nil {
			return AskQuestionItem{}, err
		}
		item.Options = options
		item.HasOptions = true
	}
	if value, exists := record["defaultAnswer"]; exists && value != nil {
		parsed, err := askOptionalString(value, fieldPath+".defaultAnswer")
		if err != nil {
			return AskQuestionItem{}, err
		}
		item.DefaultAnswer = parsed
	}
	if value, exists := record["multiSelect"]; exists && value != nil {
		parsed, err := askOptionalBoolean(value, fieldPath+".multiSelect")
		if err != nil {
			return AskQuestionItem{}, err
		}
		item.MultiSelect = parsed
	}
	if value, exists := record["freeText"]; exists && value != nil {
		parsed, err := askOptionalBoolean(value, fieldPath+".freeText")
		if err != nil {
			return AskQuestionItem{}, err
		}
		item.FreeText = parsed
	}
	if value, exists := record["header"]; exists && value != nil {
		parsed, err := askOptionalString(value, fieldPath+".header")
		if err != nil {
			return AskQuestionItem{}, err
		}
		item.Header = parsed
	}
	return item, nil
}

// askQuestionSet 解析调用参数：questions 集合优先于旧的 question/options。
func askQuestionSet(args map[string]any) ([]AskQuestionItem, error) {
	if raw, exists := args["questions"]; exists && raw != nil {
		items, ok := raw.([]any)
		if !ok || len(items) == 0 {
			return nil, errors.New("questions must be a non-empty array")
		}
		if len(items) > askQuestionMaxQuestions {
			return nil, fmt.Errorf("AskQuestion accepts at most %d questions", askQuestionMaxQuestions)
		}
		questions := make([]AskQuestionItem, 0, len(items))
		for index, item := range items {
			normalized, err := normalizeAskQuestion(item, fmt.Sprintf("questions[%d]", index))
			if err != nil {
				return nil, err
			}
			questions = append(questions, normalized)
		}
		return questions, nil
	}
	question, err := askRequiredString(args["question"], "question")
	if err != nil {
		return nil, err
	}
	item := AskQuestionItem{Question: question}
	if optionsValue, exists := args["options"]; exists && optionsValue != nil {
		options, err := askStringOptions(optionsValue, "options")
		if err != nil {
			return nil, err
		}
		item.Options = options
		item.HasOptions = true
	}
	if defaultValue, exists := args["defaultAnswer"]; exists && defaultValue != nil {
		parsed, err := askOptionalString(defaultValue, "defaultAnswer")
		if err != nil {
			return nil, err
		}
		item.DefaultAnswer = parsed
	}
	return []AskQuestionItem{item}, nil
}

func describeAskSingle(question AskQuestionItem, answer AskQuestionAnswer) string {
	options := question.Options
	if len(options) > 0 {
		if len(answer.Selected) > 1 {
			quoted := make([]string, 0, len(answer.Selected))
			for _, option := range answer.Selected {
				quoted = append(quoted, fmt.Sprintf("%q", option))
			}
			return "User selected options: " + strings.Join(quoted, ", ")
		}
		for index, option := range options {
			if option == answer.Answer {
				return fmt.Sprintf("User selected option %d: %q", index+1, answer.Answer)
			}
		}
		return fmt.Sprintf("User provided custom answer: %q", answer.Answer)
	}
	return fmt.Sprintf("User answered: %q", answer.Answer)
}

func askQuestionToEngine(item AskQuestionItem, index int) engine.QuizQuestion {
	question := engine.QuizQuestion{
		Question: item.Question,
		Options:  item.Options,
	}
	if item.MultiSelect != nil {
		question.MultiSelect = *item.MultiSelect
	}
	if item.DefaultAnswer != nil {
		question.DefaultOption = *item.DefaultAnswer
	}
	if item.FreeText != nil && *item.FreeText {
		question.AllowOther = true
	}
	if item.Header != nil {
		question.Header = *item.Header
	}
	if question.Header == "" {
		question.Header = fmt.Sprintf("Q%d", index+1)
	}
	return question
}

func parseAskOutcome(raw engine.QuizAnswer) AskQuestionOutcome {
	outcome := AskQuestionOutcome{}
	if raw == nil {
		return outcome
	}
	if answer, ok := raw["answer"].(string); ok {
		outcome.Answer = answer
	}
	if isCustom, ok := raw["isCustomAnswer"].(bool); ok {
		outcome.IsCustomAnswer = isCustom
	}
	if list, ok := raw["answers"].([]any); ok {
		for index, item := range list {
			record, ok := item.(map[string]any)
			if !ok {
				continue
			}
			answer := AskQuestionAnswer{}
			if q, ok := record["question"].(string); ok {
				answer.Question = q
			}
			if a, ok := record["answer"].(string); ok {
				answer.Answer = a
			}
			if isCustom, ok := record["isCustomAnswer"].(bool); ok {
				answer.IsCustomAnswer = isCustom
			}
			switch selected := record["selected"].(type) {
			case []any:
				for _, s := range selected {
					if text, ok := s.(string); ok {
						answer.Selected = append(answer.Selected, text)
					}
				}
			case []string:
				answer.Selected = append(answer.Selected, selected...)
			}
			if outcome.Answers == nil {
				outcome.Answers = make([]AskQuestionAnswer, index)
			}
			outcome.Answers = append(outcome.Answers, answer)
		}
	}
	return outcome
}

// AskQuestionTool 是 AskQuestion 工具定义。
var AskQuestionTool = &Tool{
	Name:        "AskQuestion",
	DisplayName: "Ask Question",
	Description: `Ask the user a clarifying question to gather requirements, preferences, or implementation details before proceeding.
Guidelines:
- You should use this tool **whenever you want to clarify your assumption or need answers to build your plan**.
- DO NOT supply "other" or "none of the above" or similar as an option. User can always provide a free-form answer when needed.
`,
	Parameters: ToolParametersSchema{
		Type: "object",
		Properties: map[string]ParameterSchema{
			"question": {
				Type:        "string",
				Description: "The question to ask in the legacy single-question form. Omit when using questions.",
			},
			"options": {
				Type:        "array",
				Description: "The list of choices for the legacy single question. Leave as empty array if the user should provide a free-form answer.",
				Items:       &ParameterSchemaItems{Type: "string"},
			},
			"defaultAnswer": {
				Type:        "string",
				Description: "Default answer if user presses Enter without providing input",
			},
			"questions": {
				Type:        "array",
				Description: "Ask up to 8 questions in one prompt. Use this instead of question/options to collect answers together.",
				MaxItems:    intPtrLocal(askQuestionMaxQuestions),
				Items: &ParameterSchemaItems{
					Type:     "object",
					Required: []string{"question"},
					Properties: map[string]ParameterSchema{
						"question": {
							Type:        "string",
							Description: "The question to ask",
						},
						"options": {
							Type:        "array",
							Description: "The list of choices. Leave empty or omit when the answer is typed free-form.",
							Items:       &ParameterSchemaItems{Type: "string"},
						},
						"defaultAnswer": {
							Type:        "string",
							Description: "Default answer for an empty free-form submission",
						},
						"multiSelect": {
							Type:        "boolean",
							Description: "Allow selecting more than one option",
						},
						"freeText": {
							Type:        "boolean",
							Description: "Ask for a typed answer instead of choices",
						},
						"header": {
							Type:        "string",
							Description: "Short tab label; defaults to Q1, Q2, ...",
						},
					},
				},
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySelf,
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		questions, err := askQuestionSet(args)
		if err != nil {
			return nil, err
		}
		ctx := context.Background()
		var signal context.Context
		toolCallID := ""
		if runCtx != nil {
			if runCtx.Signal != nil {
				signal = runCtx.Signal
				ctx = runCtx.Signal
			}
			toolCallID = runCtx.ToolCallID
		}
		engineQuestions := make([]engine.QuizQuestion, 0, len(questions))
		for index, question := range questions {
			engineQuestions = append(engineQuestions, askQuestionToEngine(question, index))
		}
		var raw engine.QuizAnswer
		services, ok := engine.TryEngineServices(ctx)
		if ok && services != nil && services.Quiz != nil {
			raw, err = services.Quiz.AskQuestions(ctx, engineQuestions, toolCallID, signal)
		} else if askQuestionFallbackHook != nil {
			raw, err = askQuestionFallbackHook(ctx, engineQuestions, signal)
		} else {
			err = errors.New("AskQuestion is unavailable: no interactive quiz service is attached")
		}
		if err != nil {
			return nil, err
		}
		outcome := parseAskOutcome(raw)
		if len(questions) == 1 {
			answer := AskQuestionAnswer{Question: questions[0].Question, Answer: outcome.Answer, IsCustomAnswer: outcome.IsCustomAnswer}
			if len(outcome.Answers) > 0 {
				answer = outcome.Answers[0]
			}
			return describeAskSingle(questions[0], answer), nil
		}
		return "User answered:\n" + outcome.Answer, nil
	},
}

func intPtrLocal(value int) *int { return &value }
