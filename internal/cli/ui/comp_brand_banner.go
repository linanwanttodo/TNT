// 启动页品牌横幅：四行（或窄屏两行）字标在上，版本、模型与帮助指向三行紧随其下，
// 整块左对齐贴左边缘。
//
// 来源：extensions/cli/src/ui/components/BrandBanner.tsx
package ui

import (
	"fmt"
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

var brandLogoRows = []string{
	"███████  ██   ██  ███████",
	" █████   ███  ██   █████ ",
	"  ███    ██ █ ██    ███  ",
	"  ███    ██  ███    ███  ",
}

var brandCompactLogoRows = []string{"▀██▀ █▄ █ ▀██▀", " ██  █ ▀█  ██ "}

const (
	brandWideLogoMinColumns    = 30
	brandCompactLogoMinColumns = 20
)

// BrandBannerProps 是品牌横幅的输入。
type BrandBannerProps struct {
	Version string
	Columns int
	Model   *ModelStatus
	// NoColor 覆盖环境探测（nil 时读 NO_COLOR）。
	NoColor *bool
}

// RenderBrandBanner 渲染横幅文本：字标在上，版本/模型/帮助三行在下方左对齐。
func RenderBrandBanner(props BrandBannerProps) string {
	columns := props.Columns
	if columns <= 0 {
		columns = 80
	}
	modelName := "—"
	if props.Model != nil {
		if name := props.Model.DisplayName(); name != "" {
			modelName = name
		}
	}
	thinking := GetThinkingDepth(props.Model)
	var logo []string
	if columns >= brandWideLogoMinColumns {
		logo = brandLogoRows
	} else if columns >= brandCompactLogoMinColumns {
		logo = brandCompactLogoRows
	}
	noColor := os.Getenv("NO_COLOR") != ""
	if props.NoColor != nil {
		noColor = *props.NoColor
	}
	theme := tuiTheme()
	logoColor := theme.ClaudeShimmer
	if noColor {
		logoColor = ""
	}

	modelLine := modelName
	if thinking != "" {
		modelLine += " · " + thinking
	}
	texts := []string{
		compStyle(fmt.Sprintf("TNT CLI v%s", props.Version), "", "", true, false, false, false, false),
		compStyle(modelLine, theme.Text.Secondary, "", false, false, false, false, false),
		compStyle(i18n.T("intro.helpHint", nil), theme.Text.Secondary, "", false, false, false, false, false),
	}

	lines := make([]string, 0, len(logo)+len(texts)+1)
	for _, row := range logo {
		lines = append(lines, compStyle(row, logoColor, "", false, false, false, false, false))
	}
	if len(logo) > 0 {
		lines = append(lines, "")
	}
	lines = append(lines, texts...)
	return strings.Join(lines, "\n")
}
