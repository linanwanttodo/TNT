// review 子命令的 argv 解析：把 flag 解析成 ReviewOptions，校验 --format，
// 然后交给 Review 执行。Go 没有 commander，这里手写一个等价解析器。
//
// 来源：extensions/cli/src/commands/reviewCommand.ts
package commands

import (
	"fmt"
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

const reviewCommandUsage = `Run AI-powered reviews on your changes

Usage: tnt review [options]

Options:
  --base <ref>                  Base git ref to diff against (default: auto-detect)
  --uncommitted                 Review only uncommitted changes (staged and unstaged) instead of the branch diff
  --commit <ref>                Review one commit as it stood, instead of the branch diff
  --range <spec>                Review an arbitrary git range (e.g. main...HEAD, HEAD~3)
  --pr <number>                 Review a GitHub pull request and post the results back to it (diff read with gh)
  --check                       Post a tnt review check run with the verdict (with --pr)
  --format <format>             Output format (text, json)
  --fix                         Automatically apply suggested fixes
  --patch                       Show patches
  --fail-fast                   Stop on first failure
  --review-agents <agents...>   Specific review agents to run
  --review-model <name>         Run the review agents on this model instead of the session model
  --verbose                     Enable verbose logging
  -h, --help                    Show this help
`

// RunReviewCommand 解析 argv 并执行 review 子命令；返回进程退出码。
func RunReviewCommand(args []string) int {
	options := ReviewOptions{}
	formatProvided := false
	formatValue := ""

	nextValue := func(index int, flag string) (string, bool) {
		if index+1 >= len(args) {
			fmt.Fprintf(os.Stderr, "error: option '%s' argument missing\n", flag)
			return "", false
		}
		return args[index+1], true
	}

	for i := 0; i < len(args); i++ {
		arg := args[i]
		name := arg
		inline := ""
		hasInline := false
		if strings.HasPrefix(arg, "--") {
			if eq := strings.Index(arg, "="); eq != -1 {
				name = arg[:eq]
				inline = arg[eq+1:]
				hasInline = true
			}
		}
		valueFor := func() (string, bool) {
			if hasInline {
				return inline, true
			}
			return nextValue(i, name)
		}

		switch name {
		case "-h", "--help":
			fmt.Print(reviewCommandUsage)
			return 0
		case "--base":
			value, ok := valueFor()
			if !ok {
				return 1
			}
			if !hasInline {
				i++
			}
			options.Base = value
		case "--uncommitted":
			options.Uncommitted = true
		case "--commit":
			value, ok := valueFor()
			if !ok {
				return 1
			}
			if !hasInline {
				i++
			}
			options.Commit = value
		case "--range":
			value, ok := valueFor()
			if !ok {
				return 1
			}
			if !hasInline {
				i++
			}
			options.Range = value
		case "--pr":
			value, ok := valueFor()
			if !ok {
				return 1
			}
			if !hasInline {
				i++
			}
			options.PR = value
		case "--check":
			options.Check = true
		case "--format":
			value, ok := valueFor()
			if !ok {
				return 1
			}
			if !hasInline {
				i++
			}
			formatProvided = true
			formatValue = value
		case "--fix":
			options.Fix = true
		case "--patch":
			options.Patch = true
		case "--fail-fast":
			options.FailFast = true
		case "--review-agents":
			if hasInline {
				if inline != "" {
					options.ReviewAgents = append(options.ReviewAgents, inline)
				}
				continue
			}
			for i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				options.ReviewAgents = append(options.ReviewAgents, args[i])
			}
		case "--review-model":
			value, ok := valueFor()
			if !ok {
				return 1
			}
			if !hasInline {
				i++
			}
			options.ReviewModel = value
		case "--verbose":
			options.Verbose = true
		default:
			if strings.HasPrefix(arg, "-") {
				fmt.Fprintf(os.Stderr, "error: unknown option '%s'\n", arg)
				return 1
			}
			fmt.Fprintf(os.Stderr, "error: unexpected argument '%s'\n", arg)
			return 1
		}
	}

	var requestedFormat *string
	if formatProvided {
		requestedFormat = &formatValue
	}
	if UnsupportedReviewFormat(requestedFormat) != nil {
		err := config.HandleValidationErrors([]config.ValidationError{{
			Code: "INVALID_REVIEW_FORMAT",
			Message: i18n.T("cli.unsupportedFormat", map[string]any{
				"value":    *requestedFormat,
				"command":  "review",
				"expected": "text, json",
			}),
		}})
		if err != nil {
			return 1
		}
	}
	options.Format = formatValue
	return Review(options)
}
