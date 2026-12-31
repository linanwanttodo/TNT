// 内置配色表：它们独立于注册表，`tokens.go` 重新导出公开的那些。
//
// 来源：extensions/cli/src/ui/theme/presets.ts
package theme

// DarkTheme 是标准深色主题（默认终端主题）。
var DarkTheme = Theme{
	Text: ThemeText{
		Primary:   "white",
		Secondary: "gray",
		Subtle:    "gray",
		Inverse:   "black",
	},
	Status: ThemeStatus{
		Success: "green",
		Error:   "red",
		Warning: "gray",
		Running: "gray",
		Idle:    "gray",
	},
	Border: ThemeBorder{
		Default: "gray",
		Focus:   "#5ac8fa",
	},
	Background: ThemeBackground{
		Composer: "#444444",
	},
	Accent:        "#5ac8fa",
	User:          "blue",
	Claude:        "#5ac8fa",
	ClaudeShimmer: "#8ad9fb",
	Permission:    "#5ac8fa",
	Suggestion:    "#5ac8fa",
	Tool: ThemeTool{
		PendingBackground:  "#1c1c1c",
		SuccessBackground:  "#10261a",
		ErrorBackground:    "#2a1214",
		CanceledBackground: "#262011",
		Output:             "white",
		Hint:               "gray",
	},
	Diff: ThemeDiff{
		AddBackground:  "#163b24",
		AddText:        "greenBright",
		DelBackground:  "#3b1a1e",
		DelText:        "redBright",
		ContextText:    "white",
		GutterText:     "gray",
		HunkBackground: "#1f242c",
		HunkText:       "cyan",
	},
	Syntax: SyntaxTheme{
		Keyword:     "magenta",
		String:      "green",
		Comment:     "gray",
		Number:      "cyan",
		Operator:    "white",
		Punctuation: "white",
		Function:    "yellow",
		Variable:    "white",
		Property:    "blue",
		Class:       "yellow",
		Constant:    "cyan",
		Regex:       "red",
		Default:     "white",
	},
	SyntaxName: "TNT Dark",
}

// TntDarkTheme 是纯平色深色主题，品牌强调色为青绿色。
var TntDarkTheme = Theme{
	Text: ThemeText{
		Primary:   "#e7e9eb",
		Secondary: "#8b949e",
		Subtle:    "#586069",
		Inverse:   "#161b22",
	},
	Status: ThemeStatus{
		Success: "#2ba471",
		Error:   "#d54941",
		Warning: "#e37318",
		Running: "#2dd4bf",
		Idle:    "#8b949e",
	},
	Border: ThemeBorder{
		Default: "#30363d",
		Focus:   "#2dd4bf",
	},
	Background: ThemeBackground{
		Composer: "#252b3a",
	},
	Accent:        "#2dd4bf",
	User:          "#5eead4",
	Claude:        "#2dd4bf",
	ClaudeShimmer: "#99f6e4",
	Permission:    "#99f6e4",
	Suggestion:    "#5eead4",
	Tool: ThemeTool{
		PendingBackground:  "#1a1f2c",
		SuccessBackground:  "#12291e",
		ErrorBackground:    "#2e1518",
		CanceledBackground: "#2b2214",
		Output:             "#e7e9eb",
		Hint:               "#8b949e",
	},
	Diff: ThemeDiff{
		AddBackground:  "#133820",
		AddText:        "#48d597",
		DelBackground:  "#38191d",
		DelText:        "#f56c6c",
		ContextText:    "#c9d1d9",
		GutterText:     "#6e7681",
		HunkBackground: "#1c222b",
		HunkText:       "#2dd4bf",
	},
	Syntax: SyntaxTheme{
		Keyword:     "#99f6e4",
		String:      "#48d597",
		Comment:     "#6e7681",
		Number:      "#e3b341",
		Operator:    "#c9d1d9",
		Punctuation: "#8b949e",
		Function:    "#2dd4bf",
		Variable:    "#e7e9eb",
		Property:    "#99f6e4",
		Class:       "#e3b341",
		Constant:    "#48d597",
		Regex:       "#f56c6c",
		Default:     "#e7e9eb",
	},
	SyntaxName: "TNT Dark",
}

// TntLightTheme 是纯平色浅色主题，高可读性，品牌强调色为青绿色。
var TntLightTheme = Theme{
	Text: ThemeText{
		Primary:   "#181818",
		Secondary: "#666666",
		Subtle:    "#999999",
		Inverse:   "#ffffff",
	},
	Status: ThemeStatus{
		Success: "#2ba471",
		Error:   "#d54941",
		Warning: "#e37318",
		Running: "#0d9488",
		Idle:    "#999999",
	},
	Border: ThemeBorder{
		Default: "#dcdcdc",
		Focus:   "#0d9488",
	},
	Background: ThemeBackground{
		Composer: "#e4e4e4",
	},
	Accent:        "#0d9488",
	User:          "#0d9488",
	Claude:        "#0d9488",
	ClaudeShimmer: "#14b8a6",
	Permission:    "#0d9488",
	Suggestion:    "#0d9488",
	Tool: ThemeTool{
		PendingBackground:  "#f2f3f5",
		SuccessBackground:  "#e8f8f2",
		ErrorBackground:    "#feecee",
		CanceledBackground: "#fef3e6",
		Output:             "#181818",
		Hint:               "#666666",
	},
	Diff: ThemeDiff{
		AddBackground:  "#e8f8f2",
		AddText:        "#188050",
		DelBackground:  "#feecee",
		DelText:        "#c0352b",
		ContextText:    "#333333",
		GutterText:     "#999999",
		HunkBackground: "#f0f2f5",
		HunkText:       "#0d9488",
	},
	Syntax: SyntaxTheme{
		Keyword:     "#0d9488",
		String:      "#188050",
		Comment:     "#999999",
		Number:      "#b26818",
		Operator:    "#333333",
		Punctuation: "#666666",
		Function:    "#14b8a6",
		Variable:    "#181818",
		Property:    "#0d9488",
		Class:       "#b26818",
		Constant:    "#188050",
		Regex:       "#c0352b",
		Default:     "#181818",
	},
	SyntaxName: "TNT Light",
}

// ClaudeTheme 是 Claude Code 主题：橙色助手色、其浅色与权限/建议共享的蓝紫色；
// 工具、diff 与语法 token 沿用深色终端配色。
var ClaudeTheme = Theme{
	Text: ThemeText{
		Primary:   "rgb(255,255,255)",
		Secondary: "rgb(153,153,153)",
		Subtle:    "rgb(80,80,80)",
		Inverse:   "rgb(0,0,0)",
	},
	Status: ThemeStatus{
		Success: "rgb(78,186,101)",
		Error:   "rgb(255,107,128)",
		Warning: "rgb(153,153,153)",
		Running: "rgb(215,119,87)",
		Idle:    "rgb(153,153,153)",
	},
	Border: ThemeBorder{
		Default: "rgb(80,80,80)",
		Focus:   "rgb(177,185,249)",
	},
	Background: ThemeBackground{
		Composer: "rgb(62,62,60)",
	},
	Accent:        "rgb(215,119,87)",
	User:          "rgb(177,185,249)",
	Claude:        "rgb(215,119,87)",
	ClaudeShimmer: "rgb(245,149,117)",
	Permission:    "rgb(177,185,249)",
	Suggestion:    "rgb(177,185,249)",
	Tool:          DarkTheme.Tool,
	Diff:          DarkTheme.Diff,
	Syntax:        DarkTheme.Syntax,
	SyntaxName:    "TNT Dark",
}

// DarkColorblindTheme 是色盲友好深色变体：diff 绿/红改蓝/橙。
var DarkColorblindTheme = func() Theme {
	t := DarkTheme
	t.SyntaxName = "TNT Dark (colorblind-friendly)"
	t.Diff = ThemeDiff{
		AddBackground:  "#3d2b14",
		AddText:        "#e0a45c",
		DelBackground:  "#1c2d4a",
		DelText:        "#7aa7e8",
		ContextText:    "white",
		GutterText:     "gray",
		HunkBackground: "#1f242c",
		HunkText:       "cyan",
	}
	return t
}()

// LightColorblindTheme 是色盲友好浅色变体。
var LightColorblindTheme = func() Theme {
	t := TntLightTheme
	t.SyntaxName = "TNT Light (colorblind-friendly)"
	t.Diff = ThemeDiff{
		AddBackground:  "#f5e8d5",
		AddText:        "#a35c1a",
		DelBackground:  "#dbe7f5",
		DelText:        "#2b5c8a",
		ContextText:    "#333333",
		GutterText:     "#999999",
		HunkBackground: "#f0f2f5",
		HunkText:       "#0d9488",
	}
	return t
}()

// DarkAnsiTheme 是仅使用终端 16 色的深色变体。
var DarkAnsiTheme = func() Theme {
	t := DarkTheme
	t.SyntaxName = "TNT Dark (ANSI)"
	t.Text = ThemeText{Primary: "white", Secondary: "gray", Subtle: "blackBright", Inverse: "black"}
	t.Status = ThemeStatus{Success: "green", Error: "redBright", Warning: "yellow", Running: "cyan", Idle: "gray"}
	t.Border = ThemeBorder{Default: "blackBright", Focus: "cyanBright"}
	t.Background = ThemeBackground{Composer: "blackBright"}
	t.Accent = "cyan"
	t.User = "blue"
	t.Claude = "cyan"
	t.ClaudeShimmer = "cyanBright"
	t.Permission = "blue"
	t.Suggestion = "cyan"
	t.Tool = ThemeTool{
		PendingBackground:  "blackBright",
		SuccessBackground:  "green",
		ErrorBackground:    "red",
		CanceledBackground: "yellow",
		Output:             "white",
		Hint:               "gray",
	}
	t.Diff = ThemeDiff{
		AddBackground:  "green",
		AddText:        "black",
		DelBackground:  "red",
		DelText:        "black",
		ContextText:    "white",
		GutterText:     "gray",
		HunkBackground: "magenta",
		HunkText:       "black",
	}
	t.Syntax = SyntaxTheme{
		Keyword:     "magenta",
		String:      "green",
		Comment:     "gray",
		Number:      "cyan",
		Operator:    "white",
		Punctuation: "white",
		Function:    "yellow",
		Variable:    "white",
		Property:    "blue",
		Class:       "yellow",
		Constant:    "cyan",
		Regex:       "red",
		Default:     "white",
	}
	return t
}()

// LightAnsiTheme 是仅使用终端 16 色的浅色变体。
var LightAnsiTheme = func() Theme {
	t := LightColorblindTheme
	t.SyntaxName = "TNT Light (ANSI)"
	t.Text = ThemeText{Primary: "black", Secondary: "blackBright", Subtle: "blackBright", Inverse: "white"}
	t.Status = ThemeStatus{Success: "green", Error: "red", Warning: "yellow", Running: "blue", Idle: "blackBright"}
	t.Border = ThemeBorder{Default: "blackBright", Focus: "blue"}
	t.Accent = "blue"
	t.User = "blue"
	t.Claude = "blue"
	t.ClaudeShimmer = "magenta"
	t.Permission = "blue"
	t.Suggestion = "blue"
	t.Diff = ThemeDiff{
		AddBackground:  "green",
		AddText:        "black",
		DelBackground:  "red",
		DelText:        "black",
		ContextText:    "black",
		GutterText:     "blackBright",
		HunkBackground: "magenta",
		HunkText:       "black",
	}
	t.Syntax = SyntaxTheme{
		Keyword:     "magenta",
		String:      "green",
		Comment:     "blackBright",
		Number:      "yellow",
		Operator:    "black",
		Punctuation: "black",
		Function:    "blue",
		Variable:    "black",
		Property:    "blue",
		Class:       "yellow",
		Constant:    "green",
		Regex:       "red",
		Default:     "black",
	}
	return t
}()
