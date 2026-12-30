// LaTeX 标记、上下标与命令分类表（纯数据）。
//
// Marks, scripts and command classifications.
//
// Accents and negations are applied character by character, scripts are mapped
// onto Unicode super- and subscripts where Unicode has them, and the command
// sets are the ones a renderer can drop or unwrap without losing information.
//
// 来源：extensions/cli/src/ui/latexMarks.ts
package ui

// NegatedSymbols 对应 TS 的 NEGATED_SYMBOLS。
var NegatedSymbols = map[string]string{
	"<":      "\u226e",
	">":      "\u226f",
	"=":      "\u2260",
	"\u2208": "\u2209",
	"\u220b": "\u220c",
	"\u2223": "\u2224",
	"\u2225": "\u2226",
	"\u223c": "\u2241",
	"\u2243": "\u2244",
	"\u2245": "\u2247",
	"\u2248": "\u2249",
	"\u2261": "\u2262",
	"\u2264": "\u2270",
	"\u2265": "\u2271",
	"\u227a": "\u2280",
	"\u227b": "\u2281",
	"\u2282": "\u2284",
	"\u2283": "\u2285",
	"\u2286": "\u2288",
	"\u2287": "\u2289",
	"\u22a2": "\u22ac",
	"\u22a8": "\u22ad",
	"\u2194": "\u21ae",
	"\u2190": "\u219a",
	"\u2192": "\u219b",
	"\u21d2": "\u21cf",
	"\u21d0": "\u21cd",
	"\u21d4": "\u21ce",
	"\u227c": "\u22e0",
	"\u227d": "\u22e1",
}

// Blackboard 对应 TS 的 BLACKBOARD。
var Blackboard = map[string]string{
	"C": "\u2102",
	"H": "\u210d",
	"N": "\u2115",
	"P": "\u2119",
	"Q": "\u211a",
	"R": "\u211d",
	"Z": "\u2124",
}

// Superscripts 对应 TS 的 SUPERSCRIPTS。
var Superscripts = map[string]string{
	"0": "\u2070",
	"1": "\u00b9",
	"2": "\u00b2",
	"3": "\u00b3",
	"4": "\u2074",
	"5": "\u2075",
	"6": "\u2076",
	"7": "\u2077",
	"8": "\u2078",
	"9": "\u2079",
	"+": "\u207a",
	"-": "\u207b",
	"=": "\u207c",
	"(": "\u207d",
	")": "\u207e",
	"a": "\u1d43",
	"b": "\u1d47",
	"c": "\u1d9c",
	"d": "\u1d48",
	"e": "\u1d49",
	"f": "\u1da0",
	"g": "\u1d4d",
	"h": "\u02b0",
	"i": "\u2071",
	"j": "\u02b2",
	"k": "\u1d4f",
	"l": "\u02e1",
	"m": "\u1d50",
	"n": "\u207f",
	"o": "\u1d52",
	"p": "\u1d56",
	"r": "\u02b3",
	"s": "\u02e2",
	"t": "\u1d57",
	"u": "\u1d58",
	"v": "\u1d5b",
	"w": "\u02b7",
	"x": "\u02e3",
	"y": "\u02b8",
	"z": "\u1dbb",
}

// Subscripts 对应 TS 的 SUBSCRIPTS。
var Subscripts = map[string]string{
	"0": "\u2080",
	"1": "\u2081",
	"2": "\u2082",
	"3": "\u2083",
	"4": "\u2084",
	"5": "\u2085",
	"6": "\u2086",
	"7": "\u2087",
	"8": "\u2088",
	"9": "\u2089",
	"+": "\u208a",
	"-": "\u208b",
	"=": "\u208c",
	"(": "\u208d",
	")": "\u208e",
	"a": "\u2090",
	"e": "\u2091",
	"h": "\u2095",
	"i": "\u1d62",
	"j": "\u2c7c",
	"k": "\u2096",
	"l": "\u2097",
	"m": "\u2098",
	"n": "\u2099",
	"o": "\u2092",
	"p": "\u209a",
	"r": "\u1d63",
	"s": "\u209b",
	"t": "\u209c",
	"u": "\u1d64",
	"v": "\u1d65",
	"x": "\u2093",
}

// SpacingCommands 对应 TS 的 SPACING_COMMANDS。
var SpacingCommands = map[string]struct{}{
	",":          {},
	":":          {},
	";":          {},
	" ":          {},
	">":          {},
	"enspace":    {},
	"enskip":     {},
	"medspace":   {},
	"quad":       {},
	"qquad":      {},
	"thickspace": {},
	"thinspace":  {},
}

// NegativeSpacingCommands 对应 TS 的 NEGATIVE_SPACING_COMMANDS。
var NegativeSpacingCommands = map[string]struct{}{
	"!":             {},
	"negmedspace":   {},
	"negthickspace": {},
	"negthinspace":  {},
}

// FontSwitchCommands 对应 TS 的 FONT_SWITCH_COMMANDS。
var FontSwitchCommands = map[string]struct{}{
	"bf":  {},
	"cal": {},
	"it":  {},
	"rm":  {},
	"sf":  {},
	"sl":  {},
	"tt":  {},
}

// IgnoredCommands 对应 TS 的 IGNORED_COMMANDS。
var IgnoredCommands = map[string]struct{}{
	"displaystyle":      {},
	"limits":            {},
	"nolimits":          {},
	"scriptstyle":       {},
	"scriptscriptstyle": {},
	"textstyle":         {},
}

// SizeCommands 对应 TS 的 SIZE_COMMANDS。
var SizeCommands = map[string]struct{}{
	"big":   {},
	"Big":   {},
	"bigg":  {},
	"Bigg":  {},
	"bigl":  {},
	"Bigl":  {},
	"biggl": {},
	"Biggl": {},
	"bigr":  {},
	"Bigr":  {},
	"biggr": {},
	"Biggr": {},
}

// PlainWrappers 对应 TS 的 PLAIN_WRAPPERS。
var PlainWrappers = map[string]struct{}{
	"bm":         {},
	"boldsymbol": {},
	"emph":       {},
	"mathcal":    {},
	"mathbf":     {},
	"mathfrak":   {},
	"mathit":     {},
	"mathrm":     {},
	"mathnormal": {},
	"mathscr":    {},
	"mathsf":     {},
	"mathtt":     {},
	"mathup":     {},
	"mbox":       {},
	"overbrace":  {},
	"pmb":        {},
	"smash":      {},
	"substack":   {},
	"text":       {},
	"textbf":     {},
	"textit":     {},
	"textmd":     {},
	"textnormal": {},
	"textrm":     {},
	"textsc":     {},
	"textsf":     {},
	"textsl":     {},
	"texttt":     {},
	"textup":     {},
	"underbrace": {},
}

// Accents 对应 TS 的 ACCENTS。
var Accents = map[string]string{
	"acute":              "\u0301",
	"bar":                "\u0305",
	"breve":              "\u0306",
	"check":              "\u030c",
	"ddot":               "\u0308",
	"dot":                "\u0307",
	"grave":              "\u0300",
	"hat":                "\u0302",
	"mathring":           "\u030a",
	"overleftarrow":      "\u20d6",
	"overleftrightarrow": "\u20e1",
	"overline":           "\u0305",
	"overrightarrow":     "\u20d7",
	"tilde":              "\u0303",
	"underline":          "\u0332",
	"vec":                "\u20d7",
	"widehat":            "\u0302",
	"widetilde":          "\u0303",
}
