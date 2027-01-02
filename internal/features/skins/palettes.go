package skins

import (
	"strings"
)

// ---------- 1. 统一定义 15 套主题库（7 套 OHLAO Craft 旗舰 + 8 套开源社区经典） ----------

type craftSkinANSI struct {
	Black         string   `json:"black"`
	Red           string   `json:"red"`
	Green         string   `json:"green"`
	Yellow        string   `json:"yellow"`
	Blue          string   `json:"blue"`
	Magenta       string   `json:"magenta"`
	Cyan          string   `json:"cyan"`
	White         string   `json:"white"`
	BrightBlack   string   `json:"brightBlack"`
	BrightRed     string   `json:"brightRed"`
	BrightGreen   string   `json:"brightGreen"`
	BrightYellow  string   `json:"brightYellow"`
	BrightBlue    string   `json:"brightBlue"`
	BrightMagenta string   `json:"brightMagenta"`
	BrightCyan    string   `json:"brightCyan"`
	BrightWhite   string   `json:"brightWhite"`
	Palette       []string `json:"palette"`
}

type craftSkinSyntax struct {
	Comment     string `json:"comment"`
	Keyword     string `json:"keyword"`
	String      string `json:"string"`
	Number      string `json:"number"`
	Function    string `json:"function"`
	Type        string `json:"type"`
	Variable    string `json:"variable"`
	Constant    string `json:"constant"`
	Operator    string `json:"operator"`
	Punctuation string `json:"punctuation"`
	Tag         string `json:"tag"`
	Property    string `json:"property"`
	DiffAdded   string `json:"diffAdded"`
	DiffRemoved string `json:"diffRemoved"`
}

type CraftSkinPack struct {
	ID               string          `json:"id"`
	Category         string          `json:"category"` // "craft" | "opensource"
	Name             string          `json:"name"`
	Subtitle         string          `json:"subtitle"`
	Desc             string          `json:"desc"`
	Author           string          `json:"author,omitempty"`
	Mode             string          `json:"mode"` // "light" | "dark"
	AGPreset         string          `json:"agPreset"`
	Swatches         []string        `json:"swatches"`
	Background       string          `json:"background"`
	Surface          string          `json:"surface"`
	Card             string          `json:"card"`
	Foreground       string          `json:"foreground"`
	Muted            string          `json:"muted"`
	Accent           string          `json:"accent"`
	AccentForeground string          `json:"accentForeground"`
	Secondary        string          `json:"secondary"`
	Border           string          `json:"border"`
	SelectionBg      string          `json:"selectionBg"`
	Success          string          `json:"success"`
	Warning          string          `json:"warning"`
	Error            string          `json:"error"`
	ANSI             craftSkinANSI   `json:"ansi"`
	Syntax           craftSkinSyntax `json:"syntax"`
}

func makeSkinANSI(c [16]string) craftSkinANSI {
	pal := make([]string, 16)
	copy(pal, c[:])
	return craftSkinANSI{
		Black: c[0], Red: c[1], Green: c[2], Yellow: c[3],
		Blue: c[4], Magenta: c[5], Cyan: c[6], White: c[7],
		BrightBlack: c[8], BrightRed: c[9], BrightGreen: c[10], BrightYellow: c[11],
		BrightBlue: c[12], BrightMagenta: c[13], BrightCyan: c[14], BrightWhite: c[15],
		Palette: pal,
	}
}

var CraftSkinPacks = []CraftSkinPack{
	// ==================== A. OHLAO Craft 原创旗舰系列 (7 套) ====================
	{
		ID:               "muse",
		Category:         "craft",
		Name:             "栖白工作室",
		Subtitle:         "纯净瓷白极简浅色",
		Desc:             "Nisoo 同源净白 · 发丝灰描边与墨黑主色",
		Author:           "OHLAO Craft",
		Mode:             "light",
		AGPreset:         "craft-material-light",
		Swatches:         []string{"#FFFFFF", "#FAFAFA", "#18181B", "#E4E4E7"},
		Background:       "#FFFFFF",
		Surface:          "#FAFAFA",
		Card:             "#FFFFFF",
		Foreground:       "#18181B",
		Muted:            "#71717A",
		Accent:           "#18181B",
		AccentForeground: "#FFFFFF",
		Secondary:        "#2563EB",
		Border:           "#E4E4E7",
		SelectionBg:      "#E4E4E7",
		Success:          "#15803D",
		Warning:          "#B45309",
		Error:            "#DC2626",
		ANSI: makeSkinANSI([16]string{
			"#18181B", "#DC2626", "#15803D", "#B45309",
			"#2563EB", "#7C3AED", "#0F766E", "#F4F4F5",
			"#71717A", "#EF4444", "#16A34A", "#D97706",
			"#3B82F6", "#8B5CF6", "#0D9488", "#FFFFFF",
		}),
		Syntax: craftSkinSyntax{
			Comment: "#71717A", Keyword: "#1D4ED8", String: "#15803D", Number: "#B45309",
			Function: "#18181B", Type: "#6D28D9", Variable: "#9A3412", Constant: "#4338CA",
			Operator: "#52525B", Punctuation: "#52525B", Tag: "#0F766E", Property: "#0369A1",
			DiffAdded: "#15803D", DiffRemoved: "#DC2626",
		},
	},
	{
		ID:               "carbon-element",
		Category:         "craft",
		Name:             "石墨光谱",
		Subtitle:         "低眩光石墨蓝金暗色",
		Desc:             "柔石墨底色 · 低眩光深色与暖金微光点缀",
		Author:           "OHLAO Craft",
		Mode:             "dark",
		AGPreset:         "craft-geist-dark",
		Swatches:         []string{"#1B1C20", "#17181C", "#7EB0FC", "#E2C07D"},
		Background:       "#1B1C20",
		Surface:          "#17181C",
		Card:             "#212329",
		Foreground:       "#D4D7DF",
		Muted:            "#8B90A0",
		Accent:           "#7EB0FC",
		AccentForeground: "#0E111B",
		Secondary:        "#E2C07D",
		Border:           "#2D3039",
		SelectionBg:      "#2A3550",
		Success:          "#53B986",
		Warning:          "#E2C07D",
		Error:            "#DE6E6A",
		ANSI: makeSkinANSI([16]string{
			"#17181C", "#DE6E6A", "#53B986", "#E2C07D",
			"#7EB0FC", "#A78BFA", "#56C2D6", "#D4D7DF",
			"#636878", "#F08C88", "#6FD0A0", "#F0D398",
			"#93BEFF", "#C4B5FD", "#7DD3FC", "#F4F6FA",
		}),
		Syntax: craftSkinSyntax{
			Comment: "#7D8496", Keyword: "#89A8FF", String: "#7AD4A6", Number: "#E2C07D",
			Function: "#74B4FF", Type: "#C4B5FD", Variable: "#D4D7DF", Constant: "#F0C987",
			Operator: "#9AA2B5", Punctuation: "#9AA2B5", Tag: "#67C3E0", Property: "#A3C2FF",
			DiffAdded: "#53B986", DiffRemoved: "#DE6E6A",
		},
	},
	{
		ID:               "liquid",
		Category:         "craft",
		Name:             "液态玻璃",
		Subtitle:         "清透冰蓝浅色",
		Desc:             "清透冰蓝 · 浅色毛玻璃",
		Author:           "OHLAO Craft",
		Mode:             "light",
		AGPreset:         "craft-glass-light",
		Swatches:         []string{"#F8FBFF", "#E6EEFB", "#007AFF", "#0066D6"},
		Background:       "#F8FBFF",
		Surface:          "#E6EEFB",
		Card:             "#FFFFFF",
		Foreground:       "#1D1D1F",
		Muted:            "#6E7B8F",
		Accent:           "#007AFF",
		AccentForeground: "#FFFFFF",
		Secondary:        "#0066D6",
		Border:           "#D6DEEB",
		SelectionBg:      "#D6E6FD",
		Success:          "#176D43",
		Warning:          "#9A6008",
		Error:            "#C5293A",
		ANSI: makeSkinANSI([16]string{
			"#1D1D1F", "#C5293A", "#176D43", "#9A6008",
			"#0066D6", "#6D4BC3", "#0F766E", "#E6EEFB",
			"#6E7B8F", "#DC2626", "#15803D", "#B45309",
			"#007AFF", "#7E22CE", "#0D9488", "#FFFFFF",
		}),
		Syntax: craftSkinSyntax{
			Comment: "#6E7B8F", Keyword: "#0055C4", String: "#157347", Number: "#B45309",
			Function: "#1D4ED8", Type: "#7E22CE", Variable: "#9A3412", Constant: "#6D4BC3",
			Operator: "#475569", Punctuation: "#546175", Tag: "#0066D6", Property: "#0F766E",
			DiffAdded: "#176D43", DiffRemoved: "#C5293A",
		},
	},
	{
		ID:               "bento",
		Category:         "craft",
		Name:             "便当柔影",
		Subtitle:         "暖米靛紫浅色",
		Desc:             "暖米靛紫 · 现代几何层次",
		Author:           "OHLAO Craft",
		Mode:             "light",
		AGPreset:         "craft-bento-light",
		Swatches:         []string{"#FAF7F2", "#F3EEE6", "#4F46E5", "#7C3AED"},
		Background:       "#FAF7F2",
		Surface:          "#F3EEE6",
		Card:             "#FFFFFF",
		Foreground:       "#1C1917",
		Muted:            "#78716C",
		Accent:           "#4F46E5",
		AccentForeground: "#FFFFFF",
		Secondary:        "#4338CA",
		Border:           "#E5DFD5",
		SelectionBg:      "#E7E4FF",
		Success:          "#15803D",
		Warning:          "#A16207",
		Error:            "#BE123C",
		ANSI: makeSkinANSI([16]string{
			"#1C1917", "#BE123C", "#15803D", "#A16207",
			"#4F46E5", "#7C3AED", "#0F766E", "#F3EEE6",
			"#78716C", "#E11D48", "#16A34A", "#CA8A04",
			"#6366F1", "#9333EA", "#14B8A6", "#FFFFFF",
		}),
		Syntax: craftSkinSyntax{
			Comment: "#78716C", Keyword: "#4338CA", String: "#15803D", Number: "#B45309",
			Function: "#4F46E5", Type: "#7E22CE", Variable: "#C2410C", Constant: "#7C3AED",
			Operator: "#57534E", Punctuation: "#57534E", Tag: "#4F46E5", Property: "#6D28D9",
			DiffAdded: "#15803D", DiffRemoved: "#BE123C",
		},
	},
	{
		ID:               "tonal",
		Category:         "craft",
		Name:             "彩阶 M3",
		Subtitle:         "现代蓝阶浅色",
		Desc:             "现代蓝阶 · Material M3",
		Author:           "OHLAO Craft",
		Mode:             "light",
		AGPreset:         "craft-material-light",
		Swatches:         []string{"#F0F4F9", "#E8EEF6", "#0B57D0", "#1A73E8"},
		Background:       "#F0F4F9",
		Surface:          "#E8EEF6",
		Card:             "#FFFFFF",
		Foreground:       "#1F1F1F",
		Muted:            "#5F6368",
		Accent:           "#0B57D0",
		AccentForeground: "#FFFFFF",
		Secondary:        "#1A73E8",
		Border:           "#C4C7C5",
		SelectionBg:      "#D3E3FD",
		Success:          "#146C2E",
		Warning:          "#9A6700",
		Error:            "#B3261E",
		ANSI: makeSkinANSI([16]string{
			"#1F1F1F", "#B3261E", "#146C2E", "#9A6700",
			"#0B57D0", "#6750A4", "#006A6A", "#E8EEF6",
			"#6D747A", "#DC362E", "#198639", "#B06000",
			"#1A73E8", "#7F67BE", "#00897B", "#FFFFFF",
		}),
		Syntax: craftSkinSyntax{
			Comment: "#6D747A", Keyword: "#0B57D0", String: "#146C2E", Number: "#9A5B00",
			Function: "#1A73E8", Type: "#6750A4", Variable: "#984061", Constant: "#6750A4",
			Operator: "#444746", Punctuation: "#545B62", Tag: "#0B57D0", Property: "#006A6A",
			DiffAdded: "#146C2E", DiffRemoved: "#B3261E",
		},
	},
	{
		ID:               "frost-gold",
		Category:         "craft",
		Name:             "霜降黑金",
		Subtitle:         "奢华暖金深色",
		Desc:             "奢华暖金 · 曜黑微光深色",
		Author:           "OHLAO Craft",
		Mode:             "dark",
		AGPreset:         "craft-black-gold",
		Swatches:         []string{"#0B0A08", "#191611", "#E2BE68", "#DCC080"},
		Background:       "#0B0A08",
		Surface:          "#12100C",
		Card:             "#191611",
		Foreground:       "#F3F0E7",
		Muted:            "#8C826F",
		Accent:           "#E2BE68",
		AccentForeground: "#1A1408",
		Secondary:        "#DCC080",
		Border:           "#3C3324",
		SelectionBg:      "#352C1D",
		Success:          "#8CD6A8",
		Warning:          "#F2C66D",
		Error:            "#E87A70",
		ANSI: makeSkinANSI([16]string{
			"#12100C", "#E87A70", "#8CD6A8", "#E2BE68",
			"#7AA8D6", "#D9B8FF", "#7EC8C3", "#DCD5C7",
			"#8C826F", "#F2948B", "#A7E4BE", "#F2C66D",
			"#98C1EA", "#E6CEFF", "#9ADAD5", "#F3F0E7",
		}),
		Syntax: craftSkinSyntax{
			Comment: "#8C826F", Keyword: "#E5C16C", String: "#9FD5B3", Number: "#E9B96E",
			Function: "#F0CE7E", Type: "#E3A76F", Variable: "#F4D693", Constant: "#F0CF82",
			Operator: "#C8BCA5", Punctuation: "#ACA28E", Tag: "#E2BE68", Property: "#D9B8FF",
			DiffAdded: "#8CD6A8", DiffRemoved: "#E87A70",
		},
	},
	{
		ID:               "obsidian",
		Category:         "craft",
		Name:             "曜石极光",
		Subtitle:         "霓虹紫青纯黑深色",
		Desc:             "霓虹紫青 · 纯黑极光深色",
		Author:           "OHLAO Craft",
		Mode:             "dark",
		AGPreset:         "craft-obsidian-dark",
		Swatches:         []string{"#000000", "#090B10", "#A78BFA", "#38BDF8"},
		Background:       "#000000",
		Surface:          "#07090E",
		Card:             "#090B10",
		Foreground:       "#F8FAFC",
		Muted:            "#64748B",
		Accent:           "#A78BFA",
		AccentForeground: "#0B0618",
		Secondary:        "#38BDF8",
		Border:           "#21293D",
		SelectionBg:      "#1E1638",
		Success:          "#6EE7B7",
		Warning:          "#FCD34D",
		Error:            "#FDA4AF",
		ANSI: makeSkinANSI([16]string{
			"#090B10", "#FDA4AF", "#6EE7B7", "#FCD34D",
			"#38BDF8", "#A78BFA", "#67E8F9", "#CBD5E1",
			"#64748B", "#FB7185", "#34D399", "#FBBF24",
			"#60A5FA", "#C4B5FD", "#22D3EE", "#F8FAFC",
		}),
		Syntax: craftSkinSyntax{
			Comment: "#64748B", Keyword: "#C084FC", String: "#6EE7B7", Number: "#FCD34D",
			Function: "#38BDF8", Type: "#F472B6", Variable: "#FDBA74", Constant: "#DDD6FE",
			Operator: "#94A3B8", Punctuation: "#94A3B8", Tag: "#67E8F9", Property: "#C4B5FD",
			DiffAdded: "#6EE7B7", DiffRemoved: "#FDA4AF",
		},
	},

	// ==================== B. 全球开源社区经典系列 (8 套) ====================
	{
		ID:               "catppuccin-mocha",
		Category:         "opensource",
		Name:             "Catppuccin Mocha",
		Subtitle:         "丝滑摩卡粉紫暗夜",
		Desc:             "丝滑摩卡 · 低眩光粉紫暗色",
		Author:           "Catppuccin Org (MIT)",
		Mode:             "dark",
		AGPreset:         "craft-obsidian-dark",
		Swatches:         []string{"#1E1E2E", "#313244", "#CBA6F7", "#89B4FA"},
		Background:       "#1E1E2E",
		Surface:          "#181825",
		Card:             "#313244",
		Foreground:       "#CDD6F4",
		Muted:            "#6C7086",
		Accent:           "#CBA6F7",
		AccentForeground: "#11111B",
		Secondary:        "#89B4FA",
		Border:           "#45475A",
		SelectionBg:      "#45475A",
		Success:          "#A6E3A1",
		Warning:          "#F9E2AF",
		Error:            "#F38BA8",
		ANSI: makeSkinANSI([16]string{
			"#45475A", "#F38BA8", "#A6E3A1", "#F9E2AF",
			"#89B4FA", "#F5C2E7", "#94E2D5", "#BAC2DE",
			"#585B70", "#F38BA8", "#A6E3A1", "#F9E2AF",
			"#89B4FA", "#CBA6F7", "#94E2D5", "#A6ADC8",
		}),
		Syntax: craftSkinSyntax{
			Comment: "#6C7086", Keyword: "#CBA6F7", String: "#A6E3A1", Number: "#FAB387",
			Function: "#89B4FA", Type: "#F9E2AF", Variable: "#F5E0DC", Constant: "#FAB387",
			Operator: "#89DCEB", Punctuation: "#9399B2", Tag: "#89B4FA", Property: "#B4BEFE",
			DiffAdded: "#A6E3A1", DiffRemoved: "#F38BA8",
		},
	},
	{
		ID:               "catppuccin-latte",
		Category:         "opensource",
		Name:             "Catppuccin Latte",
		Subtitle:         "奶霜拿铁柔和浅色",
		Desc:             "奶霜拿铁 · 开源柔和护眼浅色",
		Author:           "Catppuccin Org (MIT)",
		Mode:             "light",
		AGPreset:         "craft-bento-light",
		Swatches:         []string{"#EFF1F5", "#E6E9EF", "#8839EF", "#1E66F5"},
		Background:       "#EFF1F5",
		Surface:          "#E6E9EF",
		Card:             "#FFFFFF",
		Foreground:       "#4C4F69",
		Muted:            "#8C8FA1",
		Accent:           "#8839EF",
		AccentForeground: "#FFFFFF",
		Secondary:        "#1E66F5",
		Border:           "#CCD0DA",
		SelectionBg:      "#DCE0E8",
		Success:          "#40A02B",
		Warning:          "#DF8E1D",
		Error:            "#D20F39",
		ANSI: makeSkinANSI([16]string{
			"#5C5F77", "#D20F39", "#40A02B", "#DF8E1D",
			"#1E66F5", "#EA76CB", "#179299", "#ACB0BE",
			"#6C6F85", "#D20F39", "#40A02B", "#DF8E1D",
			"#1E66F5", "#8839EF", "#179299", "#BCC0CC",
		}),
		Syntax: craftSkinSyntax{
			Comment: "#8C8FA1", Keyword: "#8839EF", String: "#40A02B", Number: "#FE640B",
			Function: "#1E66F5", Type: "#DF8E1D", Variable: "#DC8A78", Constant: "#FE640B",
			Operator: "#04A5E5", Punctuation: "#7C7F93", Tag: "#1E66F5", Property: "#7287FD",
			DiffAdded: "#40A02B", DiffRemoved: "#D20F39",
		},
	},
	{
		ID:               "tokyo-night",
		Category:         "opensource",
		Name:             "Tokyo Night",
		Subtitle:         "东京霓虹靛蓝暗夜",
		Desc:             "东京暗夜 · 极客靛蓝清冷高光",
		Author:           "enkia / Folke (MIT)",
		Mode:             "dark",
		AGPreset:         "craft-obsidian-dark",
		Swatches:         []string{"#1A1B26", "#24283B", "#7AA2F7", "#BB9AF7"},
		Background:       "#1A1B26",
		Surface:          "#16161E",
		Card:             "#24283B",
		Foreground:       "#C0CAF5",
		Muted:            "#565F89",
		Accent:           "#7AA2F7",
		AccentForeground: "#15161E",
		Secondary:        "#BB9AF7",
		Border:           "#292E42",
		SelectionBg:      "#283457",
		Success:          "#9ECE6A",
		Warning:          "#E0AF68",
		Error:            "#F7768E",
		ANSI: makeSkinANSI([16]string{
			"#15161E", "#F7768E", "#9ECE6A", "#E0AF68",
			"#7AA2F7", "#BB9AF7", "#7DCFFF", "#A9B1D6",
			"#414868", "#F7768E", "#9ECE6A", "#E0AF68",
			"#7AA2F7", "#BB9AF7", "#7DCFFF", "#C0CAF5",
		}),
		Syntax: craftSkinSyntax{
			Comment: "#565F89", Keyword: "#BB9AF7", String: "#9ECE6A", Number: "#FF9E64",
			Function: "#7AA2F7", Type: "#2AC3DE", Variable: "#C0CAF5", Constant: "#FF9E64",
			Operator: "#89DDFF", Punctuation: "#9AA5CE", Tag: "#F7768E", Property: "#73DACA",
			DiffAdded: "#9ECE6A", DiffRemoved: "#F7768E",
		},
	},
	{
		ID:               "dracula",
		Category:         "opensource",
		Name:             "Dracula",
		Subtitle:         "经典紫魅霓虹高对比",
		Desc:             "紫魅暗夜 · 全球高辨识度经典",
		Author:           "Zeno Rocha (MIT)",
		Mode:             "dark",
		AGPreset:         "craft-obsidian-dark",
		Swatches:         []string{"#282A36", "#343746", "#BD93F9", "#FF79C6"},
		Background:       "#282A36",
		Surface:          "#21222C",
		Card:             "#343746",
		Foreground:       "#F8F8F2",
		Muted:            "#6272A4",
		Accent:           "#BD93F9",
		AccentForeground: "#191A21",
		Secondary:        "#FF79C6",
		Border:           "#44475A",
		SelectionBg:      "#44475A",
		Success:          "#50FA7B",
		Warning:          "#F1FA8C",
		Error:            "#FF5555",
		ANSI: makeSkinANSI([16]string{
			"#21222C", "#FF5555", "#50FA7B", "#F1FA8C",
			"#BD93F9", "#FF79C6", "#8BE9FD", "#F8F8F2",
			"#6272A4", "#FF6E6E", "#69FF94", "#FFFFA5",
			"#D6ACFF", "#FF92DF", "#A4FFFF", "#FFFFFF",
		}),
		Syntax: craftSkinSyntax{
			Comment: "#6272A4", Keyword: "#FF79C6", String: "#F1FA8C", Number: "#BD93F9",
			Function: "#50FA7B", Type: "#8BE9FD", Variable: "#F8F8F2", Constant: "#BD93F9",
			Operator: "#FF79C6", Punctuation: "#F8F8F2", Tag: "#FF79C6", Property: "#8BE9FD",
			DiffAdded: "#50FA7B", DiffRemoved: "#FF5555",
		},
	},
	{
		ID:               "gruvbox-dark",
		Category:         "opensource",
		Name:             "Gruvbox Dark",
		Subtitle:         "复古暖棕胶片护眼",
		Desc:             "复古胶片 · 暖棕琥珀零蓝光",
		Author:           "morhetz (MIT)",
		Mode:             "dark",
		AGPreset:         "craft-black-gold",
		Swatches:         []string{"#282828", "#3C3836", "#FABD2F", "#83A598"},
		Background:       "#282828",
		Surface:          "#1D2021",
		Card:             "#3C3836",
		Foreground:       "#EBDBB2",
		Muted:            "#928374",
		Accent:           "#FABD2F",
		AccentForeground: "#1D2021",
		Secondary:        "#83A598",
		Border:           "#504945",
		SelectionBg:      "#504945",
		Success:          "#B8BB26",
		Warning:          "#FE8019",
		Error:            "#FB4934",
		ANSI: makeSkinANSI([16]string{
			"#282828", "#CC241D", "#98971A", "#D79921",
			"#458588", "#B16286", "#689D6A", "#A89984",
			"#928374", "#FB4934", "#B8BB26", "#FABD2F",
			"#83A598", "#D3869B", "#8EC07C", "#EBDBB2",
		}),
		Syntax: craftSkinSyntax{
			Comment: "#928374", Keyword: "#FB4934", String: "#B8BB26", Number: "#D3869B",
			Function: "#FABD2F", Type: "#8EC07C", Variable: "#83A598", Constant: "#D3869B",
			Operator: "#FE8019", Punctuation: "#A89984", Tag: "#8EC07C", Property: "#83A598",
			DiffAdded: "#B8BB26", DiffRemoved: "#FB4934",
		},
	},
	{
		ID:               "nord",
		Category:         "opensource",
		Name:             "Nord",
		Subtitle:         "北欧极地冰川蓝灰",
		Desc:             "极地冰川 · 克制冷静北欧暗色",
		Author:           "Arctic Ice Studio (MIT)",
		Mode:             "dark",
		AGPreset:         "craft-obsidian-dark",
		Swatches:         []string{"#2E3440", "#3B4252", "#88C0D0", "#81A1C1"},
		Background:       "#2E3440",
		Surface:          "#242933",
		Card:             "#3B4252",
		Foreground:       "#ECEFF4",
		Muted:            "#7B88A1",
		Accent:           "#88C0D0",
		AccentForeground: "#2E3440",
		Secondary:        "#81A1C1",
		Border:           "#4C566A",
		SelectionBg:      "#434C5E",
		Success:          "#A3BE8C",
		Warning:          "#EBCB8B",
		Error:            "#BF616A",
		ANSI: makeSkinANSI([16]string{
			"#3B4252", "#BF616A", "#A3BE8C", "#EBCB8B",
			"#81A1C1", "#B48EAD", "#88C0D0", "#E5E9F0",
			"#4C566A", "#BF616A", "#A3BE8C", "#EBCB8B",
			"#81A1C1", "#B48EAD", "#8FBCBB", "#ECEFF4",
		}),
		Syntax: craftSkinSyntax{
			Comment: "#616E88", Keyword: "#81A1C1", String: "#A3BE8C", Number: "#B48EAD",
			Function: "#88C0D0", Type: "#8FBCBB", Variable: "#D8DEE9", Constant: "#B48EAD",
			Operator: "#81A1C1", Punctuation: "#ECEFF4", Tag: "#81A1C1", Property: "#88C0D0",
			DiffAdded: "#A3BE8C", DiffRemoved: "#BF616A",
		},
	},
	{
		ID:               "rose-pine",
		Category:         "opensource",
		Name:             "Rosé Pine",
		Subtitle:         "松烟玫瑰静谧暗色",
		Desc:             "松烟玫瑰 · 低饱和度文艺暗夜",
		Author:           "Rosé Pine (MIT)",
		Mode:             "dark",
		AGPreset:         "craft-obsidian-dark",
		Swatches:         []string{"#191724", "#26233A", "#EBBCBA", "#C4A7E7"},
		Background:       "#191724",
		Surface:          "#1F1D2E",
		Card:             "#26233A",
		Foreground:       "#E0DEF4",
		Muted:            "#6E6A86",
		Accent:           "#EBBCBA",
		AccentForeground: "#191724",
		Secondary:        "#C4A7E7",
		Border:           "#403D52",
		SelectionBg:      "#403D52",
		Success:          "#9CCFD8",
		Warning:          "#F6C177",
		Error:            "#EB6F92",
		ANSI: makeSkinANSI([16]string{
			"#26233A", "#EB6F92", "#31748F", "#F6C177",
			"#9CCFD8", "#C4A7E7", "#EBBCBA", "#E0DEF4",
			"#6E6A86", "#EB6F92", "#31748F", "#F6C177",
			"#9CCFD8", "#C4A7E7", "#EBBCBA", "#E0DEF4",
		}),
		Syntax: craftSkinSyntax{
			Comment: "#6E6A86", Keyword: "#31748F", String: "#F6C177", Number: "#EBBCBA",
			Function: "#EBBCBA", Type: "#9CCFD8", Variable: "#E0DEF4", Constant: "#C4A7E7",
			Operator: "#908CAA", Punctuation: "#908CAA", Tag: "#9CCFD8", Property: "#C4A7E7",
			DiffAdded: "#9CCFD8", DiffRemoved: "#EB6F92",
		},
	},
	{
		ID:               "kanagawa",
		Category:         "opensource",
		Name:             "Kanagawa",
		Subtitle:         "浮世绘墨浪和风暗夜",
		Desc:             "神奈川冲浪 · 浮世绘墨色和风",
		Author:           "rebelot (MIT)",
		Mode:             "dark",
		AGPreset:         "craft-black-gold",
		Swatches:         []string{"#1F1F28", "#2A2A37", "#7E9CD8", "#957FB8"},
		Background:       "#1F1F28",
		Surface:          "#16161D",
		Card:             "#2A2A37",
		Foreground:       "#DCD7BA",
		Muted:            "#727169",
		Accent:           "#7E9CD8",
		AccentForeground: "#16161D",
		Secondary:        "#957FB8",
		Border:           "#363646",
		SelectionBg:      "#2D4F67",
		Success:          "#98BB6C",
		Warning:          "#E6C384",
		Error:            "#E46876",
		ANSI: makeSkinANSI([16]string{
			"#090618", "#C34043", "#76946A", "#C0A36E",
			"#7E9CD8", "#957FB8", "#6A9589", "#C8C093",
			"#727169", "#E82424", "#98BB6C", "#E6C384",
			"#7FB4CA", "#938AA9", "#7AA89F", "#DCD7BA",
		}),
		Syntax: craftSkinSyntax{
			Comment: "#727169", Keyword: "#957FB8", String: "#98BB6C", Number: "#D27E99",
			Function: "#7E9CD8", Type: "#7AA89F", Variable: "#DCD7BA", Constant: "#FFA066",
			Operator: "#C0A36E", Punctuation: "#9CABCA", Tag: "#E46876", Property: "#E6C384",
			DiffAdded: "#98BB6C", DiffRemoved: "#E46876",
		},
	},
}

// CoreBuiltinSkinPackIDs defines the 4 curated core theme packs pre-installed locally.
// All other palettes remain available for 1-click install/uninstall via the Workshop.
var CoreBuiltinSkinPackIDs = []string{
	"muse",
	"carbon-element",
	"liquid",
	"frost-gold",
}

func IsCoreBuiltinSkinPack(id string) bool {
	norm := strings.ToLower(strings.TrimSpace(id))
	for _, coreID := range CoreBuiltinSkinPackIDs {
		if coreID == norm {
			return true
		}
	}
	return false
}

func FindCraftSkinPack(id string) (CraftSkinPack, bool) {
	norm := strings.ToLower(strings.TrimSpace(id))
	norm = strings.TrimPrefix(norm, "ohlao-")
	for _, p := range CraftSkinPacks {
		if p.ID == norm || strings.EqualFold(p.AGPreset, norm) || strings.EqualFold(p.Name, strings.TrimSpace(id)) {
			return p, true
		}
	}
	return CraftSkinPack{}, false
}
