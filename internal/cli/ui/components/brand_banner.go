// 启动页品牌横幅：居中的四行（或窄屏两行）字标，加上版本、模型与帮助指向。
//
// 来源：extensions/cli/src/ui/components/BrandBanner.tsx
package components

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

func brandCenterLine(text string, columns int) string {
	if columns <= 0 {
		return text
	}
	padding := (columns - compRunewidth(text)) / 2
	if padding < 0 {
		padding = 0
	}
	return strings.Repeat(" ", padding) + text
}

// RenderBrandBanner 渲染横幅文本。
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
	logoColor := compDefaultTheme.ClaudeShimmer
	if noColor {
		logoColor = ""
	}

	lines := make([]string, 0, len(logo)+5)
	for _, row := range logo {
		lines = append(lines, compStyle(brandCenterLine(row, columns), logoColor, "", false, false, false, false, false))
	}
	if len(logo) > 0 {
		lines = append(lines, "")
	}
	lines = append(lines, compStyle(brandCenterLine(fmt.Sprintf("TNT CLI v%s", props.Version), columns), "", "", true, false, false, false, false))
	modelLine := modelName
	if thinking != "" {
		modelLine += " · " + thinking
	}
	lines = append(lines, compStyle(brandCenterLine(modelLine, columns), compDefaultTheme.Text.Secondary, "", false, false, false, false, false))
	lines = append(lines, compStyle(brandCenterLine(i18n.T("intro.helpHint", nil), columns), compDefaultTheme.Text.Secondary, "", false, false, false, false, false))
	return strings.Join(lines, "\n")
}
