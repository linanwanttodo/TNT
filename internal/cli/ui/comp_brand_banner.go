// 启动页品牌横幅：居中的四行（或窄屏两行）字标，加上版本、模型与帮助指向。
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

// RenderBrandBanner 渲染横幅文本：宽屏时字标在左、三行说明在其右侧垂直居中，
// 整块水平居中；窄屏或字标行数不够时退回上下堆叠（字标整体按同一偏移居中）。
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
	textWidths := []int{
		compRunewidth(fmt.Sprintf("TNT CLI v%s", props.Version)),
		compRunewidth(modelLine),
		compRunewidth(i18n.T("intro.helpHint", nil)),
	}

	logoWidth := 0
	for _, row := range logo {
		if width := compRunewidth(row); width > logoWidth {
			logoWidth = width
		}
	}
	textWidth := 0
	for _, width := range textWidths {
		if width > textWidth {
			textWidth = width
		}
	}

	// 字标够高且整块放得下：字标在左，三行说明在右并垂直居中。
	if len(logo) >= len(texts) && columns >= logoWidth+2+textWidth {
		blockWidth := logoWidth + 2 + textWidth
		padding := (columns - blockWidth) / 2
		if padding < 0 {
			padding = 0
		}
		top := (len(logo) - len(texts)) / 2
		lines := make([]string, 0, len(logo))
		for index, row := range logo {
			left := row + strings.Repeat(" ", logoWidth-compRunewidth(row))
			line := strings.Repeat(" ", padding) + compStyle(left, logoColor, "", false, false, false, false, false)
			if textIndex := index - top; textIndex >= 0 && textIndex < len(texts) {
				line += "  " + texts[textIndex]
			}
			lines = append(lines, line)
		}
		return strings.Join(lines, "\n")
	}

	lines := make([]string, 0, len(logo)+len(texts)+1)
	// 字标行自带前导空格，必须按最宽行算一次偏移，整块才是正的。
	logoPadding := 0
	if columns > logoWidth {
		logoPadding = (columns - logoWidth) / 2
	}
	for _, row := range logo {
		lines = append(lines, strings.Repeat(" ", logoPadding)+compStyle(row, logoColor, "", false, false, false, false, false))
	}
	if len(logo) > 0 {
		lines = append(lines, "")
	}
	// 三行说明共用同一条左边缘，整块按显示宽度居中。
	textPadding := 0
	if columns > textWidth {
		textPadding = (columns - textWidth) / 2
	}
	for _, text := range texts {
		lines = append(lines, strings.Repeat(" ", textPadding)+text)
	}
	return strings.Join(lines, "\n")
}

// brandCenterLineStyled 按显示宽度居中一段已着色的文本。
func brandCenterLineStyled(text string, columns int) string {
	width := compRunewidth(text)
	if columns <= 0 || width >= columns {
		return text
	}
	return strings.Repeat(" ", (columns-width)/2) + text
}
