package runtime

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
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

type craftSkinPack struct {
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

var craftSkinPacks = []craftSkinPack{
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

func findCraftSkinPack(id string) (craftSkinPack, bool) {
	norm := strings.ToLower(strings.TrimSpace(id))
	norm = strings.TrimPrefix(norm, "ohlao-")
	for _, p := range craftSkinPacks {
		if p.ID == norm || strings.EqualFold(p.AGPreset, norm) || strings.EqualFold(p.Name, strings.TrimSpace(id)) {
			return p, true
		}
	}
	return craftSkinPack{}, false
}

// FindCraftSkinPack 导出内置主题包检索辅助，供同包 CLI 横幅、快照与桌宠模块复用。
func FindCraftSkinPack(id string) (craftSkinPack, bool) {
	return findCraftSkinPack(id)
}

// ---------- 2. 深度 DIY 配置引擎 (%APPDATA%/AGHub/skin-diy.json) ----------

type SquadHeroMeta struct {
	ID        string `json:"id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	RoleTitle string `json:"roleTitle"`
	Quote     string `json:"quote"`
	Accent    string `json:"accent"`
}

var (
	allowedStatuslineStyles    = []string{"pill", "powerline", "minimal", "neon"}
	allowedStatuslineThemes    = []string{"obsidian", "nord", "amber", "mono"}
	allowedStatuslineMods      = []string{"brand", "group", "cache", "balance", "model", "ctxbar", "git", "cost"}
	allowedSplashPresets       = []string{"minimal-fade", "arcade-squad", "aurora-pulse", "frost-gold-crest", "cyber-terminal", "custom"}
	skinAllowedSquadHeroIDs    = []string{"hajimi", "cmei", "gmei", "dafeiyu", "doubao", "kmei"}
	skinAllowedSplashHeroes    = []string{"auto", "hajimi", "cmei", "gmei", "dafeiyu", "doubao", "kmei"}
	skinAllowedSoundPacks      = []string{"off", "mechanical", "arcade", "chime", "minimal"}
	skinAllowedSoundEvents     = []string{"task_done", "task_error", "low_balance", "cache_drop"}
	skinAllowedCliBannerStyles = []string{"none", "minimal", "arcade", "cyber", "crest"}
	skinAllowedPromptEngines   = []string{"off", "powershell", "starship", "oh-my-posh"}
	skinAllowedMascotSizes     = []string{"compact", "standard", "large"}
	skinAllowedWallpaperFits   = []string{"cover", "contain", "bottom-right"}
	skinAllowedCursorShapes    = []string{"bar", "filledBox", "vintage"}
	skinAllowedChatColumnStyles = []string{"none", "orbital", "mural", "petals", "stardust"}
	skinAllowedWorkshopKinds   = []string{"suite", "wallpaper", "splash", "terminal", "terminal-diy", "statusline-preset", "opencode-theme", "desktop-skin", "theme", "sound", "prompt", "profile", "bundle"}
	recommendedDIYFonts        = []string{"JetBrains Mono", "Cascadia Code", "Maple Mono", "Fira Code", "LXGW WenKai", "Sarasa Mono SC"}
	hexColorStrictRe           = regexp.MustCompile(`^#([0-9a-fA-F]{6}|[0-9a-fA-F]{3})$`)
	safeMediaDataURIRe         = regexp.MustCompile(`(?is)^data:(image/(?:png|jpeg|jpg|webp|gif)|video/(?:mp4|webm));base64,[A-Za-z0-9+/=\s]+$`)
	skinCustomMascotIDRe       = regexp.MustCompile(`^custom-[a-z0-9_-]{1,64}$`)

	squadHeroCatalog = []SquadHeroMeta{
		{ID: "hajimi", Code: "01", Name: "哈吉米", RoleTitle: "电子猫娘 · 算力助手", Quote: "四色星发夹就绪，算力通道连接正常。", Accent: "#FF70A6"},
		{ID: "cmei", Code: "02", Name: "C 妹", RoleTitle: "严谨工程 · 架构校核", Quote: "红茶已备妥，架构内核校验 100% 通过。", Accent: "#C97B63"},
		{ID: "gmei", Code: "03", Name: "G 妹", RoleTitle: "银发白龙 · 多端调度", Quote: "多端调度引擎就绪，上下文同步稳定。", Accent: "#5B8DEF"},
		{ID: "dafeiyu", Code: "04", Name: "大肥鱼", RoleTitle: "轻量并发 · 额度管家", Quote: "流式加速已开启，缓存命中状态良好。", Accent: "#38BDF8"},
		{ID: "doubao", Code: "05", Name: "豆包", RoleTitle: "日常协作 · 快速响应", Quote: "日常对话与终端辅助随时待命。", Accent: "#22C55E"},
		{ID: "kmei", Code: "06", Name: "K 妹", RoleTitle: "长文检索 · 上下文记忆", Quote: "长上下文索引已就绪，随时继续会话。", Accent: "#8B5CF6"},
	}
)

// GetSquadHeroMeta 返回 6 人角色元数据（与 ohlao-workshop squad-assets 双向对齐）。
func GetSquadHeroMeta(heroID string) (SquadHeroMeta, bool) {
	norm := strings.ToLower(strings.TrimSpace(heroID))
	for _, h := range squadHeroCatalog {
		if h.ID == norm {
			return h, true
		}
	}
	return SquadHeroMeta{}, false
}

// ResolveEffectiveSplashHero 在 auto / random 随机轮换模式下从白名单阵容中选取角色，固定角色直接返回。
func ResolveEffectiveSplashHero(hero string, roster []string) string {
	h := sanitizeSkinSplashHero(hero)
	cleanRoster := sanitizeSkinSplashRoster(roster, h)
	if h != "auto" {
		return h
	}
	if len(cleanRoster) == 0 {
		return "hajimi"
	}
	idx := int(time.Now().UnixNano()&0x7fffffff) % len(cleanRoster)
	return cleanRoster[idx]
}

type skinDIYPaletteOverride struct {
	Background       string `json:"background,omitempty"`
	BG               string `json:"bg,omitempty"`
	Surface          string `json:"surface,omitempty"`
	Sidebar          string `json:"sidebar,omitempty"`
	Card             string `json:"card,omitempty"`
	Foreground       string `json:"foreground,omitempty"`
	FG               string `json:"fg,omitempty"`
	Muted            string `json:"muted,omitempty"`
	Primary          string `json:"primary,omitempty"`
	Accent           string `json:"accent,omitempty"`
	AccentForeground string `json:"accentForeground,omitempty"`
	Secondary        string `json:"secondary,omitempty"`
	Border           string `json:"border,omitempty"`
}

type skinDIYConfig struct {
	PackID              string                  `json:"packId,omitempty"`
	TemplateName        string                  `json:"templateName,omitempty"`
	AccentOverride      string                  `json:"accentOverride"`
	FontFamily          string                  `json:"fontFamily"`
	FontSize            int                     `json:"fontSize"`
	FontLigatures       bool                    `json:"fontLigatures"`
	BorderRadius        int                     `json:"borderRadius"`
	GlassBlur           int                     `json:"glassBlur"`
	BgOpacity           int                     `json:"bgOpacity"`
	WallpaperPreset     string                  `json:"wallpaperPreset"`
	WallpaperURL        string                  `json:"wallpaperUrl"`
	ChatWallpaperURL    string                  `json:"chatWallpaperUrl,omitempty"`
	WallpaperFit        string                  `json:"wallpaperFit"`
	ChatColumnStyle     string                  `json:"chatColumnStyle,omitempty"`
	BadgeCode           string                  `json:"badgeCode,omitempty"`
	BadgeLabel          string                  `json:"badgeLabel,omitempty"`
	HomeChatSplit       bool                    `json:"homeChatSplit"`
	ComposerPetDisabled bool                    `json:"composerPetDisabled,omitempty"`
	SmoothCursor        bool                    `json:"smoothCursor"`
	WindowAcrylic       bool                    `json:"windowAcrylic"`
	RetroCRT            bool                    `json:"retroCrt"`
	CursorShape         string                  `json:"cursorShape"`
	CustomCSS           string                  `json:"customCss"`
	StatuslineStyle     string                  `json:"statuslineStyle"`
	StatuslineTheme     string                  `json:"statuslineTheme,omitempty"`
	StatuslineModules   []string                `json:"statuslineModules"`
	SplashEnabled       bool                    `json:"splashEnabled"`
	SplashPreset        string                  `json:"splashPreset"`
	SplashDurationMs    int                     `json:"splashDurationMs"`
	SplashTitle         string                  `json:"splashTitle"`
	SplashHero          string                  `json:"splashHero"`
	SplashRoster        []string                `json:"splashRoster"`
	SplashMediaDataURL  string                  `json:"splashMediaDataUrl,omitempty"`
	SplashMediaURL      string                  `json:"splashMediaUrl,omitempty"`
	CLIBannerEnabled    bool                    `json:"cliBannerEnabled"`
	CliBannerStyle      string                  `json:"cliBannerStyle"`
	SoundEnabled        bool                    `json:"soundEnabled"`
	SoundPack           string                  `json:"soundPack"`
	SoundEvents         []string                `json:"soundEvents"`
	PromptEngine        string                  `json:"promptEngine"`
	MascotEnabled       bool                    `json:"mascotEnabled"`
	MascotMember        string                  `json:"mascotMember"`
	MascotQuickSwitch   bool                    `json:"mascotQuickSwitch"`
	MascotHoverBar      bool                    `json:"mascotHoverBar"`
	MascotBubble        bool                    `json:"mascotBubble"`
	MascotSize          string                  `json:"mascotSize"`
	PetType             string                  `json:"petType,omitempty"`          // "3d" | "pixel" | "live2d" | "off" (单选互斥)
	PixelPetPluginID    string                  `json:"pixelPetPluginId,omitempty"` // 启用像素桌宠时的目标插件 ID
	DesktopOverlay      bool                    `json:"desktopOverlay"`             // 全电脑屏幕透明置顶独立桌宠窗口
	MascotVideoDir      string                  `json:"mascotVideoDir,omitempty"`
	SplashVideoDir      string                  `json:"splashVideoDir,omitempty"`
	SplashVideoFile     string                  `json:"splashVideoFile,omitempty"`
	Palette             *skinDIYPaletteOverride `json:"palette,omitempty"`
	InstalledWorkshopID       string                  `json:"installedWorkshopId,omitempty"`
	MigratedV26Default        bool                    `json:"migratedV26Default,omitempty"`
	MigratedV35DesktopOverlay bool                    `json:"migratedV35DesktopOverlay,omitempty"`
	UpdatedAt                 string                  `json:"updatedAt,omitempty"`
}

// UnmarshalJSON 保证旧版 JSON 或部分字段草稿缺省看板娘布尔开关时默认继承 true，绝不在升级或局部更新时误关看板娘与快速切换条。
func (c *skinDIYConfig) UnmarshalJSON(data []byte) error {
	type skinDIYAlias skinDIYConfig
	var tmp skinDIYAlias
	if c != nil {
		tmp = skinDIYAlias(*c)
		if tmp.MascotMember == "" && tmp.MascotSize == "" && !tmp.MascotEnabled && !tmp.MascotQuickSwitch && !tmp.MascotHoverBar && !tmp.MascotBubble {
			tmp.MascotEnabled = true
			tmp.MascotMember = "hajimi"
			tmp.MascotQuickSwitch = true
			tmp.MascotHoverBar = true
			tmp.MascotBubble = true
			tmp.MascotSize = "standard"
			tmp.PetType = "3d"
			tmp.DesktopOverlay = true
		}
		if tmp.ChatColumnStyle == "" && tmp.BadgeCode == "" && tmp.BadgeLabel == "" && !tmp.HomeChatSplit {
			tmp.HomeChatSplit = true
		}
	}
	if err := json.Unmarshal(data, &tmp); err != nil {
		return err
	}
	*c = skinDIYConfig(tmp)
	return nil
}

// SkinDIYProfile 为全端深度 DIY 档案统一导出类型别名，与 skinDIYConfig 100% 互通。
type SkinDIYProfile = skinDIYConfig

func defaultSkinDIYConfig() skinDIYConfig {
	return skinDIYConfig{
		PackID:            "muse",
		AccentOverride:    "",
		FontFamily:        "",
		FontSize:          14,
		FontLigatures:     true,
		BorderRadius:      10,
		GlassBlur:         12,
		BgOpacity:         100,
		WallpaperPreset:   "",
		WallpaperURL:      "",
		WallpaperFit:      "cover",
		ChatColumnStyle:   "none",
		BadgeCode:         "01 M",
		BadgeLabel:        "MUSE",
		HomeChatSplit:     true,
		SmoothCursor:      false,
		WindowAcrylic:     false,
		RetroCRT:          false,
		CursorShape:       "bar",
		CustomCSS:         "",
		StatuslineStyle:   "pill",
		StatuslineTheme:   "obsidian",
		StatuslineModules: []string{"brand", "group", "cache", "balance", "ctxbar"},
		SplashEnabled:     true,
		SplashPreset:      "minimal-fade",
		SplashDurationMs:  1600,
		SplashTitle:       "OHLAO STUDIO",
		SplashHero:        "auto",
		SplashRoster:      append([]string(nil), skinAllowedSquadHeroIDs...),
		CLIBannerEnabled:  false,
		CliBannerStyle:    "none",
		SoundEnabled:      false,
		SoundPack:         "off",
		SoundEvents:       append([]string(nil), skinAllowedSoundEvents...),
		PromptEngine:      "off",
		MascotEnabled:     true,
		MascotMember:      "hajimi",
		MascotQuickSwitch: true,
		MascotHoverBar:    true,
		MascotBubble:      true,
		MascotSize:        "standard",
		PetType:           "3d",
		DesktopOverlay:    true,
	}
}

func DefaultSkinDIYProfile() SkinDIYProfile {
	return defaultSkinDIYConfig()
}

func LoadSkinDIYProfile() SkinDIYProfile {
	return loadSkinDIYConfig()
}

func SaveSkinDIYProfile(p SkinDIYProfile) (SkinDIYProfile, error) {
	return saveSkinDIYConfig(p)
}

func NormalizeSkinDIYProfile(p SkinDIYProfile) SkinDIYProfile {
	return normalizeSkinDIYConfig(p)
}

func sanitizeSkinHexColor(raw string) string {
	s := strings.TrimSpace(raw)
	if !hexColorStrictRe.MatchString(s) {
		return ""
	}
	if len(s) == 4 {
		s = fmt.Sprintf("#%c%c%c%c%c%c", s[1], s[1], s[2], s[2], s[3], s[3])
	}
	return strings.ToUpper(s)
}

func sanitizeSkinFontFamily(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) > 80 {
		s = s[:80]
	}
	s = strings.Trim(s, `"'`)
	if s == "" {
		return ""
	}
	for _, ch := range s {
		if ch == ';' || ch == '{' || ch == '}' || ch == '<' || ch == '>' || ch == '\\' || ch == '\n' || ch == '\r' || ch == '"' || ch == '\'' || ch == ')' || ch == '(' {
			return ""
		}
	}
	low := strings.ToLower(s)
	if strings.Contains(low, "javascript:") || strings.Contains(low, "expression") || strings.Contains(low, "@import") {
		return ""
	}
	return s
}

func isWindowsDriveLocalPath(s string) bool {
	if len(s) < 3 {
		return false
	}
	c := s[0]
	isDrive := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
	return isDrive && s[1] == ':' && (s[2] == '\\' || s[2] == '/')
}

// sanitizeLocalMediaPathOrFileURI 校验本机壁纸/启动媒体路径或 RFC 8089 file: URI，
// 严格拦截 file://<host>/share 等远程 Authority / UNC 变体，杜绝 WebView / Electron NTLM 凭据外泄。
func sanitizeLocalMediaPathOrFileURI(s string, allowedExts ...string) string {
	if strings.HasPrefix(s, `\\`) || strings.HasPrefix(s, "//") {
		return ""
	}
	low := strings.ToLower(s)
	extTarget := s
	if strings.HasPrefix(low, "file:") {
		// 仅允许标准本机 file:///... 或 file://localhost/...，拒绝 file://attacker.com/... 及反斜杠混淆
		if strings.Contains(s, `\`) {
			return ""
		}
		if !strings.HasPrefix(low, "file:///") && !strings.HasPrefix(low, "file://localhost/") {
			return ""
		}
		u, err := neturl.Parse(s)
		if err != nil || !strings.EqualFold(u.Scheme, "file") || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.Fragment != "" {
			return ""
		}
		if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
			return ""
		}
		decodedPath, uerr := neturl.PathUnescape(u.Path)
		if uerr != nil || decodedPath == "" {
			return ""
		}
		normPath := strings.ReplaceAll(decodedPath, `\`, "/")
		rawNormPath := strings.ReplaceAll(u.Path, `\`, "/")
		if strings.HasPrefix(normPath, "//") || strings.HasPrefix(rawNormPath, "//") {
			return ""
		}
		if len(normPath) >= 3 && normPath[0] == '/' && normPath[2] == ':' {
			normPath = normPath[1:]
		}
		extTarget = normPath
	} else {
		// 非 file: 且非 https:// 时，仅允许本机盘符路径或无协议相对/绝对路径，拦截一切其他 URI Scheme
		if strings.Contains(s, ":") && !isWindowsDriveLocalPath(s) {
			return ""
		}
		if strings.HasPrefix(strings.ReplaceAll(s, `\`, "/"), "//") {
			return ""
		}
	}

	ext := strings.ToLower(filepath.Ext(extTarget))
	if ext == "" {
		return ""
	}
	for _, allow := range allowedExts {
		if ext == allow {
			return s
		}
	}
	return ""
}

func sanitizeSkinWallpaperURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 1024 {
		return ""
	}
	if strings.ContainsAny(s, "\"'()<>;{}\r\n\x00") {
		return ""
	}
	// 严禁 Windows UNC 网络共享路径（防止 WebView/Electron 触发 NTLM 凭据外泄）
	if strings.HasPrefix(s, `\\`) || strings.HasPrefix(s, "//") {
		return ""
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "https://") {
		u, err := neturl.Parse(s)
		if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" || u.User != nil {
			return ""
		}
		return u.String()
	}
	return sanitizeLocalMediaPathOrFileURI(s, ".png", ".jpg", ".jpeg", ".webp", ".gif")
}

var (
	cssCloseStyleRe  = regexp.MustCompile(`(?i)<\s*/\s*style`)
	cssImportRe      = regexp.MustCompile(`(?i)@import\b[^;{}]*(?:;|$)`)
	cssExpressionRe  = regexp.MustCompile(`(?i)expression\s*\(`)
	cssBehaviorRe    = regexp.MustCompile(`(?i)(?:behavior|-moz-binding|-webkit-binding)\s*:`)
	cssUnsafeURLRe   = regexp.MustCompile(`(?i)url\s*\(\s*['"]?\s*(?:javascript\s*:|vbscript\s*:|file\s*:|http\s*://|\\\\|//|data\s*:\s*text/html)[^)]*\)?`)
)

// sanitizeSkinCustomCSS 严格清洗用户或创意工坊自定义 CSS，阻断 XSS / 远程加载 / 表达式执行。
func sanitizeSkinCustomCSS(raw string) string {
	s := strings.ReplaceAll(raw, "\x00", "")
	if len(s) > 65536 {
		s = s[:65536]
	}
	s = cssCloseStyleRe.ReplaceAllString(s, "")
	s = cssImportRe.ReplaceAllString(s, "")
	s = cssExpressionRe.ReplaceAllString(s, "/*blocked*/(")
	s = cssBehaviorRe.ReplaceAllString(s, "/*blocked*/:")
	s = cssUnsafeURLRe.ReplaceAllString(s, "url(about:blank)")
	return strings.TrimSpace(s)
}

func clampSkinInt(v, minV, maxV, defV int) int {
	if v == 0 && defV > 0 && minV > 0 {
		return defV
	}
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func sanitizeSkinSplashTitle(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "OHLAO STUDIO"
	}
	var b strings.Builder
	count := 0
	for _, r := range s {
		if r < 32 || r == '<' || r == '>' || r == '"' || r == '\'' || r == '`' {
			continue
		}
		b.WriteRune(r)
		count++
		if count >= 48 {
			break
		}
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return "OHLAO STUDIO"
	}
	return out
}

func sanitizeSkinSplashDataURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 6*1024*1024 {
		return ""
	}
	if !safeMediaDataURIRe.MatchString(s) {
		return ""
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r", ""), "\n", "")
}

func sanitizeSkinSplashMediaURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 1024 {
		return ""
	}
	if strings.ContainsAny(s, "\"'()<>;{}\r\n\x00") || strings.HasPrefix(s, `\\`) || strings.HasPrefix(s, "//") {
		return ""
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "https://") {
		if isAllowedWorkshopURL(s) {
			return s
		}
		return ""
	}
	return sanitizeLocalMediaPathOrFileURI(s, ".png", ".jpg", ".jpeg", ".webp", ".gif", ".mp4", ".webm")
}

func sanitizeSkinSplashHero(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || s == "auto" || s == "random" {
		return "auto"
	}
	for _, id := range skinAllowedSquadHeroIDs {
		if s == id {
			return id
		}
	}
	return "auto"
}

func sanitizeSkinSplashRoster(raw []string, hero string) []string {
	validSet := map[string]bool{}
	for _, id := range skinAllowedSquadHeroIDs {
		validSet[id] = true
	}
	out := make([]string, 0, len(skinAllowedSquadHeroIDs))
	seen := map[string]bool{}
	for _, item := range raw {
		id := strings.ToLower(strings.TrimSpace(item))
		if validSet[id] && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		out = append(out, skinAllowedSquadHeroIDs...)
		seen = map[string]bool{}
		for _, id := range out {
			seen[id] = true
		}
	}
	if hero != "" && hero != "auto" && validSet[hero] && !seen[hero] {
		if len(out) < len(skinAllowedSquadHeroIDs) {
			out = append(out, hero)
		} else {
			out[len(out)-1] = hero
		}
	}
	return out
}

func sanitizeSkinEnum(raw string, allowed []string, fallback string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	for _, a := range allowed {
		if s == a {
			return a
		}
	}
	return fallback
}

func sanitizeSkinSoundEvents(raw []string, def []string) []string {
	if raw == nil {
		return append([]string(nil), def...)
	}
	if len(raw) == 0 {
		return []string{}
	}
	allow := map[string]bool{}
	for _, ev := range skinAllowedSoundEvents {
		allow[ev] = true
	}
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, item := range raw {
		ev := strings.ToLower(strings.TrimSpace(item))
		if allow[ev] && !seen[ev] {
			seen[ev] = true
			out = append(out, ev)
		}
	}
	if len(out) == 0 {
		return append([]string(nil), def...)
	}
	return out
}

func sanitizeSkinMascotMember(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "hajimi"
	}
	for _, id := range skinAllowedSquadHeroIDs {
		if s == id {
			return id
		}
	}
	if s == "luna-lab" || s == "xiaoman" {
		return s
	}
	if skinCustomMascotIDRe.MatchString(s) {
		return s
	}
	return "hajimi"
}

func sanitizeSkinMascotSize(raw string) string {
	return sanitizeSkinEnum(raw, skinAllowedMascotSizes, "standard")
}

func sanitizeSkinWallpaperPreset(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" || s == "none" || s == "off" {
		return ""
	}
	if s == "custom" {
		return "custom"
	}
	if _, ok := findWallpaperPreset(s); ok {
		return s
	}
	return ""
}

func sanitizeSkinChatColumnStyle(raw string) string {
	return sanitizeSkinEnum(raw, skinAllowedChatColumnStyles, "none")
}

func sanitizeSkinBadgeText(raw string, maxRunes int) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	var b strings.Builder
	count := 0
	for _, r := range s {
		if r < 32 || r == '<' || r == '>' || r == '"' || r == '\'' || r == '`' || r == '&' {
			continue
		}
		b.WriteRune(r)
		count++
		if count >= maxRunes {
			break
		}
	}
	return strings.TrimSpace(b.String())
}

func defaultTemplateMetaForPack(packID string) (style, code, label string) {
	switch strings.ToLower(strings.TrimSpace(packID)) {
	case "muse":
		return "stardust", "01 M", "MUSE"
	case "carbon-element":
		return "orbital", "06 C", "CARBON"
	case "frost-gold":
		return "orbital", "79 Au", "FROST GOLD"
	case "liquid":
		return "stardust", "02 He", "LIQUID"
	case "obsidian":
		return "orbital", "10 Ne", "OBSIDIAN"
	case "bento":
		return "mural", "印 墨", "PAPER INK"
	case "tonal":
		return "stardust", "03 M3", "TONAL"
	case "catppuccin-mocha", "catppuccin-latte":
		return "petals", "08 M", "MOCHA"
	case "tokyo-night":
		return "orbital", "10 Ne", "TOKYO"
	case "nord":
		return "stardust", "07 N", "NORD"
	case "rose-pine":
		return "petals", "09 R", "ROSE PINE"
	case "kanagawa":
		return "mural", "浮 世", "KANAGAWA"
	case "gruvbox-dark":
		return "mural", "05 G", "GRUVBOX"
	case "dracula":
		return "orbital", "04 D", "DRACULA"
	default:
		return "stardust", "01 O", "OHLAO"
	}
}

func sanitizeSkinWallpaperFit(raw string) string {
	return sanitizeSkinEnum(raw, skinAllowedWallpaperFits, "cover")
}

func sanitizeSkinCursorShape(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "filledbox", "block", "box":
		return "filledBox"
	case "vintage", "underscore":
		return "vintage"
	default:
		return "bar"
	}
}

func normalizeSkinDIYConfig(in skinDIYConfig) skinDIYConfig {
	def := defaultSkinDIYConfig()
	// 当通过未初始化看板娘字段的 Go 结构体字面量传入时，自动赋予默认开启态
	mascotEnabled := in.MascotEnabled
	mascotQuickSwitch := in.MascotQuickSwitch
	mascotHoverBar := in.MascotHoverBar
	mascotBubble := in.MascotBubble
	if strings.TrimSpace(in.MascotMember) == "" && strings.TrimSpace(in.MascotSize) == "" &&
		!in.MascotEnabled && !in.MascotQuickSwitch && !in.MascotHoverBar && !in.MascotBubble {
		mascotEnabled = true
		mascotQuickSwitch = true
		mascotHoverBar = true
		mascotBubble = true
	}
	mascotMember := sanitizeSkinMascotMember(in.MascotMember)
	mascotSize := sanitizeSkinMascotSize(in.MascotSize)

	splashPreset := sanitizeSkinEnum(in.SplashPreset, allowedSplashPresets, def.SplashPreset)
	splashHero := sanitizeSkinSplashHero(in.SplashHero)
	splashRoster := sanitizeSkinSplashRoster(in.SplashRoster, splashHero)

	rawBannerStyle := strings.ToLower(strings.TrimSpace(in.CliBannerStyle))
	cliBannerStyle := sanitizeSkinEnum(rawBannerStyle, skinAllowedCliBannerStyles, "")
	cliBannerEnabled := in.CLIBannerEnabled
	if cliBannerStyle == "" {
		if cliBannerEnabled {
			switch splashPreset {
			case "arcade-squad":
				cliBannerStyle = "arcade"
			case "frost-gold-crest":
				cliBannerStyle = "crest"
			case "cyber-terminal":
				cliBannerStyle = "cyber"
			default:
				cliBannerStyle = "minimal"
			}
		} else {
			cliBannerStyle = "none"
		}
	} else if cliBannerStyle == "none" {
		if rawBannerStyle == "none" {
			cliBannerEnabled = false
		} else if cliBannerEnabled {
			cliBannerStyle = "minimal"
		}
	} else {
		cliBannerEnabled = true
	}

	soundPack := sanitizeSkinEnum(in.SoundPack, skinAllowedSoundPacks, def.SoundPack)
	soundEnabled := in.SoundEnabled
	soundEvents := sanitizeSkinSoundEvents(in.SoundEvents, def.SoundEvents)
	promptEngine := sanitizeSkinEnum(in.PromptEngine, skinAllowedPromptEngines, def.PromptEngine)

	chatColStyle := strings.ToLower(strings.TrimSpace(in.ChatColumnStyle))
	badgeCode := sanitizeSkinBadgeText(in.BadgeCode, 16)
	badgeLabel := sanitizeSkinBadgeText(in.BadgeLabel, 24)
	homeChatSplit := in.HomeChatSplit
	if chatColStyle == "" && badgeCode == "" && badgeLabel == "" && !in.HomeChatSplit {
		homeChatSplit = true
	}
	_, defCode, defLabel := defaultTemplateMetaForPack(firstNonEmptyStr(in.PackID, def.PackID))
	if chatColStyle == "" {
		chatColStyle = "none"
	} else {
		chatColStyle = sanitizeSkinEnum(chatColStyle, skinAllowedChatColumnStyles, "none")
	}
	if badgeCode == "" {
		badgeCode = defCode
	}
	if badgeLabel == "" {
		badgeLabel = defLabel
	}

	petType := strings.ToLower(strings.TrimSpace(in.PetType))
	switch petType {
	case "3d":
		mascotEnabled = true
		in.ComposerPetDisabled = true
	case "pixel":
		mascotEnabled = false
		in.ComposerPetDisabled = false
	case "live2d":
		mascotEnabled = true
		in.ComposerPetDisabled = true
	case "off":
		mascotEnabled = false
		in.ComposerPetDisabled = true
	default:
		if mascotEnabled {
			petType = "3d"
			in.ComposerPetDisabled = true
		} else if !in.ComposerPetDisabled && strings.TrimSpace(in.PixelPetPluginID) != "" {
			petType = "pixel"
		} else {
			petType = "off"
		}
	}

	out := skinDIYConfig{
		PackID:              strings.ToLower(strings.TrimSpace(in.PackID)),
		TemplateName:        sanitizeSkinBadgeText(in.TemplateName, 40),
		AccentOverride:      sanitizeSkinHexColor(in.AccentOverride),
		FontFamily:          sanitizeSkinFontFamily(in.FontFamily),
		FontSize:            clampSkinInt(in.FontSize, 12, 18, def.FontSize),
		FontLigatures:       in.FontLigatures,
		BorderRadius:        clampSkinInt(in.BorderRadius, 0, 18, 0),
		GlassBlur:           clampSkinInt(in.GlassBlur, 0, 24, 0),
		BgOpacity:           clampSkinInt(in.BgOpacity, 50, 100, 100),
		WallpaperPreset:     sanitizeSkinWallpaperPreset(in.WallpaperPreset),
		WallpaperURL:        sanitizeSkinWallpaperURL(in.WallpaperURL),
		ChatWallpaperURL:    sanitizeSkinWallpaperURL(in.ChatWallpaperURL),
		WallpaperFit:        sanitizeSkinWallpaperFit(in.WallpaperFit),
		ChatColumnStyle:     chatColStyle,
		BadgeCode:           badgeCode,
		BadgeLabel:          badgeLabel,
		HomeChatSplit:       homeChatSplit,
		ComposerPetDisabled: in.ComposerPetDisabled,
		SmoothCursor:        in.SmoothCursor,
		WindowAcrylic:       in.WindowAcrylic,
		RetroCRT:            in.RetroCRT,
		CursorShape:         sanitizeSkinCursorShape(in.CursorShape),
		CustomCSS:           sanitizeSkinCustomCSS(in.CustomCSS),
		SplashEnabled:       in.SplashEnabled,
		SplashPreset:        splashPreset,
		SplashDurationMs:    clampSkinInt(in.SplashDurationMs, 800, 5000, def.SplashDurationMs),
		SplashTitle:         sanitizeSkinSplashTitle(in.SplashTitle),
		SplashHero:          splashHero,
		SplashRoster:        splashRoster,
		SplashMediaDataURL:  sanitizeSkinSplashDataURL(in.SplashMediaDataURL),
		SplashMediaURL:      sanitizeSkinSplashMediaURL(in.SplashMediaURL),
		CLIBannerEnabled:    cliBannerEnabled,
		CliBannerStyle:      cliBannerStyle,
		SoundEnabled:        soundEnabled,
		SoundPack:           soundPack,
		SoundEvents:         soundEvents,
		PromptEngine:        promptEngine,
		MascotEnabled:       mascotEnabled,
		MascotMember:        mascotMember,
		MascotQuickSwitch:   mascotQuickSwitch,
		MascotHoverBar:      mascotHoverBar,
		MascotBubble:        mascotBubble,
		MascotSize:          mascotSize,
		PetType:             petType,
		PixelPetPluginID:    sanitizeAGPluginID(in.PixelPetPluginID),
		DesktopOverlay:      in.DesktopOverlay,
		MascotVideoDir:      strings.TrimSpace(in.MascotVideoDir),
		SplashVideoDir:      strings.TrimSpace(in.SplashVideoDir),
		SplashVideoFile:     filepath.Base(strings.TrimSpace(in.SplashVideoFile)),
		InstalledWorkshopID:       strings.TrimSpace(in.InstalledWorkshopID),
		MigratedV26Default:        in.MigratedV26Default,
		MigratedV35DesktopOverlay: in.MigratedV35DesktopOverlay,
	}

	if out.SplashVideoFile == "." || out.SplashVideoFile == string(os.PathSeparator) {
		out.SplashVideoFile = ""
	}
	style := strings.ToLower(strings.TrimSpace(in.StatuslineStyle))
	validStyle := false
	for _, s := range allowedStatuslineStyles {
		if style == s {
			validStyle = true
			break
		}
	}
	if !validStyle {
		style = def.StatuslineStyle
	}
	out.StatuslineStyle = style
	out.StatuslineTheme = normalizeStatuslineTheme(in.StatuslineTheme)

	allowedModSet := map[string]bool{}
	for _, m := range allowedStatuslineMods {
		allowedModSet[m] = true
	}
	if in.StatuslineModules == nil {
		out.StatuslineModules = append([]string(nil), def.StatuslineModules...)
	} else {
		mods := make([]string, 0, len(in.StatuslineModules))
		seen := map[string]bool{}
		for _, m := range in.StatuslineModules {
			nm := strings.ToLower(strings.TrimSpace(m))
			if allowedModSet[nm] && !seen[nm] {
				seen[nm] = true
				mods = append(mods, nm)
			}
		}
		if len(mods) == 0 {
			mods = append([]string(nil), def.StatuslineModules...)
		}
		out.StatuslineModules = mods
	}

	if in.Palette != nil {
		pal := &skinDIYPaletteOverride{
			Background:       sanitizeSkinHexColor(firstNonEmptyStr(in.Palette.Background, in.Palette.BG)),
			Surface:          sanitizeSkinHexColor(firstNonEmptyStr(in.Palette.Surface, in.Palette.Sidebar)),
			Card:             sanitizeSkinHexColor(in.Palette.Card),
			Foreground:       sanitizeSkinHexColor(firstNonEmptyStr(in.Palette.Foreground, in.Palette.FG)),
			Muted:            sanitizeSkinHexColor(in.Palette.Muted),
			Accent:           sanitizeSkinHexColor(firstNonEmptyStr(in.Palette.Primary, in.Palette.Accent)),
			AccentForeground: sanitizeSkinHexColor(in.Palette.AccentForeground),
			Secondary:        sanitizeSkinHexColor(in.Palette.Secondary),
			Border:           sanitizeSkinHexColor(in.Palette.Border),
		}
		if pal.Background != "" || pal.Surface != "" || pal.Card != "" || pal.Foreground != "" || pal.Muted != "" || pal.Accent != "" || pal.AccentForeground != "" || pal.Secondary != "" || pal.Border != "" {
			out.Palette = pal
		}
	}
	return out
}

func skinDIYFilePath() string {
	return filepath.Join(skinDataRootDir(), "skin-diy.json")
}

func rawJSONHasAnyMascotKey(raw []byte) bool {
	if len(bytes.TrimSpace(raw)) == 0 {
		return false
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return false
	}
	checkMap := func(obj map[string]json.RawMessage) bool {
		for _, k := range []string{"mascotEnabled", "mascotMember", "mascotQuickSwitch", "mascotHoverBar", "mascotBubble", "mascotSize"} {
			if _, ok := obj[k]; ok {
				return true
			}
		}
		return false
	}
	if checkMap(m) {
		return true
	}
	if subRaw, ok := m["diy"]; ok && len(subRaw) > 2 {
		var sub map[string]json.RawMessage
		if json.Unmarshal(subRaw, &sub) == nil && checkMap(sub) {
			return true
		}
	}
	return false
}

// overlayMascotPrefsFromAntigravityJSON 从 Antigravity user/config.json 读取看板娘字段并无损叠加至 DIY 配置，实现双向一致。
func overlayMascotPrefsFromAntigravityJSON(rawAG string, dst *skinDIYConfig) {
	if strings.TrimSpace(rawAG) == "" || dst == nil {
		return
	}
	if v, ok := skinJSONCGetStringField(rawAG, "mascotMember"); ok && strings.TrimSpace(v) != "" {
		dst.MascotMember = sanitizeSkinMascotMember(v)
	}
	if v, ok := skinJSONCGetStringField(rawAG, "mascotSize"); ok && strings.TrimSpace(v) != "" {
		dst.MascotSize = sanitizeSkinMascotSize(v)
	}
	parseBoolField := func(doc, key string) (bool, bool) {
		r, ok := skinJSONCGetRawField(doc, key)
		if !ok {
			return false, false
		}
		var bv bool
		if json.Unmarshal([]byte(r), &bv) != nil {
			return false, false
		}
		return bv, true
	}
	if bv, ok := parseBoolField(rawAG, "mascotQuickSwitch"); ok {
		dst.MascotQuickSwitch = bv
	}
	if bv, ok := parseBoolField(rawAG, "mascotHoverBar"); ok {
		dst.MascotHoverBar = bv
	}
	if bv, ok := parseBoolField(rawAG, "mascotBubble"); ok {
		dst.MascotBubble = bv
	}
	if modRaw, hasMod := skinJSONCGetRawField(rawAG, "modules"); hasMod && strings.TrimSpace(modRaw) != "" {
		if bv, ok := parseBoolField(modRaw, "mascotPet"); ok {
			dst.MascotEnabled = bv
		}
	}
}

func loadCustomMascotsFromAntigravity() []map[string]any {
	byID := map[string]map[string]any{}
	order := make([]string, 0, 8)
	addItem := func(id, name, roleTitle, accent, greeting string) {
		cleanID := sanitizeSkinMascotMember(id)
		if !strings.HasPrefix(cleanID, "custom-") {
			return
		}
		if _, exists := byID[cleanID]; !exists {
			order = append(order, cleanID)
		}
		byID[cleanID] = map[string]any{
			"id":        cleanID,
			"name":      firstNonEmptyStr(name, "自定义看板娘"),
			"roleTitle": firstNonEmptyStr(roleTitle, "自定义角色"),
			"accent":    firstNonEmptyStr(sanitizeSkinHexColor(accent), "#38BDF8"),
			"greeting":  strings.TrimSpace(greeting),
			"isCustom":  true,
		}
	}
	for _, cm := range loadLocalCustomMascots() {
		addItem(cm.ID, cm.Name, cm.RoleTitle, cm.Accent, cm.Greeting)
	}
	petsPath := filepath.Join(filepath.Dir(agThemeUserConfigPath()), "custom-pets.json")
	if raw, err := os.ReadFile(petsPath); err == nil && len(bytes.TrimSpace(raw)) > 0 {
		var list []map[string]any
		if json.Unmarshal(bytes.TrimPrefix(raw, []byte("\xEF\xBB\xBF")), &list) == nil {
			for _, it := range list {
				idStr, _ := it["id"].(string)
				nameStr, _ := it["name"].(string)
				roleStr, _ := it["roleTitle"].(string)
				accStr, _ := it["accent"].(string)
				greetStr, _ := it["greeting"].(string)
				if _, exists := byID[sanitizeSkinMascotMember(idStr)]; !exists {
					addItem(idStr, nameStr, roleStr, accStr, greetStr)
				}
			}
		}
	}
	out := make([]map[string]any, 0, len(order))
	for _, id := range order {
		out = append(out, byID[id])
	}
	return out
}

func loadSkinDIYConfig() skinDIYConfig {
	p := skinDIYFilePath()
	cfgDIY := defaultSkinDIYConfig()

	diyStat, diyStatErr := os.Stat(p)
	var rawDIYBytes []byte
	hadFile := false
	if diyStatErr == nil {
		if b, rerr := os.ReadFile(p); rerr == nil {
			rawDIYBytes = b
			if json.Unmarshal(b, &cfgDIY) == nil {
				hadFile = true
			} else {
				cfgDIY = defaultSkinDIYConfig()
			}
		}
	}

	// v2.6.0 一次性安全平滑迁移：旧配置若仍停留在老默认值 "liquid"（或空）且未手动安装工坊项，
	// 仅迁移一次至默认 "muse" 并标记 MigratedV26Default=true，用户后续可随时自由切回 "liquid"。
	if hadFile && !cfgDIY.MigratedV26Default {
		needSave := false
		if (cfgDIY.PackID == "" || strings.EqualFold(cfgDIY.PackID, "liquid")) && strings.TrimSpace(cfgDIY.InstalledWorkshopID) == "" {
			cfgDIY.PackID = "muse"
			needSave = true
		}
		cfgDIY.MigratedV26Default = true
		if needSave {
			_, _ = saveSkinDIYConfig(cfgDIY)
		}
	}

	// v3.5.1 一次性平滑迁移：老配置文件未写入 desktopOverlay 字段时默认开启全电脑屏幕透明悬浮桌宠，
	// 用户后续在「外观 → 桌宠」手动关闭后不再覆盖。
	if hadFile && !cfgDIY.MigratedV35DesktopOverlay {
		if cfgDIY.MascotEnabled && cfgDIY.PetType != "pixel" && cfgDIY.PetType != "off" {
			cfgDIY.DesktopOverlay = true
		}
		cfgDIY.MigratedV35DesktopOverlay = true
		_, _ = saveSkinDIYConfig(cfgDIY)
	}

	// 双向对齐：当 Antigravity user/config.json 存在且比 skin-diy.json 更新（用户在内置 Craft 面板改了看板娘设置），
	// 或旧版 skin-diy.json 尚未写入看板娘字段时，自动从 user/config.json 同步最新看板娘状态。
	agPath := agThemeUserConfigPath()
	if agStat, agErr := os.Stat(agPath); agErr == nil {
		diyHasMascot := rawJSONHasAnyMascotKey(rawDIYBytes)
		if diyStatErr != nil || !diyHasMascot || agStat.ModTime().After(diyStat.ModTime()) {
			overlayMascotPrefsFromAntigravityJSON(readFileString(agPath), &cfgDIY)
		}
	}

	return normalizeSkinDIYConfig(cfgDIY)
}

func saveSkinDIYConfig(diy skinDIYConfig) (skinDIYConfig, error) {
	clean := normalizeSkinDIYConfig(diy)
	clean.MigratedV26Default = true
	clean.MigratedV35DesktopOverlay = true
	clean.UpdatedAt = time.Now().Format(time.RFC3339)
	b, err := marshalJSONPrettyNoEscape(clean)
	if err != nil {
		return clean, err
	}
	if err := atomicWriteFile(skinDIYFilePath(), b, 0o600); err != nil {
		return clean, err
	}
	return clean, nil
}

func effectivePackWithDIY(base craftSkinPack, diy skinDIYConfig) craftSkinPack {
	p := base
	p.Swatches = append([]string(nil), base.Swatches...)
	p.ANSI.Palette = append([]string(nil), base.ANSI.Palette...)

	if diy.Palette != nil {
		if diy.Palette.Background != "" {
			p.Background = diy.Palette.Background
			if len(p.Swatches) > 0 {
				p.Swatches[0] = p.Background
			}
		}
		if diy.Palette.Surface != "" {
			p.Surface = diy.Palette.Surface
			if len(p.Swatches) > 1 {
				p.Swatches[1] = p.Surface
			}
		}
		if diy.Palette.Card != "" {
			p.Card = diy.Palette.Card
		}
		if diy.Palette.Foreground != "" {
			p.Foreground = diy.Palette.Foreground
		}
		if diy.Palette.Muted != "" {
			p.Muted = diy.Palette.Muted
		}
		if diy.Palette.Border != "" {
			p.Border = diy.Palette.Border
		}
		if diy.Palette.Accent != "" {
			p.Accent = diy.Palette.Accent
			if len(p.Swatches) > 2 {
				p.Swatches[2] = p.Accent
			}
		}
		if diy.Palette.AccentForeground != "" {
			p.AccentForeground = diy.Palette.AccentForeground
		}
		if diy.Palette.Secondary != "" {
			p.Secondary = diy.Palette.Secondary
			if len(p.Swatches) > 3 {
				p.Swatches[3] = p.Secondary
			}
		}
	}
	if diy.AccentOverride != "" {
		p.Accent = diy.AccentOverride
		if len(p.Swatches) > 2 {
			p.Swatches[2] = diy.AccentOverride
		}
	}
	return p
}

func renderSkinStatuslinePreview(diy skinDIYConfig) string {
	modelSample := "active-model"
	setMu.Lock()
	for _, m := range cfg.PlatformModels {
		if strings.TrimSpace(m) != "" {
			modelSample = strings.TrimSpace(m)
			break
		}
	}
	setMu.Unlock()
	sample := map[string]string{
		"brand":   "OHLAO",
		"group":   "主力组",
		"cache":   "缓存 93%",
		"balance": "余额 $48.50",
		"model":   modelSample,
		"ctxbar":  "████░░ 42%",
		"git":     "git:main",
		"cost":    "今日 $0.36",
	}
	parts := make([]string, 0, len(diy.StatuslineModules))
	for _, m := range diy.StatuslineModules {
		if txt, ok := sample[m]; ok {
			parts = append(parts, txt)
		}
	}
	if len(parts) == 0 {
		parts = []string{"OHLAO", "主力组", "缓存 93%"}
	}
	switch diy.StatuslineStyle {
	case "powerline":
		return " " + strings.Join(parts, "  ") + " "
	case "minimal":
		return strings.Join(parts, " | ")
	case "neon":
		return "✦ [" + strings.Join(parts, "] · [") + "]"
	default: // pill
		return "⚡ " + strings.Join(parts, " · ")
	}
}

// ---------- 3. 状态持久化与备份清单 (%APPDATA%/AGHub/skin-*) ----------

var (
	skinMu                    sync.Mutex
	skinHookMu                sync.RWMutex
	skinCheckProcessRunningFn = isRunning
)

func getSkinProcessChecker() func(string) bool {
	skinHookMu.RLock()
	fn := skinCheckProcessRunningFn
	skinHookMu.RUnlock()
	if fn == nil {
		return isRunning
	}
	return fn
}

func setSkinProcessCheckerForTest(fn func(string) bool) func() {
	skinHookMu.Lock()
	prev := skinCheckProcessRunningFn
	skinCheckProcessRunningFn = fn
	skinHookMu.Unlock()
	return func() {
		skinHookMu.Lock()
		skinCheckProcessRunningFn = prev
		skinHookMu.Unlock()
	}
}

type skinPersistedState struct {
	ActivePack           string              `json:"activePack"`
	ActiveSuiteID        string              `json:"activeSuiteId,omitempty"`
	ActiveWallpaperID    string              `json:"activeWallpaperId,omitempty"`
	ActiveSplashID       string              `json:"activeSplashId,omitempty"`
	ActiveAgThemePlugin  string              `json:"activeAgThemePlugin,omitempty"`
	ActiveAgThemeVariant string              `json:"activeAgThemeVariant,omitempty"`
	IncludeElectron      bool                `json:"includeElectron"`
	AppliedTargets       map[string]string   `json:"appliedTargets,omitempty"`
	AppliedScopes        map[string]bool     `json:"appliedScopes,omitempty"`
	InstalledWorkshopIDs []string            `json:"installedWorkshopIds,omitempty"`
	WorkshopItemScopes   map[string][]string `json:"workshopItemScopes,omitempty"`
	UpdatedAt            string              `json:"updatedAt,omitempty"`
}

type skinBackupRecord struct {
	TargetID                 string            `json:"targetId"`
	ConfigPath               string            `json:"configPath"`
	Existed                  bool              `json:"existed"`
	BackupFile               string            `json:"backupFile,omitempty"`
	SecondaryPath            string            `json:"secondaryPath,omitempty"`
	SecondaryExisted         bool              `json:"secondaryExisted,omitempty"`
	SecondaryBackupFile      string            `json:"secondaryBackupFile,omitempty"`
	OrigTheme                string            `json:"origTheme,omitempty"`
	OrigHadTheme             bool              `json:"origHadTheme,omitempty"`
	OrigPreset               string            `json:"origPreset,omitempty"`
	OrigHadPreset            bool              `json:"origHadPreset,omitempty"`
	OrigDarkPreset           string            `json:"origDarkPreset,omitempty"`
	OrigHadDarkPreset        bool              `json:"origHadDarkPreset,omitempty"`
	OrigSplashPreset         string            `json:"origSplashPreset,omitempty"`
	OrigHadSplashPreset      bool              `json:"origHadSplashPreset,omitempty"`
	OrigThemeVarsRaw         string            `json:"origThemeVarsRaw,omitempty"`
	OrigHadThemeVars         bool              `json:"origHadThemeVars,omitempty"`
	OrigDarkThemeVarsRaw     string            `json:"origDarkThemeVarsRaw,omitempty"`
	OrigHadDarkThemeVars     bool              `json:"origDarkThemeVarsRawPresent,omitempty"`
	OrigSplashRaw            string            `json:"origSplashRaw,omitempty"`
	OrigHadSplash            bool              `json:"origHadSplash,omitempty"`
	OrigBootSplashRaw        string            `json:"origBootSplashRaw,omitempty"`
	OrigHadBootSplash        bool              `json:"origHadBootSplash,omitempty"`
	OrigHadEnabled           bool              `json:"origHadEnabled,omitempty"`
	OrigHadModules           bool              `json:"origHadModules,omitempty"`
	OrigMascotPetRaw         string            `json:"origMascotPetRaw,omitempty"`
	OrigHadMascotPet         bool              `json:"origHadMascotPet,omitempty"`
	OrigMascotMemberRaw      string            `json:"origMascotMemberRaw,omitempty"`
	OrigHadMascotMember      bool              `json:"origHadMascotMember,omitempty"`
	OrigMascotQuickSwitchRaw string            `json:"origMascotQuickSwitchRaw,omitempty"`
	OrigHadMascotQuickSwitch bool              `json:"origHadMascotQuickSwitch,omitempty"`
	OrigMascotHoverBarRaw    string            `json:"origMascotHoverBarRaw,omitempty"`
	OrigHadMascotHoverBar    bool              `json:"origHadMascotHoverBar,omitempty"`
	OrigMascotBubbleRaw      string            `json:"origMascotBubbleRaw,omitempty"`
	OrigHadMascotBubble      bool              `json:"origHadMascotBubble,omitempty"`
	OrigMascotSizeRaw        string            `json:"origMascotSizeRaw,omitempty"`
	OrigHadMascotSize        bool              `json:"origHadMascotSize,omitempty"`
	OrigOMPPaletteRaw        string            `json:"origOmpPaletteRaw,omitempty"`
	OrigHadOMPPalette        bool              `json:"origHadOmpPalette,omitempty"`
	RecordedOrigFields       map[string]bool   `json:"recordedOrigFields,omitempty"`
	OrigPresentFields        map[string]bool   `json:"origPresentFields,omitempty"`
	OrigRawFields            map[string]string `json:"origRawFields,omitempty"`
	AppliedScopes            map[string]bool   `json:"appliedScopes,omitempty"`
	SecondaryLastSHA256      string            `json:"secondaryLastSha256,omitempty"`
	LastWrittenSHA256        string            `json:"lastWrittenSha256,omitempty"`
	CreatedFiles             []string          `json:"createdFiles,omitempty"`
	ElectronBackupPath       string            `json:"electronBackupPath,omitempty"`
	ElectronTargetPath       string            `json:"electronTargetPath,omitempty"`
	SavedAt                  string            `json:"savedAt"`
}

type skinBackupManifest struct {
	Records map[string]skinBackupRecord `json:"records"`
}

func skinDataRootDir() string {
	base := strings.TrimSpace(appData())
	if base == "" {
		if runtime.GOOS == "windows" {
			base = filepath.Join(homeDir(), "AppData", "Roaming")
		} else {
			base = filepath.Join(homeDir(), ".config")
		}
	}
	return filepath.Join(base, appName)
}

func skinStateFilePath() string {
	return filepath.Join(skinDataRootDir(), "skin-state.json")
}

func skinBackupsDir() string {
	return filepath.Join(skinDataRootDir(), "skin-backups")
}

func skinManifestPath() string {
	return filepath.Join(skinBackupsDir(), "manifest.json")
}

func loadSkinPersistedState() skinPersistedState {
	var st skinPersistedState
	if b, err := os.ReadFile(skinStateFilePath()); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	if st.AppliedTargets == nil {
		st.AppliedTargets = map[string]string{}
	}
	if st.AppliedScopes == nil {
		st.AppliedScopes = map[string]bool{}
	}
	if st.WorkshopItemScopes == nil {
		st.WorkshopItemScopes = map[string][]string{}
	}
	return st
}

func saveSkinPersistedState(st skinPersistedState) error {
	st.UpdatedAt = time.Now().Format(time.RFC3339)
	b, err := marshalJSONPrettyNoEscape(st)
	if err != nil {
		return err
	}
	return atomicWriteFile(skinStateFilePath(), b, 0o600)
}

func loadSkinBackupManifest() skinBackupManifest {
	var m skinBackupManifest
	if b, err := os.ReadFile(skinManifestPath()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	if m.Records == nil {
		m.Records = map[string]skinBackupRecord{}
	}
	return m
}

func saveSkinBackupManifest(m skinBackupManifest) error {
	if m.Records == nil {
		m.Records = map[string]skinBackupRecord{}
	}
	b, err := marshalJSONPrettyNoEscape(m)
	if err != nil {
		return err
	}
	return atomicWriteFile(skinManifestPath(), b, 0o600)
}

func skinSHA256Bytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func skinSHA256File(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return skinSHA256Bytes(b)
}

func appendUniqueString(list []string, item string) []string {
	if strings.TrimSpace(item) == "" {
		return list
	}
	for _, x := range list {
		if x == item {
			return list
		}
	}
	return append(list, item)
}

func ensureSkinConfigBackup(mf *skinBackupManifest, targetID, cfgPath string) (skinBackupRecord, error) {
	if rec, ok := mf.Records[targetID]; ok {
		if rec.ConfigPath == "" {
			rec.ConfigPath = cfgPath
		}
		return rec, nil
	}
	rec := skinBackupRecord{
		TargetID:   targetID,
		ConfigPath: cfgPath,
		SavedAt:    time.Now().Format(time.RFC3339),
	}
	if cfgPath != "" && exists(cfgPath) {
		raw, err := os.ReadFile(cfgPath)
		if err != nil {
			return rec, err
		}
		if err := os.MkdirAll(skinBackupsDir(), 0o700); err != nil {
			return rec, err
		}
		bakFile := filepath.Join(skinBackupsDir(), targetID+"_"+filepath.Base(cfgPath)+".orig")
		if err := atomicWriteFile(bakFile, raw, 0o600); err != nil {
			return rec, err
		}
		rec.Existed = true
		rec.BackupFile = bakFile
	}
	mf.Records[targetID] = rec
	return rec, nil
}

func ensureSkinSecondaryBackup(rec *skinBackupRecord, targetID, secPath string) error {
	if rec.SecondaryPath != "" {
		return nil
	}
	rec.SecondaryPath = secPath
	if secPath != "" && exists(secPath) {
		raw, err := os.ReadFile(secPath)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(skinBackupsDir(), 0o700); err != nil {
			return err
		}
		bakFile := filepath.Join(skinBackupsDir(), targetID+"_sec_"+filepath.Base(secPath)+".orig")
		if err := atomicWriteFile(bakFile, raw, 0o600); err != nil {
			return err
		}
		rec.SecondaryExisted = true
		rec.SecondaryBackupFile = bakFile
	}
	return nil
}

// ---------- 4. 保注释、保未知字段 JSON / JSONC 顶层局部编辑器 ----------

type skinJSONCProp struct {
	keyStart int
	keyEnd   int
	key      string
	colonIdx int
	valStart int
	valEnd   int
	hasComma bool
	commaIdx int
}

func skinJSONCSkipWSAndComments(s string, i int) int {
	n := len(s)
	for i < n {
		c := s[i]
		if c == ' ' || c == '\t' || c == '\r' || c == '\n' {
			i++
			continue
		}
		if c == '/' && i+1 < n {
			if s[i+1] == '/' {
				i += 2
				for i < n && s[i] != '\n' {
					i++
				}
				continue
			}
			if s[i+1] == '*' {
				i += 2
				for i+1 < n && !(s[i] == '*' && s[i+1] == '/') {
					i++
				}
				if i+1 < n {
					i += 2
				} else {
					i = n
				}
				continue
			}
		}
		break
	}
	return i
}

func skinJSONCScanString(s string, i int) (decoded string, endIdx int, ok bool) {
	if i >= len(s) || s[i] != '"' {
		return "", 0, false
	}
	j := i + 1
	for j < len(s) {
		if s[j] == '\\' {
			j += 2
			continue
		}
		if s[j] == '"' {
			endIdx = j + 1
			if err := json.Unmarshal([]byte(s[i:endIdx]), &decoded); err != nil {
				decoded = s[i+1 : j]
			}
			return decoded, endIdx, true
		}
		j++
	}
	return "", 0, false
}

func skinJSONCScanValueEnd(s string, i int) (int, bool) {
	i = skinJSONCSkipWSAndComments(s, i)
	if i >= len(s) {
		return 0, false
	}
	switch s[i] {
	case '"':
		_, end, ok := skinJSONCScanString(s, i)
		return end, ok
	case '{', '[':
		depth := 1
		j := i + 1
		for j < len(s) && depth > 0 {
			if s[j] == '"' {
				_, end, ok := skinJSONCScanString(s, j)
				if !ok {
					return 0, false
				}
				j = end
				continue
			}
			if s[j] == '/' && j+1 < len(s) && (s[j+1] == '/' || s[j+1] == '*') {
				j = skinJSONCSkipWSAndComments(s, j)
				continue
			}
			if s[j] == '{' || s[j] == '[' {
				depth++
			} else if s[j] == '}' || s[j] == ']' {
				depth--
			}
			j++
		}
		return j, depth == 0
	default:
		j := i
		for j < len(s) {
			c := s[j]
			if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == ',' || c == '}' || c == ']' {
				break
			}
			if c == '/' && j+1 < len(s) && (s[j+1] == '/' || s[j+1] == '*') {
				break
			}
			j++
		}
		return j, j > i
	}
}

// skinNormalizeJSONCToJSON 剥离 JSONC 行/块注释与尾随逗号以便解析数组子结构，不影响原文件其余部分注释。
func skinNormalizeJSONCToJSON(s string) string {
	s = strings.TrimPrefix(s, "\xEF\xBB\xBF")
	var b strings.Builder
	b.Grow(len(s))
	n := len(s)
	for i := 0; i < n; {
		if s[i] == '"' {
			_, end, ok := skinJSONCScanString(s, i)
			if !ok {
				b.WriteByte(s[i])
				i++
				continue
			}
			b.WriteString(s[i:end])
			i = end
			continue
		}
		if s[i] == '/' && i+1 < n {
			if s[i+1] == '/' {
				i += 2
				for i < n && s[i] != '\n' {
					i++
				}
				continue
			}
			if s[i+1] == '*' {
				i += 2
				for i+1 < n && !(s[i] == '*' && s[i+1] == '/') {
					i++
				}
				if i+1 < n {
					i += 2
				} else {
					i = n
				}
				continue
			}
		}
		b.WriteByte(s[i])
		i++
	}
	noComm := b.String()
	var out strings.Builder
	out.Grow(len(noComm))
	for i := 0; i < len(noComm); {
		if noComm[i] == '"' {
			_, end, ok := skinJSONCScanString(noComm, i)
			if ok {
				out.WriteString(noComm[i:end])
				i = end
				continue
			}
		}
		if noComm[i] == ',' {
			j := i + 1
			for j < len(noComm) && (noComm[j] == ' ' || noComm[j] == '\t' || noComm[j] == '\r' || noComm[j] == '\n') {
				j++
			}
			if j < len(noComm) && (noComm[j] == '}' || noComm[j] == ']') {
				i++
				continue
			}
		}
		out.WriteByte(noComm[i])
		i++
	}
	return out.String()
}

func skinJSONCParseObject(s string) (openBrace, closeBrace int, props []skinJSONCProp, err error) {
	i := skinJSONCSkipWSAndComments(s, 0)
	if i >= len(s) || s[i] != '{' {
		return 0, 0, nil, fmt.Errorf("JSON/JSONC 根节点不是对象")
	}
	openBrace = i
	i++
	for {
		i = skinJSONCSkipWSAndComments(s, i)
		if i >= len(s) {
			return 0, 0, nil, fmt.Errorf("JSON/JSONC 对象缺少闭合大括号")
		}
		if s[i] == '}' {
			closeBrace = i
			return openBrace, closeBrace, props, nil
		}
		if s[i] != '"' {
			return 0, 0, nil, fmt.Errorf("JSON/JSONC 键名格式非法")
		}
		keyStart := i
		keyName, keyEnd, ok := skinJSONCScanString(s, i)
		if !ok {
			return 0, 0, nil, fmt.Errorf("JSON/JSONC 键名未闭合")
		}
		colon := skinJSONCSkipWSAndComments(s, keyEnd)
		if colon >= len(s) || s[colon] != ':' {
			return 0, 0, nil, fmt.Errorf("JSON/JSONC 缺少冒号")
		}
		valStart := skinJSONCSkipWSAndComments(s, colon+1)
		valEnd, ok := skinJSONCScanValueEnd(s, valStart)
		if !ok {
			return 0, 0, nil, fmt.Errorf("JSON/JSONC 属性值非法 (%s)", keyName)
		}
		p := skinJSONCProp{
			keyStart: keyStart,
			keyEnd:   keyEnd,
			key:      keyName,
			colonIdx: colon,
			valStart: valStart,
			valEnd:   valEnd,
		}
		after := skinJSONCSkipWSAndComments(s, valEnd)
		if after < len(s) && s[after] == ',' {
			p.hasComma = true
			p.commaIdx = after
			i = after + 1
		} else {
			i = after
		}
		props = append(props, p)
	}
}

func skinJSONCDetectIndent(s string, pos int, fallback string) string {
	lineStart := strings.LastIndexByte(s[:pos], '\n')
	if lineStart < 0 {
		return fallback
	}
	prefix := s[lineStart+1 : pos]
	for i := 0; i < len(prefix); i++ {
		if prefix[i] != ' ' && prefix[i] != '\t' {
			return fallback
		}
	}
	if prefix == "" {
		return fallback
	}
	return prefix
}

func skinJSONCGetRawField(content, key string) (string, bool) {
	clean := strings.TrimPrefix(content, "\xEF\xBB\xBF")
	if strings.TrimSpace(clean) == "" {
		return "", false
	}
	_, _, props, err := skinJSONCParseObject(clean)
	if err != nil {
		return "", false
	}
	for _, p := range props {
		if p.key == key {
			return clean[p.valStart:p.valEnd], true
		}
	}
	return "", false
}

func skinJSONCGetStringField(content, key string) (string, bool) {
	raw, ok := skinJSONCGetRawField(content, key)
	if !ok {
		return "", false
	}
	var val string
	if err := json.Unmarshal([]byte(raw), &val); err != nil {
		return "", false
	}
	return val, true
}

func skinMarshalInlineValue(v any, indent string) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if indent != "" {
		enc.SetIndent(indent, "  ")
	}
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

func skinJSONCSetRawField(content, key, rawValJSON, defaultIndent string) (string, error) {
	hasBOM := strings.HasPrefix(content, "\xEF\xBB\xBF")
	s := strings.TrimPrefix(content, "\xEF\xBB\xBF")
	nl := "\n"
	if strings.Contains(s, "\r\n") {
		nl = "\r\n"
	}
	if strings.TrimSpace(s) == "" {
		s = "{}" + nl
	}
	openBrace, closeBrace, props, err := skinJSONCParseObject(s)
	if err != nil {
		return "", err
	}
	for _, p := range props {
		if p.key == key {
			out := s[:p.valStart] + rawValJSON + s[p.valEnd:]
			if hasBOM {
				out = "\xEF\xBB\xBF" + out
			}
			return out, nil
		}
	}

	keyBytes, _ := json.Marshal(key)
	keyLit := string(keyBytes)
	if defaultIndent == "" {
		defaultIndent = "  "
	}

	var out string
	if len(props) == 0 {
		inner := s[openBrace+1 : closeBrace]
		closeIndent := strings.TrimSuffix(defaultIndent, "  ")
		if strings.TrimSpace(inner) == "" {
			out = s[:openBrace+1] + nl + defaultIndent + keyLit + ": " + rawValJSON + nl + closeIndent + s[closeBrace:]
		} else {
			trimmedRight := strings.TrimRight(inner, " \t\r\n")
			out = s[:openBrace+1] + trimmedRight + nl + defaultIndent + keyLit + ": " + rawValJSON + nl + closeIndent + s[closeBrace:]
		}
	} else {
		last := props[len(props)-1]
		indent := skinJSONCDetectIndent(s, last.keyStart, defaultIndent)
		closeIndent := ""
		if lineStart := strings.LastIndexByte(s[:closeBrace], '\n'); lineStart >= 0 {
			cand := s[lineStart+1 : closeBrace]
			if strings.Trim(cand, " \t") == "" {
				closeIndent = cand
			}
		}
		entry := indent + keyLit + ": " + rawValJSON
		if last.hasComma {
			beforeClose := strings.TrimRight(s[:closeBrace], " \t")
			if !strings.HasSuffix(beforeClose, "\n") {
				beforeClose += nl
			}
			out = beforeClose + entry + nl + closeIndent + s[closeBrace:]
		} else {
			tail := s[last.valEnd:closeBrace]
			tailTrimRight := strings.TrimRight(tail, " \t")
			if !strings.HasSuffix(tailTrimRight, "\n") {
				tailTrimRight += nl
			}
			out = s[:last.valEnd] + "," + tailTrimRight + entry + nl + closeIndent + s[closeBrace:]
		}
	}
	if hasBOM {
		out = "\xEF\xBB\xBF" + out
	}
	return out, nil
}

func skinJSONCSetField(content, key string, val any, defaultIndent string) (string, error) {
	if defaultIndent == "" {
		defaultIndent = "  "
	}
	raw, err := skinMarshalInlineValue(val, defaultIndent)
	if err != nil {
		return "", err
	}
	return skinJSONCSetRawField(content, key, raw, defaultIndent)
}

func skinJSONCDeleteField(content, key string) (string, error) {
	hasBOM := strings.HasPrefix(content, "\xEF\xBB\xBF")
	s := strings.TrimPrefix(content, "\xEF\xBB\xBF")
	if strings.TrimSpace(s) == "" {
		return content, nil
	}
	_, _, props, err := skinJSONCParseObject(s)
	if err != nil {
		return "", err
	}
	idx := -1
	for i, p := range props {
		if p.key == key {
			idx = i
			break
		}
	}
	if idx < 0 {
		return content, nil
	}
	target := props[idx]
	delStart := target.keyStart
	if lineStart := strings.LastIndexByte(s[:delStart], '\n'); lineStart >= 0 {
		if strings.Trim(s[lineStart+1:delStart], " \t") == "" {
			delStart = lineStart
		}
	}
	delEnd := target.valEnd
	if target.hasComma {
		delEnd = target.commaIdx + 1
	} else if idx > 0 && props[idx-1].hasComma {
		prevComma := props[idx-1].commaIdx
		s = s[:prevComma] + s[prevComma+1:]
		delStart--
		delEnd--
	}
	for delEnd < len(s) && (s[delEnd] == ' ' || s[delEnd] == '\t') {
		delEnd++
	}
	out := s[:delStart] + s[delEnd:]
	if hasBOM {
		out = "\xEF\xBB\xBF" + out
	}
	return out, nil
}

// ---------- 5. 各客户端主题与 DIY 样式生成器 (OpenCode / Pi / WT / Codex / AG / CSS) ----------

func buildOpenCodeThemeJSON(p craftSkinPack, diy skinDIYConfig) ([]byte, error) {
	themeName := "ohlao-" + p.ID
	defs := map[string]any{
		"bg":          p.Background,
		"surface":     p.Surface,
		"card":        p.Card,
		"fg":          p.Foreground,
		"muted":       p.Muted,
		"primary":     p.Accent,
		"secondary":   p.Secondary,
		"border":      p.Border,
		"selection":   p.SelectionBg,
		"success":     p.Success,
		"warning":     p.Warning,
		"error":       p.Error,
		"synComment":  p.Syntax.Comment,
		"synKeyword":  p.Syntax.Keyword,
		"synString":   p.Syntax.String,
		"synNumber":   p.Syntax.Number,
		"synFunction": p.Syntax.Function,
		"synType":     p.Syntax.Type,
		"synVariable": p.Syntax.Variable,
		"synConstant": p.Syntax.Constant,
		"synOperator": p.Syntax.Operator,
		"synPunct":    p.Syntax.Punctuation,
		"synTag":      p.Syntax.Tag,
		"synProperty": p.Syntax.Property,
	}
	if diy.FontFamily != "" {
		defs["ohlaoFontFamily"] = diy.FontFamily
	}
	doc := map[string]any{
		"$schema": "https://opencode.ai/theme.json",
		"defs":    defs,
		"theme": map[string]any{
			"name":                    themeName,
			"primary":                 "primary",
			"secondary":               "secondary",
			"accent":                  "primary",
			"error":                   "error",
			"warning":                 "warning",
			"success":                 "success",
			"info":                    "secondary",
			"text":                    "fg",
			"textMuted":               "muted",
			"background":              "bg",
			"backgroundPanel":         "surface",
			"backgroundElement":       "card",
			"border":                  "border",
			"borderActive":            "primary",
			"borderSubtle":            "border",
			"diffAdded":               p.Syntax.DiffAdded,
			"diffRemoved":             p.Syntax.DiffRemoved,
			"diffContext":             "muted",
			"diffHunkHeader":          "secondary",
			"diffHighlightAdded":      p.Syntax.DiffAdded,
			"diffHighlightRemoved":    p.Syntax.DiffRemoved,
			"diffAddedBg":             "surface",
			"diffRemovedBg":           "surface",
			"diffContextBg":           "bg",
			"diffLineNumber":          "muted",
			"diffAddedLineNumberBg":   "surface",
			"diffRemovedLineNumberBg": "surface",
			"markdownText":            "fg",
			"markdownHeading":         "primary",
			"markdownLink":            "secondary",
			"markdownLinkText":        "primary",
			"markdownCode":            "synFunction",
			"markdownBlockQuote":      "muted",
			"markdownEmph":            "synKeyword",
			"markdownStrong":          "fg",
			"markdownHorizontalRule":  "border",
			"markdownListItem":        "primary",
			"markdownListEnumeration": "secondary",
			"markdownImage":           "secondary",
			"markdownImageText":       "muted",
			"markdownCodeBlock":       "fg",
			"syntaxComment":           "synComment",
			"syntaxKeyword":           "synKeyword",
			"syntaxFunction":          "synFunction",
			"syntaxVariable":          "synVariable",
			"syntaxString":            "synString",
			"syntaxNumber":            "synNumber",
			"syntaxType":              "synType",
			"syntaxOperator":          "synOperator",
			"syntaxPunctuation":       "synPunct",
		},
	}
	return marshalJSONPrettyNoEscape(doc)
}

func buildPiThemeJSON(p craftSkinPack) ([]byte, error) {
	themeName := "ohlao-" + p.ID
	doc := map[string]any{
		"$schema": "https://pi.dev/schemas/theme.schema.json",
		"name":    themeName,
		"vars": map[string]any{
			"bg":        p.Background,
			"surface":   p.Surface,
			"card":      p.Card,
			"fg":        p.Foreground,
			"muted":     p.Muted,
			"primary":   p.Accent,
			"secondary": p.Secondary,
			"border":    p.Border,
			"selection": p.SelectionBg,
			"success":   p.Success,
			"warning":   p.Warning,
			"error":     p.Error,
		},
		"colors": map[string]any{
			"accent":             "primary",
			"border":             "border",
			"borderAccent":       "primary",
			"borderMuted":        "border",
			"success":            "success",
			"error":              "error",
			"warning":            "warning",
			"muted":              "muted",
			"dim":                "muted",
			"text":               "fg",
			"thinkingText":       "muted",
			"selectedBg":         "selection",
			"userMessageBg":      "surface",
			"userMessageText":    "fg",
			"customMessageBg":    "card",
			"customMessageText":  "fg",
			"customMessageLabel": "primary",
			"toolPendingBg":      "surface",
			"toolSuccessBg":      "surface",
			"toolErrorBg":        "surface",
			"toolTitle":          "primary",
			"toolOutput":         "fg",
			"mdHeading":          "primary",
			"mdLink":             "secondary",
			"mdLinkUrl":          "muted",
			"mdCode":             p.Syntax.Function,
			"mdCodeBlock":        "fg",
			"mdCodeBlockBorder":  "border",
			"mdQuote":            "muted",
			"mdQuoteBorder":      "border",
			"mdHr":               "border",
			"mdListBullet":       "primary",
			"toolDiffAdded":      p.Syntax.DiffAdded,
			"toolDiffRemoved":    p.Syntax.DiffRemoved,
			"toolDiffContext":    "muted",
			"syntaxComment":      p.Syntax.Comment,
			"syntaxKeyword":      p.Syntax.Keyword,
			"syntaxFunction":     p.Syntax.Function,
			"syntaxVariable":     p.Syntax.Variable,
			"syntaxString":       p.Syntax.String,
			"syntaxNumber":       p.Syntax.Number,
			"syntaxType":         p.Syntax.Type,
			"syntaxOperator":     p.Syntax.Operator,
			"syntaxPunctuation":  p.Syntax.Punctuation,
			"thinkingOff":        "muted",
			"thinkingMinimal":    "secondary",
			"thinkingLow":        "secondary",
			"thinkingMedium":     "primary",
			"thinkingHigh":       p.Syntax.Type,
			"thinkingXhigh":      "warning",
			"bashMode":           "primary",
		},
	}
	return marshalJSONPrettyNoEscape(doc)
}

func buildWindowsTerminalSchemeObject(p craftSkinPack) map[string]any {
	return map[string]any{
		"name":                "OHLAO Craft - " + p.Name,
		"background":          p.Background,
		"foreground":          p.Foreground,
		"cursorColor":         p.Accent,
		"selectionBackground": p.SelectionBg,
		"black":               p.ANSI.Black,
		"red":                 p.ANSI.Red,
		"green":               p.ANSI.Green,
		"yellow":              p.ANSI.Yellow,
		"blue":                p.ANSI.Blue,
		"purple":              p.ANSI.Magenta,
		"cyan":                p.ANSI.Cyan,
		"white":               p.ANSI.White,
		"brightBlack":         p.ANSI.BrightBlack,
		"brightRed":           p.ANSI.BrightRed,
		"brightGreen":         p.ANSI.BrightGreen,
		"brightYellow":        p.ANSI.BrightYellow,
		"brightBlue":          p.ANSI.BrightBlue,
		"brightPurple":        p.ANSI.BrightMagenta,
		"brightCyan":          p.ANSI.BrightCyan,
		"brightWhite":         p.ANSI.BrightWhite,
	}
}

func buildGeminiCustomThemeObject(p craftSkinPack) map[string]any {
	themeName := "ohlao-" + p.ID
	return map[string]any{
		"name":           themeName,
		"type":           "custom",
		"Background":     p.Background,
		"Foreground":     p.Foreground,
		"LightBlue":      p.Secondary,
		"AccentBlue":     p.Accent,
		"AccentPurple":   p.Syntax.Type,
		"AccentCyan":     p.Syntax.Property,
		"AccentGreen":    p.Success,
		"AccentYellow":   p.Warning,
		"AccentRed":      p.Error,
		"Comment":        p.Syntax.Comment,
		"Gray":           p.Muted,
		"DiffAdded":      p.Syntax.DiffAdded,
		"DiffRemoved":    p.Syntax.DiffRemoved,
		"DiffModified":   p.Secondary,
		"GradientColors": []string{p.Accent, p.Secondary, p.Syntax.Type},
	}
}

func buildAntigravityThemeVars(p craftSkinPack, diy skinDIYConfig) map[string]string {
	vars := map[string]string{
		"--background":         p.Background,
		"--content":            p.Background,
		"--foreground":         p.Foreground,
		"--sidebar":            p.Surface,
		"--card":               p.Card,
		"--primary":            p.Accent,
		"--primary-foreground": p.AccentForeground,
		"--accent":             p.Accent,
		"--border":             p.Border,
		"--card-border":        p.Border,
		"--muted-foreground":   p.Muted,
		"--syntax-comment":     p.Syntax.Comment,
		"--syntax-keyword":     p.Syntax.Keyword,
		"--syntax-string":      p.Syntax.String,
		"--syntax-number":      p.Syntax.Number,
		"--syntax-function":    p.Syntax.Function,
		"--syntax-variable":    p.Syntax.Variable,
		"--syntax-constant":    p.Syntax.Constant,
		"--syntax-operator":    p.Syntax.Operator,
		"--syntax-punctuation": p.Syntax.Punctuation,
		"--syntax-tag":         p.Syntax.Tag,
		"--syntax-property":    p.Syntax.Property,
	}
	if diy.FontFamily != "" {
		vars["--editor-font-family"] = fmt.Sprintf("'%s', ui-monospace, Consolas, monospace", diy.FontFamily)
		vars["--font-mono"] = vars["--editor-font-family"]
	}
	if diy.FontSize >= 12 && diy.FontSize <= 18 {
		vars["--ag-chat-font-size"] = fmt.Sprintf("%dpx", diy.FontSize)
	}
	return vars
}

func buildCodexTmThemeXML(p craftSkinPack) []byte {
	themeName := "ohlao-" + p.ID
	xml := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>name</key>
  <string>%s (%s)</string>
  <key>settings</key>
  <array>
    <dict>
      <key>settings</key>
      <dict>
        <key>background</key><string>%s</string>
        <key>foreground</key><string>%s</string>
        <key>caret</key><string>%s</string>
        <key>selection</key><string>%s</string>
        <key>lineHighlight</key><string>%s</string>
      </dict>
    </dict>
    <dict><key>name</key><string>Comment</string><key>scope</key><string>comment</string><key>settings</key><dict><key>foreground</key><string>%s</string></dict></dict>
    <dict><key>name</key><string>Keyword</string><key>scope</key><string>keyword, storage</string><key>settings</key><dict><key>foreground</key><string>%s</string></dict></dict>
    <dict><key>name</key><string>String</string><key>scope</key><string>string</string><key>settings</key><dict><key>foreground</key><string>%s</string></dict></dict>
    <dict><key>name</key><string>Number</string><key>scope</key><string>constant.numeric</string><key>settings</key><dict><key>foreground</key><string>%s</string></dict></dict>
    <dict><key>name</key><string>Function</string><key>scope</key><string>entity.name.function, support.function</string><key>settings</key><dict><key>foreground</key><string>%s</string></dict></dict>
    <dict><key>name</key><string>Type</string><key>scope</key><string>entity.name.type, entity.name.class, support.type</string><key>settings</key><dict><key>foreground</key><string>%s</string></dict></dict>
    <dict><key>name</key><string>Variable</string><key>scope</key><string>variable</string><key>settings</key><dict><key>foreground</key><string>%s</string></dict></dict>
  </array>
</dict>
</plist>
`, themeName, p.Name, p.Background, p.Foreground, p.Accent, p.SelectionBg, p.Surface,
		p.Syntax.Comment, p.Syntax.Keyword, p.Syntax.String, p.Syntax.Number,
		p.Syntax.Function, p.Syntax.Type, p.Syntax.Variable)
	return []byte(xml)
}

const (
	skinCSSMarkerStart = "/* __OHLAO_CRAFT_SKIN_START__ */"
	skinCSSMarkerEnd   = "/* __OHLAO_CRAFT_SKIN_END__ */"
)

func wallpaperURLForCSS(raw string) string {
	clean := sanitizeSkinWallpaperURL(raw)
	if clean == "" {
		return ""
	}
	low := strings.ToLower(clean)
	if strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "file://") {
		return clean
	}
	slash := filepath.ToSlash(clean)
	if !strings.HasPrefix(slash, "/") {
		slash = "/" + slash
	}
	return "file://" + slash
}

func buildElectronCraftCSSBlock(p craftSkinPack, diy skinDIYConfig) string {
	return strings.TrimSuffix(injectOrReplaceScopedSkinCSS("", p, diy, allSkinScopeSet()), "\n")
}

func injectOrReplaceSkinCSS(orig string, p craftSkinPack, diy skinDIYConfig) string {
	return injectOrReplaceScopedSkinCSS(orig, p, diy, allSkinScopeSet())
}

func stripSkinCSSBlock(s string) string {
	for {
		start := strings.Index(s, skinCSSMarkerStart)
		if start < 0 {
			break
		}
		end := strings.Index(s[start:], skinCSSMarkerEnd)
		if end < 0 {
			s = s[:start]
			break
		}
		endPos := start + end + len(skinCSSMarkerEnd)
		for endPos < len(s) && (s[endPos] == '\r' || s[endPos] == '\n') {
			endPos++
		}
		for start > 0 && (s[start-1] == '\r' || s[start-1] == '\n') {
			start--
		}
		if start > 0 {
			s = s[:start] + "\n" + s[endPos:]
		} else {
			s = s[endPos:]
		}
	}
	return s
}

func diyHasCustomDesktopEffects(diy skinDIYConfig) bool {
	return diy.FontFamily != "" ||
		(diy.FontSize > 0 && diy.FontSize != 14) ||
		!diy.FontLigatures ||
		(diy.BorderRadius > 0 && diy.BorderRadius != 10) ||
		(diy.GlassBlur > 0 && diy.GlassBlur != 12) ||
		(diy.BgOpacity > 0 && diy.BgOpacity < 100) ||
		diy.WallpaperPreset != "" ||
		diy.WallpaperURL != "" ||
		diy.SmoothCursor ||
		diy.WindowAcrylic ||
		diy.RetroCRT ||
		diy.CustomCSS != ""
}

// ---------- 6. Windows Terminal settings.json 无损合并与还原 ----------

func detectWindowsTerminalSettingsPath() string {
	if custom := strings.TrimSpace(os.Getenv("AG_SKIN_WT_SETTINGS")); custom != "" {
		return custom
	}
	lad := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if lad == "" {
		return ""
	}
	if matches, _ := filepath.Glob(filepath.Join(lad, "Packages", "Microsoft.WindowsTerminal*", "LocalState", "settings.json")); len(matches) > 0 {
		sort.Strings(matches)
		return matches[0]
	}
	unpackaged := filepath.Join(lad, "Microsoft", "Windows Terminal", "settings.json")
	if exists(unpackaged) || exists(filepath.Dir(unpackaged)) {
		return unpackaged
	}
	return ""
}

func extractWindowsTerminalColorScheme(content string) (string, bool) {
	profRaw, ok := skinJSONCGetRawField(content, "profiles")
	if !ok {
		return "", false
	}
	defRaw, ok := skinJSONCGetRawField(profRaw, "defaults")
	if !ok {
		return "", false
	}
	return skinJSONCGetStringField(defRaw, "colorScheme")
}

func patchWindowsTerminalSettingsJSONC(raw string, pack craftSkinPack, diy skinDIYConfig) (string, error) {
	schemeObj := buildWindowsTerminalSchemeObject(pack)
	schemeName, _ := schemeObj["name"].(string)

	var schemes []any
	if schemesRaw, ok := skinJSONCGetRawField(raw, "schemes"); ok && strings.TrimSpace(schemesRaw) != "" {
		cleanArr := skinNormalizeJSONCToJSON(schemesRaw)
		var parsed []any
		if err := json.Unmarshal([]byte(cleanArr), &parsed); err == nil {
			for _, item := range parsed {
				if m, okM := item.(map[string]any); okM {
					n, _ := m["name"].(string)
					if strings.HasPrefix(n, "OHLAO Craft - ") {
						continue
					}
				}
				schemes = append(schemes, item)
			}
		}
	}
	schemes = append(schemes, schemeObj)

	schemesJSON, err := skinMarshalInlineValue(schemes, "  ")
	if err != nil {
		return "", err
	}
	next, err := skinJSONCSetRawField(raw, "schemes", schemesJSON, "  ")
	if err != nil {
		return "", err
	}

	profRaw, hasProf := skinJSONCGetRawField(next, "profiles")
	if !hasProf || strings.TrimSpace(profRaw) == "" {
		profRaw = "{}"
	}
	defRaw, hasDef := skinJSONCGetRawField(profRaw, "defaults")
	if !hasDef || strings.TrimSpace(defRaw) == "" {
		defRaw = "{}"
	}
	defRaw, err = skinJSONCSetField(defRaw, "colorScheme", schemeName, "      ")
	if err != nil {
		return "", err
	}
	if diy.FontFamily != "" {
		fontObj := map[string]any{"face": diy.FontFamily}
		if diy.FontSize >= 12 && diy.FontSize <= 18 {
			fontObj["size"] = diy.FontSize
		}
		if updatedDef, ferr := skinJSONCSetField(defRaw, "font", fontObj, "      "); ferr == nil {
			defRaw = updatedDef
		}
	}
	if diy.BgOpacity >= 50 && diy.BgOpacity < 100 {
		if updatedDef, oerr := skinJSONCSetField(defRaw, "opacity", diy.BgOpacity, "      "); oerr == nil {
			defRaw = updatedDef
		}
		if diy.GlassBlur > 0 {
			if updatedDef, aerr := skinJSONCSetField(defRaw, "useAcrylic", true, "      "); aerr == nil {
				defRaw = updatedDef
			}
		}
	}
	profRaw, err = skinJSONCSetRawField(profRaw, "defaults", defRaw, "    ")
	if err != nil {
		return "", err
	}
	return skinJSONCSetRawField(next, "profiles", profRaw, "  ")
}

func revertWindowsTerminalSettingsJSONC(raw string, origScheme string, origHadScheme bool) string {
	next := raw
	if schemesRaw, ok := skinJSONCGetRawField(next, "schemes"); ok && strings.TrimSpace(schemesRaw) != "" {
		cleanArr := skinNormalizeJSONCToJSON(schemesRaw)
		var parsed []any
		if json.Unmarshal([]byte(cleanArr), &parsed) == nil {
			kept := make([]any, 0, len(parsed))
			for _, item := range parsed {
				if m, okM := item.(map[string]any); okM {
					if n, _ := m["name"].(string); strings.HasPrefix(n, "OHLAO Craft - ") {
						continue
					}
				}
				kept = append(kept, item)
			}
			if schemesJSON, err := skinMarshalInlineValue(kept, "  "); err == nil {
				if updated, uerr := skinJSONCSetRawField(next, "schemes", schemesJSON, "  "); uerr == nil {
					next = updated
				}
			}
		}
	}
	if profRaw, ok := skinJSONCGetRawField(next, "profiles"); ok {
		if defRaw, okD := skinJSONCGetRawField(profRaw, "defaults"); okD {
			var err error
			if origHadScheme {
				defRaw, err = skinJSONCSetField(defRaw, "colorScheme", origScheme, "      ")
			} else if cur, _ := skinJSONCGetStringField(defRaw, "colorScheme"); strings.HasPrefix(cur, "OHLAO Craft - ") {
				defRaw, err = skinJSONCDeleteField(defRaw, "colorScheme")
			}
			if err == nil {
				if updatedProf, perr := skinJSONCSetRawField(profRaw, "defaults", defRaw, "    "); perr == nil {
					if updatedRoot, rerr := skinJSONCSetRawField(next, "profiles", updatedProf, "  "); rerr == nil {
						next = updatedRoot
					}
				}
			}
		}
	}
	return next
}

// ---------- 7. Codex TOML `[tui]` 保注释无损编辑器 ----------

var skinTomlThemeLineRe = regexp.MustCompile(`^(\s*)theme\s*=\s*("[^"]*"|'[^']*'|[^\s#]+)(.*)$`)

func isTomlSectionHeader(trim string) bool {
	return strings.HasPrefix(trim, "[") && !strings.HasPrefix(trim, "#")
}

func isTomlTUISectionHeader(trim string) bool {
	if !strings.HasPrefix(trim, "[tui]") {
		return false
	}
	rest := strings.TrimSpace(trim[len("[tui]"):])
	return rest == "" || strings.HasPrefix(rest, "#")
}

func skinExtractCodexTUITheme(content string) (string, bool) {
	norm := strings.ReplaceAll(strings.TrimPrefix(content, "\xEF\xBB\xBF"), "\r\n", "\n")
	inTUI := false
	for _, line := range strings.Split(norm, "\n") {
		trim := strings.TrimSpace(line)
		if isTomlSectionHeader(trim) {
			inTUI = isTomlTUISectionHeader(trim)
			continue
		}
		if !inTUI || trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if m := skinTomlThemeLineRe.FindStringSubmatch(line); len(m) == 4 {
			return strings.Trim(m[2], `"'`), true
		}
	}
	return "", false
}

func skinPatchCodexTUITOML(content, themeVal string) string {
	hasBOM := strings.HasPrefix(content, "\xEF\xBB\xBF")
	raw := strings.TrimPrefix(content, "\xEF\xBB\xBF")
	nl := "\n"
	if strings.Contains(raw, "\r\n") {
		nl = "\r\n"
	}
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	if strings.TrimSpace(norm) == "" {
		out := fmt.Sprintf("[tui]%stheme = %q%s", nl, themeVal, nl)
		if hasBOM {
			out = "\xEF\xBB\xBF" + out
		}
		return out
	}

	lines := strings.Split(norm, "\n")
	hadTrailingNL := false
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		hadTrailingNL = true
		lines = lines[:len(lines)-1]
	}

	tuiIdx := -1
	tuiEnd := len(lines)
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if isTomlSectionHeader(trim) {
			if tuiIdx < 0 && isTomlTUISectionHeader(trim) {
				tuiIdx = i
				continue
			}
			if tuiIdx >= 0 {
				tuiEnd = i
				break
			}
		}
	}

	var outLines []string
	if tuiIdx < 0 {
		outLines = append(outLines, lines...)
		if len(outLines) > 0 && strings.TrimSpace(outLines[len(outLines)-1]) != "" {
			outLines = append(outLines, "")
		}
		outLines = append(outLines, "[tui]", fmt.Sprintf("theme = %q", themeVal))
		hadTrailingNL = true
	} else {
		replaced := false
		for i := tuiIdx + 1; i < tuiEnd; i++ {
			trim := strings.TrimSpace(lines[i])
			if trim == "" || strings.HasPrefix(trim, "#") {
				continue
			}
			if m := skinTomlThemeLineRe.FindStringSubmatch(lines[i]); len(m) == 4 {
				lines[i] = fmt.Sprintf("%stheme = %q%s", m[1], themeVal, m[3])
				replaced = true
				break
			}
		}
		if replaced {
			outLines = lines
		} else {
			outLines = append(outLines, lines[:tuiIdx+1]...)
			outLines = append(outLines, fmt.Sprintf("theme = %q", themeVal))
			outLines = append(outLines, lines[tuiIdx+1:]...)
		}
	}

	res := strings.Join(outLines, nl)
	if hadTrailingNL {
		res += nl
	}
	if hasBOM {
		res = "\xEF\xBB\xBF" + res
	}
	return res
}

func skinRevertCodexTUITOML(content string, origTheme string, origHadTheme bool) string {
	if origHadTheme {
		return skinPatchCodexTUITOML(content, origTheme)
	}
	hasBOM := strings.HasPrefix(content, "\xEF\xBB\xBF")
	raw := strings.TrimPrefix(content, "\xEF\xBB\xBF")
	nl := "\n"
	if strings.Contains(raw, "\r\n") {
		nl = "\r\n"
	}
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	hadTrailingNL := len(lines) > 0 && lines[len(lines)-1] == ""
	if hadTrailingNL {
		lines = lines[:len(lines)-1]
	}

	tuiIdx := -1
	tuiEnd := len(lines)
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if isTomlSectionHeader(trim) {
			if tuiIdx < 0 && isTomlTUISectionHeader(trim) {
				tuiIdx = i
				continue
			}
			if tuiIdx >= 0 {
				tuiEnd = i
				break
			}
		}
	}
	if tuiIdx < 0 {
		return content
	}

	keptTUI := make([]string, 0, tuiEnd-tuiIdx)
	hasNonEmptyInTUI := false
	for i := tuiIdx + 1; i < tuiEnd; i++ {
		trim := strings.TrimSpace(lines[i])
		if trim != "" && !strings.HasPrefix(trim, "#") {
			if m := skinTomlThemeLineRe.FindStringSubmatch(lines[i]); len(m) == 4 {
				val := strings.Trim(m[2], `"'`)
				if strings.HasPrefix(val, "ohlao-") {
					continue
				}
			}
			hasNonEmptyInTUI = true
		} else if strings.HasPrefix(trim, "#") {
			hasNonEmptyInTUI = true
		}
		keptTUI = append(keptTUI, lines[i])
	}

	var outLines []string
	outLines = append(outLines, lines[:tuiIdx]...)
	if hasNonEmptyInTUI {
		outLines = append(outLines, lines[tuiIdx])
		outLines = append(outLines, keptTUI...)
	} else if len(outLines) > 0 && strings.TrimSpace(outLines[len(outLines)-1]) == "" {
		outLines = outLines[:len(outLines)-1]
	}
	outLines = append(outLines, lines[tuiEnd:]...)
	res := strings.Join(outLines, nl)
	if hadTrailingNL && res != "" {
		res += nl
	}
	if hasBOM {
		res = "\xEF\xBB\xBF" + res
	}
	return res
}

// ---------- 7b. 终端提示符配色同步与无损手术还原 (PowerShell / Starship / Oh-My-Posh) ----------

const (
	psPromptMarkerStart       = "# >>> OHLAO-PROMPT-START >>>"
	psPromptMarkerEnd         = "# <<< OHLAO-PROMPT-END <<<"
	ompPromptMarkerStart      = "# >>> OHLAO-OMP-START >>>"
	ompPromptMarkerEnd        = "# <<< OHLAO-OMP-END <<<"
	starshipPromptMarkerStart = "# >>> OHLAO-STARSHIP-START >>>"
	starshipPromptMarkerEnd   = "# <<< OHLAO-STARSHIP-END <<<"
)

var (
	skinStarshipPaletteLineRe = regexp.MustCompile(`^(\s*)palette\s*=\s*("[^"]*"|'[^']*'|[^\s#]+)(.*)$`)
	skinOMPCommandSegRe       = regexp.MustCompile(`(?i)"type"\s*:\s*"command"`)
	skinLookPathFn            = exec.LookPath
)

func setSkinLookPathForTest(fn func(string) (string, error)) func() {
	skinHookMu.Lock()
	prev := skinLookPathFn
	skinLookPathFn = fn
	skinHookMu.Unlock()
	return func() {
		skinHookMu.Lock()
		skinLookPathFn = prev
		skinHookMu.Unlock()
	}
}

func getSkinLookPathFn() func(string) (string, error) {
	skinHookMu.RLock()
	fn := skinLookPathFn
	skinHookMu.RUnlock()
	if fn == nil {
		return exec.LookPath
	}
	return fn
}

func sanitizePromptSafeSlug(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(raw)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), "-_")
	if out == "" {
		return "craft"
	}
	return out
}

func skinHexToRGBInts(rawHex, fallbackHex string) (int, int, int, string) {
	clean := sanitizeSkinHexColor(rawHex)
	if clean == "" {
		clean = sanitizeSkinHexColor(fallbackHex)
	}
	if clean == "" {
		clean = "#38BDF8"
	}
	rv, _ := strconv.ParseInt(clean[1:3], 16, 32)
	gv, _ := strconv.ParseInt(clean[3:5], 16, 32)
	bv, _ := strconv.ParseInt(clean[5:7], 16, 32)
	return int(rv), int(gv), int(bv), clean
}

func isSafeShellLiteralPath(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	return !strings.ContainsAny(p, "'\"`$;&|<>()\r\n\x00")
}

func isPathWithinAllowedRoot(cand, root string) bool {
	if cand == "" || root == "" {
		return false
	}
	cClean := filepath.Clean(cand)
	rClean := filepath.Clean(root)
	if runtime.GOOS == "windows" {
		cClean = strings.ToLower(cClean)
		rClean = strings.ToLower(rClean)
	}
	if cClean == rClean {
		return true
	}
	sep := string(filepath.Separator)
	if !strings.HasSuffix(rClean, sep) {
		rClean += sep
	}
	return strings.HasPrefix(cClean, rClean)
}

// validateSafePromptPath 严格校验终端提示符配置路径，阻断路径穿越(..)、UNC 网络路径、符号链接逃逸与命令注入元字符。
func validateSafePromptPath(rawPath string, allowedExts ...string) (string, error) {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return "", fmt.Errorf("提示符配置路径为空")
	}
	if strings.ContainsAny(trimmed, "\x00\r\n`$;&|<>\"'") {
		return "", fmt.Errorf("提示符路径包含非法控制字符或命令元字符")
	}
	if strings.HasPrefix(trimmed, `\\`) || strings.HasPrefix(trimmed, "//") {
		return "", fmt.Errorf("禁止使用 UNC 网络共享路径作为提示符配置")
	}
	for _, seg := range strings.FieldsFunc(trimmed, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			return "", fmt.Errorf("禁止路径穿越 (..)")
		}
	}
	abs, err := filepath.Abs(filepath.Clean(trimmed))
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(abs, `\\`) {
		return "", fmt.Errorf("禁止访问设备或网络路径")
	}

	if len(allowedExts) > 0 {
		ext := strings.ToLower(filepath.Ext(abs))
		extOK := false
		for _, allow := range allowedExts {
			if ext == strings.ToLower(allow) {
				extOK = true
				break
			}
		}
		if !extOK {
			return "", fmt.Errorf("不支持的提示符配置文件扩展名: %s", ext)
		}
	}

	rawRoots := []string{
		homeDir(),
		appData(),
		os.Getenv("LOCALAPPDATA"),
	}
	allowedRoots := make([]string, 0, len(rawRoots)*2)
	for _, r := range rawRoots {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		if rAbs, aerr := filepath.Abs(filepath.Clean(r)); aerr == nil {
			allowedRoots = append(allowedRoots, rAbs)
			if rReal, rerr := filepath.EvalSymlinks(rAbs); rerr == nil {
				allowedRoots = append(allowedRoots, rReal)
			}
		}
	}

	// 严禁将提示符配置指向系统或用户临时目录（如 /tmp 或 %LOCALAPPDATA%\Temp）；
	// 仅当单元测试将 HOME/USERPROFILE 沙箱置于 os.TempDir() 子目录内时，才按沙箱 HOME 边界精确放行。
	var blockedTempRoots []string
	if sysTmp := strings.TrimSpace(os.TempDir()); sysTmp != "" {
		if tAbs, terr := filepath.Abs(filepath.Clean(sysTmp)); terr == nil {
			homeAbs, _ := filepath.Abs(filepath.Clean(homeDir()))
			if !isPathWithinAllowedRoot(homeAbs, tAbs) {
				blockedTempRoots = append(blockedTempRoots, tAbs)
				if tReal, rerr := filepath.EvalSymlinks(tAbs); rerr == nil {
					blockedTempRoots = append(blockedTempRoots, tReal)
				}
			}
		}
	}

	checkCandidate := func(target string) bool {
		for _, bt := range blockedTempRoots {
			if isPathWithinAllowedRoot(target, bt) {
				return false
			}
		}
		for _, root := range allowedRoots {
			if isPathWithinAllowedRoot(target, root) {
				return true
			}
		}
		return false
	}
	if !checkCandidate(abs) {
		return "", fmt.Errorf("路径超出当前用户安全配置目录范围: %s", abs)
	}

	// 向上查找最深已存在祖先目录并解析符号链接，防止目录级软链接越界写入系统区
	anc := abs
	var relParts []string
	for {
		if _, stErr := os.Lstat(anc); stErr == nil {
			break
		}
		parent := filepath.Dir(anc)
		if parent == anc {
			break
		}
		relParts = append([]string{filepath.Base(anc)}, relParts...)
		anc = parent
	}
	if realAnc, evalErr := filepath.EvalSymlinks(anc); evalErr == nil {
		realFull := realAnc
		if len(relParts) > 0 {
			realFull = filepath.Join(append([]string{realAnc}, relParts...)...)
		}
		if !checkCandidate(realFull) {
			return "", fmt.Errorf("检测到符号链接逃逸，已拒绝写入受保护路径")
		}
	}
	if fi, lerr := os.Lstat(abs); lerr == nil && (fi.Mode()&os.ModeSymlink != 0) {
		realTarget, evalErr := filepath.EvalSymlinks(abs)
		if evalErr != nil || !checkCandidate(realTarget) {
			return "", fmt.Errorf("检测到提示符配置文件符号链接越界，已拒绝写入")
		}
	}
	return abs, nil
}

func resolvePromptTargetPath(engine string) (string, error) {
	home := homeDir()
	switch engine {
	case "powershell":
		if override := strings.TrimSpace(os.Getenv("AG_SKIN_POWERSHELL_PROFILE")); override != "" {
			return validateSafePromptPath(override, ".ps1")
		}
		var cand string
		if runtime.GOOS == "windows" {
			pwsh7 := filepath.Join(home, "Documents", "PowerShell", "Microsoft.PowerShell_profile.ps1")
			winps := filepath.Join(home, "Documents", "WindowsPowerShell", "Microsoft.PowerShell_profile.ps1")
			lookFn := getSkinLookPathFn()
			if exists(winps) && !exists(pwsh7) {
				cand = winps
			} else if exists(pwsh7) && !exists(winps) {
				cand = pwsh7
			} else if _, lookErr := lookFn("pwsh"); lookErr == nil {
				cand = pwsh7
			} else {
				cand = winps
			}
		} else {
			cand = filepath.Join(home, ".config", "powershell", "Microsoft.PowerShell_profile.ps1")
		}
		return validateSafePromptPath(cand, ".ps1")

	case "starship":
		if override := strings.TrimSpace(os.Getenv("AG_SKIN_STARSHIP_CONFIG")); override != "" {
			return validateSafePromptPath(override, ".toml")
		}
		if envCfg := strings.TrimSpace(os.Getenv("STARSHIP_CONFIG")); envCfg != "" {
			return validateSafePromptPath(envCfg, ".toml")
		}
		return validateSafePromptPath(filepath.Join(home, ".config", "starship.toml"), ".toml")

	case "oh-my-posh":
		if override := strings.TrimSpace(os.Getenv("AG_SKIN_OMP_CONFIG")); override != "" {
			return validateSafePromptPath(override, ".json")
		}
		userOMP := filepath.Join(home, ".config", "oh-my-posh", "config.omp.json")
		if exists(userOMP) {
			return validateSafePromptPath(userOMP, ".json")
		}
		return validateSafePromptPath(filepath.Join(home, ".config", "oh-my-posh", "themes", "ohlao-craft.omp.json"), ".json")
	}
	return "", fmt.Errorf("未知提示符引擎: %s", engine)
}

func injectOrReplaceMarkedBlock(existing, block, startMarker, endMarker string) string {
	hasBOM := strings.HasPrefix(existing, "\xEF\xBB\xBF")
	body := strings.TrimPrefix(existing, "\xEF\xBB\xBF")
	nl := "\n"
	if strings.Contains(body, "\r\n") {
		nl = "\r\n"
	}
	normBlock := strings.ReplaceAll(strings.TrimSpace(block), "\r\n", "\n")
	if nl == "\r\n" {
		normBlock = strings.ReplaceAll(normBlock, "\n", "\r\n")
	}
	sIdx := strings.Index(body, startMarker)
	eIdx := strings.Index(body, endMarker)
	var out string
	if sIdx >= 0 && eIdx > sIdx {
		out = body[:sIdx] + normBlock + body[eIdx+len(endMarker):]
	} else if strings.TrimSpace(body) == "" {
		out = normBlock + nl
	} else {
		out = strings.TrimRight(body, "\r\n") + nl + nl + normBlock + nl
	}
	if hasBOM {
		out = "\xEF\xBB\xBF" + out
	}
	return out
}

func stripMarkedPromptBlock(existing, startMarker, endMarker string) string {
	hasBOM := strings.HasPrefix(existing, "\xEF\xBB\xBF")
	body := strings.TrimPrefix(existing, "\xEF\xBB\xBF")
	nl := "\n"
	if strings.Contains(body, "\r\n") {
		nl = "\r\n"
	}
	sIdx := strings.Index(body, startMarker)
	eIdx := strings.Index(body, endMarker)
	if sIdx < 0 || eIdx <= sIdx {
		return existing
	}
	before := strings.TrimRight(body[:sIdx], " \t\r\n")
	after := strings.TrimLeft(body[eIdx+len(endMarker):], "\r\n")
	var out string
	switch {
	case before == "" && after == "":
		out = ""
	case before == "":
		out = after
	case after == "":
		out = before + nl
	default:
		out = before + nl + nl + after
	}
	if hasBOM && out != "" {
		out = "\xEF\xBB\xBF" + out
	}
	return out
}

func buildPowerShellPromptBlock(pack craftSkinPack) string {
	ar, ag, ab, accentHex := skinHexToRGBInts(pack.Accent, "#38BDF8")
	sr, sg, sb, secHex := skinHexToRGBInts(pack.Secondary, "#818CF8")
	gr, gg, gb, okHex := skinHexToRGBInts(pack.Success, "#34D399")
	er, eg, eb, errHex := skinHexToRGBInts(pack.Error, "#FB7185")
	_, _, _, strHex := skinHexToRGBInts(pack.Syntax.String, okHex)
	_, _, _, opHex := skinHexToRGBInts(pack.Syntax.Operator, accentHex)
	_, _, _, cmtHex := skinHexToRGBInts(pack.Muted, "#64748B")
	slug := sanitizePromptSafeSlug(pack.ID)

	var b strings.Builder
	b.WriteString(psPromptMarkerStart + "\n")
	fmt.Fprintf(&b, "# Managed by OHLAO Studio (pack: %s) - lossless surgical block\n", slug)
	b.WriteString("if (Get-Module -ListAvailable -Name PSReadLine) {\n")
	b.WriteString("    try {\n")
	b.WriteString("        Set-PSReadLineOption -Colors @{\n")
	fmt.Fprintf(&b, "            Command   = '%s'\n", accentHex)
	fmt.Fprintf(&b, "            Parameter = '%s'\n", secHex)
	fmt.Fprintf(&b, "            String    = '%s'\n", strHex)
	fmt.Fprintf(&b, "            Operator  = '%s'\n", opHex)
	fmt.Fprintf(&b, "            Comment   = '%s'\n", cmtHex)
	fmt.Fprintf(&b, "            Error     = '%s'\n", errHex)
	b.WriteString("        } -ErrorAction SilentlyContinue\n")
	b.WriteString("    } catch {}\n")
	b.WriteString("}\n")
	b.WriteString("function global:prompt {\n")
	b.WriteString("    $lastOk = $?\n")
	b.WriteString("    $esc = [char]27\n")
	b.WriteString("    $cwd = $executionContext.SessionState.Path.CurrentLocation.Path\n")
	b.WriteString("    if ($HOME -and $cwd.StartsWith($HOME, [System.StringComparison]::OrdinalIgnoreCase)) {\n")
	b.WriteString("        $cwd = '~' + $cwd.Substring($HOME.Length)\n")
	b.WriteString("    }\n")
	fmt.Fprintf(&b, "    $symColor = if ($lastOk) { \"$esc[38;2;%d;%d;%dm\" } else { \"$esc[38;2;%d;%d;%dm\" }\n", gr, gg, gb, er, eg, eb)
	fmt.Fprintf(&b, "    return \"$esc[38;2;%d;%d;%dm✦ OHLAO$esc[0m $esc[38;2;%d;%d;%dm$cwd$esc[0m $symColor❯$esc[0m \"\n", ar, ag, ab, sr, sg, sb)
	b.WriteString("}\n")
	b.WriteString(psPromptMarkerEnd)
	return b.String()
}

// ompJSONHasCommandSegment 递归扫描目标 Oh-My-Posh 配置，拦截任何包含 "type": "command" 的命令执行型段落。
func ompJSONHasCommandSegment(raw string) (bool, error) {
	if strings.TrimSpace(raw) == "" {
		return false, nil
	}
	if skinOMPCommandSegRe.MatchString(raw) {
		return true, nil
	}
	cleanJSON := skinNormalizeJSONCToJSON(raw)
	var doc any
	if err := json.Unmarshal([]byte(cleanJSON), &doc); err != nil {
		return false, fmt.Errorf("Oh-My-Posh 配置 JSON 语法无效: %w", err)
	}
	var walk func(v any, depth int) bool
	walk = func(v any, depth int) bool {
		if depth > 24 || v == nil {
			return false
		}
		switch node := v.(type) {
		case map[string]any:
			if tStr, ok := node["type"].(string); ok && strings.EqualFold(strings.TrimSpace(tStr), "command") {
				return true
			}
			for _, sub := range node {
				if walk(sub, depth+1) {
					return true
				}
			}
		case []any:
			for _, elem := range node {
				if walk(elem, depth+1) {
					return true
				}
			}
		}
		return false
	}
	return walk(doc, 0), nil
}

func skinExtractStarshipTopPalette(content string) (string, bool) {
	norm := strings.ReplaceAll(strings.TrimPrefix(content, "\xEF\xBB\xBF"), "\r\n", "\n")
	for _, line := range strings.Split(norm, "\n") {
		trim := strings.TrimSpace(line)
		if isTomlSectionHeader(trim) {
			break
		}
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if m := skinStarshipPaletteLineRe.FindStringSubmatch(line); len(m) == 4 {
			return strings.Trim(m[2], `"'`), true
		}
	}
	return "", false
}

func patchStarshipTOML(content string, pack craftSkinPack) (next string, origPalette string, hadOrig bool) {
	hasBOM := strings.HasPrefix(content, "\xEF\xBB\xBF")
	base := stripMarkedPromptBlock(strings.TrimPrefix(content, "\xEF\xBB\xBF"), starshipPromptMarkerStart, starshipPromptMarkerEnd)
	origPalette, hadOrig = skinExtractStarshipTopPalette(base)

	nl := "\n"
	if strings.Contains(base, "\r\n") {
		nl = "\r\n"
	}
	palName := "ohlao_" + strings.ReplaceAll(sanitizePromptSafeSlug(pack.ID), "-", "_")

	norm := strings.ReplaceAll(base, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	if len(lines) == 1 && lines[0] == "" {
		lines = nil
	}

	firstSec := len(lines)
	replaced := false
	for i, line := range lines {
		trim := strings.TrimSpace(line)
		if isTomlSectionHeader(trim) {
			firstSec = i
			break
		}
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if m := skinStarshipPaletteLineRe.FindStringSubmatch(line); len(m) == 4 {
			lines[i] = fmt.Sprintf("%spalette = %q%s", m[1], palName, m[3])
			replaced = true
			break
		}
	}
	if !replaced {
		insertAt := 0
		for insertAt < firstSec {
			t := strings.TrimSpace(lines[insertAt])
			if strings.HasPrefix(t, "#") {
				insertAt++
				continue
			}
			break
		}
		newLines := make([]string, 0, len(lines)+2)
		newLines = append(newLines, lines[:insertAt]...)
		newLines = append(newLines, fmt.Sprintf("palette = %q", palName))
		if insertAt < len(lines) && strings.TrimSpace(lines[insertAt]) != "" && isTomlSectionHeader(strings.TrimSpace(lines[insertAt])) {
			newLines = append(newLines, "")
		}
		newLines = append(newLines, lines[insertAt:]...)
		lines = newLines
	}

	safeHex := func(v, fb string) string {
		if c := sanitizeSkinHexColor(v); c != "" {
			return c
		}
		return fb
	}
	var blk strings.Builder
	blk.WriteString(starshipPromptMarkerStart + "\n")
	fmt.Fprintf(&blk, "[palettes.%s]\n", palName)
	fmt.Fprintf(&blk, "background = %q\n", safeHex(pack.Background, "#1E1E2E"))
	fmt.Fprintf(&blk, "surface = %q\n", safeHex(pack.Surface, "#181825"))
	fmt.Fprintf(&blk, "card = %q\n", safeHex(pack.Card, "#313244"))
	fmt.Fprintf(&blk, "foreground = %q\n", safeHex(pack.Foreground, "#CDD6F4"))
	fmt.Fprintf(&blk, "muted = %q\n", safeHex(pack.Muted, "#6C7086"))
	fmt.Fprintf(&blk, "accent = %q\n", safeHex(pack.Accent, "#CBA6F7"))
	fmt.Fprintf(&blk, "secondary = %q\n", safeHex(pack.Secondary, "#89B4FA"))
	fmt.Fprintf(&blk, "success = %q\n", safeHex(pack.Success, "#A6E3A1"))
	fmt.Fprintf(&blk, "warning = %q\n", safeHex(pack.Warning, "#F9E2AF"))
	fmt.Fprintf(&blk, "error = %q\n", safeHex(pack.Error, "#F38BA8"))
	fmt.Fprintf(&blk, "black = %q\n", safeHex(pack.ANSI.Black, "#11111B"))
	fmt.Fprintf(&blk, "red = %q\n", safeHex(pack.ANSI.Red, "#F38BA8"))
	fmt.Fprintf(&blk, "green = %q\n", safeHex(pack.ANSI.Green, "#A6E3A1"))
	fmt.Fprintf(&blk, "yellow = %q\n", safeHex(pack.ANSI.Yellow, "#F9E2AF"))
	fmt.Fprintf(&blk, "blue = %q\n", safeHex(pack.ANSI.Blue, "#89B4FA"))
	fmt.Fprintf(&blk, "purple = %q\n", safeHex(pack.ANSI.Magenta, "#CBA6F7"))
	fmt.Fprintf(&blk, "cyan = %q\n", safeHex(pack.ANSI.Cyan, "#94E2D5"))
	fmt.Fprintf(&blk, "white = %q\n", safeHex(pack.ANSI.White, "#BAC2DE"))
	blk.WriteString(starshipPromptMarkerEnd)

	rebuilt := strings.Join(lines, nl)
	out := injectOrReplaceMarkedBlock(rebuilt, blk.String(), starshipPromptMarkerStart, starshipPromptMarkerEnd)
	if hasBOM && !strings.HasPrefix(out, "\xEF\xBB\xBF") {
		out = "\xEF\xBB\xBF" + out
	}
	return out, origPalette, hadOrig
}

func revertStarshipTOML(content, origPalette string, origHadPalette bool) string {
	hasBOM := strings.HasPrefix(content, "\xEF\xBB\xBF")
	stripped := stripMarkedPromptBlock(strings.TrimPrefix(content, "\xEF\xBB\xBF"), starshipPromptMarkerStart, starshipPromptMarkerEnd)
	nl := "\n"
	if strings.Contains(stripped, "\r\n") {
		nl = "\r\n"
	}
	norm := strings.ReplaceAll(stripped, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	hadTrailingNL := len(lines) > 0 && lines[len(lines)-1] == ""
	if hadTrailingNL {
		lines = lines[:len(lines)-1]
	}

	outLines := make([]string, 0, len(lines))
	inTop := true
	for _, line := range lines {
		trim := strings.TrimSpace(line)
		if inTop && isTomlSectionHeader(trim) {
			inTop = false
		}
		if inTop && trim != "" && !strings.HasPrefix(trim, "#") {
			if m := skinStarshipPaletteLineRe.FindStringSubmatch(line); len(m) == 4 {
				curVal := strings.Trim(m[2], `"'`)
				if origHadPalette {
					outLines = append(outLines, fmt.Sprintf("%spalette = %q%s", m[1], origPalette, m[3]))
					continue
				}
				if strings.HasPrefix(curVal, "ohlao_") {
					continue
				}
			}
		}
		outLines = append(outLines, line)
	}
	// 清理顶部因删除 palette 行遗留的前置空行
	for len(outLines) > 0 && strings.TrimSpace(outLines[0]) == "" {
		outLines = outLines[1:]
	}
	res := strings.Join(outLines, nl)
	if hadTrailingNL && res != "" {
		res += nl
	}
	if hasBOM && res != "" {
		res = "\xEF\xBB\xBF" + res
	}
	return res
}

func buildOMPPaletteMap(pack craftSkinPack) map[string]string {
	safeHex := func(v, fb string) string {
		if c := sanitizeSkinHexColor(v); c != "" {
			return c
		}
		return fb
	}
	return map[string]string{
		"background": safeHex(pack.Background, "#1E1E2E"),
		"surface":    safeHex(pack.Surface, "#181825"),
		"card":       safeHex(pack.Card, "#313244"),
		"foreground": safeHex(pack.Foreground, "#CDD6F4"),
		"muted":      safeHex(pack.Muted, "#6C7086"),
		"accent":     safeHex(pack.Accent, "#CBA6F7"),
		"accentFg":   safeHex(pack.AccentForeground, "#11111B"),
		"secondary":  safeHex(pack.Secondary, "#89B4FA"),
		"success":    safeHex(pack.Success, "#A6E3A1"),
		"warning":    safeHex(pack.Warning, "#F9E2AF"),
		"error":      safeHex(pack.Error, "#F38BA8"),
	}
}

// buildOhMyPoshThemeJSON 生成纯声明式 Oh-My-Posh v3 主题（严禁包含任何 command 执行型段落，根绝命令注入）。
func buildOhMyPoshThemeJSON(pack craftSkinPack) ([]byte, error) {
	doc := map[string]any{
		"$schema":     "https://raw.githubusercontent.com/JanDeDobbeleer/oh-my-posh/main/themes/schema.json",
		"version":     3,
		"final_space": true,
		"palette":     buildOMPPaletteMap(pack),
		"blocks": []map[string]any{
			{
				"type":      "prompt",
				"alignment": "left",
				"segments": []map[string]any{
					{
						"type":       "path",
						"style":      "pill",
						"foreground": "p:accentFg",
						"background": "p:accent",
						"template":   " ✦ {{ .Path }} ",
						"properties": map[string]any{"style": "agnoster_short", "max_depth": 3},
					},
					{
						"type":       "git",
						"style":      "pill",
						"foreground": "p:foreground",
						"background": "p:card",
						"template":   " {{ .HEAD }} ",
						"properties": map[string]any{"fetch_status": false},
					},
					{
						"type":       "executiontime",
						"style":      "plain",
						"foreground": "p:muted",
						"template":   " {{ .FormattedMs }}",
						"properties": map[string]any{"threshold": 500},
					},
					{
						"type":                       "status",
						"style":                      "plain",
						"foreground":                 "p:success",
						"foreground_templates":       []string{"{{ if gt .Code 0 }}p:error{{ end }}"},
						"template":                   " ❯",
						"properties":                 map[string]any{"always_enabled": true},
					},
				},
			},
		},
	}
	return marshalJSONPrettyNoEscape(doc)
}

func collectPromptEnginesState() []skinTargetStatus {
	mf := loadSkinBackupManifest()
	diy := loadSkinDIYConfig()
	specs := []struct {
		id   string
		name string
		note string
	}{
		{"powershell", "PowerShell 提示符", "无损标记块同步 PSReadLine 语法色与 24-bit 提示符（支持手术级还原）"},
		{"starship", "Starship 提示符", "保注释同步 ~/.config/starship.toml 顶层 palette 与 [palettes.ohlao_*]"},
		{"oh-my-posh", "Oh-My-Posh 主题", "纯声明式生成 .omp.json 调色板并无损保留用户自定义段落"},
	}
	out := make([]skinTargetStatus, 0, len(specs))
	for _, sp := range specs {
		cfgPath, pathErr := resolvePromptTargetPath(sp.id)
		_, hasRec := mf.Records[sp.id]
		inst := pathErr == nil && (exists(cfgPath) || exists(filepath.Dir(cfgPath)))
		applied := hasRec || diy.PromptEngine == sp.id
		note := sp.note
		if pathErr != nil {
			note = "路径安全门禁阻断: " + pathErr.Error()
		}
		_, caps := targetCapabilitiesAndGroup(sp.id)
		out = append(out, skinTargetStatus{
			ID:           sp.id,
			Name:         sp.name,
			Layer:        "prompt",
			Group:        "cli",
			Capabilities: caps,
			Installed:    inst,
			Applied:      applied,
			HasBackup:    hasRec,
			CurrentTheme: diy.PromptEngine,
			ConfigPath:   cfgPath,
			SafeToInject: pathErr == nil,
			Note:         note,
		})
	}
	return out
}

// SyncSkinPromptEngine 导出安全无损的终端提示符配色同步入口。
func SyncSkinPromptEngine(basePack craftSkinPack, diy SkinDIYProfile) (string, error) {
	skinMu.Lock()
	defer skinMu.Unlock()
	mf := loadSkinBackupManifest()
	normDIY := normalizeSkinDIYConfig(diy)
	if normDIY.PromptEngine == "" || normDIY.PromptEngine == "off" {
		for _, pe := range []string{"powershell", "starship", "oh-my-posh"} {
			if _, has := mf.Records[pe]; has {
				_, _ = restoreSkinSingleTarget(pe, &mf)
			}
		}
		_ = saveSkinBackupManifest(mf)
		return "", nil
	}
	for _, pe := range []string{"powershell", "starship", "oh-my-posh"} {
		if pe != normDIY.PromptEngine {
			if _, has := mf.Records[pe]; has {
				_, _ = restoreSkinSingleTarget(pe, &mf)
			}
		}
	}
	applied, _, err := applySkinToSingleTarget(basePack, normDIY, normDIY.PromptEngine, false, &mf)
	_ = saveSkinBackupManifest(mf)
	if err != nil {
		return "", err
	}
	if applied {
		return normDIY.PromptEngine, nil
	}
	return "", nil
}

// RestoreSkinPromptEngines 导出终端提示符配置一键无损还原入口。
func RestoreSkinPromptEngines() ([]string, error) {
	skinMu.Lock()
	defer skinMu.Unlock()
	mf := loadSkinBackupManifest()
	var restored []string
	var firstErr error
	for _, pe := range []string{"powershell", "starship", "oh-my-posh"} {
		did, err := restoreSkinSingleTarget(pe, &mf)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		if did {
			restored = append(restored, pe)
		}
	}
	_ = saveSkinBackupManifest(mf)
	return restored, firstErr
}

// ---------- 8. 第二层 Electron 桌面壳安全探测与 ASAR/解包无损换肤 ----------

var electronFuseV1Sentinel = []byte("dL7pKGdnNz796PbbjQWNKmHXBZaB9tsX")

type skinElectronProbe struct {
	Installed    bool
	ResourcesDir string
	TargetFile   string
	IsASAR       bool
	SafeToInject bool
	Applied      bool
	CurrentTheme string
	Note         string
}

func skinDetectElectronResourcesCandidates(kind string) []string {
	var out []string
	lad := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	pf := strings.TrimSpace(os.Getenv("ProgramFiles"))
	home := homeDir()

	switch kind {
	case "opencode-electron":
		if custom := strings.TrimSpace(os.Getenv("AG_SKIN_OPENCODE_RESOURCES")); custom != "" {
			return []string{custom}
		}
		if lad != "" {
			out = append(out,
				filepath.Join(lad, "Programs", "@opencode-aidesktop", "resources"),
				filepath.Join(lad, "Programs", "OpenCode", "resources"),
				filepath.Join(lad, "ai.opencode.desktop", "resources"),
			)
		}
		out = append(out,
			"/Applications/OpenCode.app/Contents/Resources",
			filepath.Join(home, "Applications", "OpenCode.app", "Contents", "Resources"),
			"/opt/OpenCode/resources",
		)
	case "codex-electron":
		if custom := strings.TrimSpace(os.Getenv("AG_SKIN_CODEX_RESOURCES")); custom != "" {
			return []string{custom}
		}
		if lad != "" {
			out = append(out, filepath.Join(lad, "Programs", "Codex", "resources"))
			msixAlias := filepath.Join(lad, "Microsoft", "WindowsApps", "Codex.exe")
			if exists(msixAlias) {
				out = append(out, filepath.Join(lad, "Microsoft", "WindowsApps", "OpenAI.Codex", "resources"))
			}
		}
		if pf != "" {
			if matches, _ := filepath.Glob(filepath.Join(pf, "WindowsApps", "OpenAI.Codex*", "app", "resources")); len(matches) > 0 {
				out = append(out, matches...)
			}
		}
		out = append(out,
			"/Applications/Codex.app/Contents/Resources",
			filepath.Join(home, "Applications", "Codex.app", "Contents", "Resources"),
		)
	}
	return out
}

func skinHasElectronAsarIntegrityFuse(resDir string) bool {
	appDir := filepath.Dir(resDir)
	entries, err := os.ReadDir(appDir)
	if err != nil {
		return false
	}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		low := strings.ToLower(name)
		if strings.HasPrefix(low, "uninstall") || low == "elevate.exe" {
			continue
		}
		if runtime.GOOS == "windows" && !strings.HasSuffix(low, ".exe") {
			continue
		}
		full := filepath.Join(appDir, name)
		if skinScanFileForAsarIntegrityFuse(full) {
			return true
		}
	}
	return false
}

func skinScanFileForAsarIntegrityFuse(exePath string) bool {
	f, err := os.Open(exePath)
	if err != nil {
		return false
	}
	defer f.Close()

	const chunkSize = 2 * 1024 * 1024
	overlap := len(electronFuseV1Sentinel) + 16
	buf := make([]byte, chunkSize+overlap)
	carry := 0
	for {
		n, rerr := f.Read(buf[carry : carry+chunkSize])
		total := carry + n
		if total >= overlap {
			data := buf[:total]
			if idx := bytes.Index(data, electronFuseV1Sentinel); idx >= 0 {
				after := idx + len(electronFuseV1Sentinel)
				if after+6 <= len(data) {
					fuseLen := int(data[after+1])
					fuses := data[after+2:]
					if fuseLen > 4 && len(fuses) > 4 && fuses[4] == '1' {
						return true
					}
				}
				return false
			}
			copy(buf[:overlap], data[total-overlap:total])
			carry = overlap
		}
		if rerr != nil {
			break
		}
	}
	return false
}

func skinFindUnpackedElectronCSS(appDir string) string {
	if !exists(appDir) {
		return ""
	}
	var best string
	_ = filepath.WalkDir(appDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			base := strings.ToLower(d.Name())
			if base == "node_modules" || base == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(strings.ToLower(d.Name()), ".css") {
			if best == "" || strings.Contains(strings.ToLower(d.Name()), "index") || strings.Contains(strings.ToLower(d.Name()), "main") {
				best = p
			}
		}
		return nil
	})
	return best
}

func skinIsCustomTestResourcesEnv(kind string) bool {
	switch kind {
	case "opencode-electron":
		return strings.TrimSpace(os.Getenv("AG_SKIN_OPENCODE_RESOURCES")) != ""
	case "codex-electron":
		return strings.TrimSpace(os.Getenv("AG_SKIN_CODEX_RESOURCES")) != ""
	}
	return false
}

func skinElectronProcessNames(kind string) []string {
	switch kind {
	case "opencode-electron":
		return []string{"OpenCode"}
	case "codex-electron":
		return []string{"Codex"}
	}
	return nil
}

func skinProbeElectronTarget(kind string) skinElectronProbe {
	var resDir string
	for _, cand := range skinDetectElectronResourcesCandidates(kind) {
		lowSlash := strings.ToLower(filepath.ToSlash(cand))
		if strings.Contains(lowSlash, "/windowsapps/") {
			return skinElectronProbe{
				Installed:    true,
				ResourcesDir: cand,
				SafeToInject: false,
				Note:         "检测到 MSIX (WindowsApps) 系统签名只读容器保护，仅应用原生配置层",
			}
		}
		if exists(cand) {
			resDir = cand
			break
		}
	}

	if resDir == "" {
		return skinElectronProbe{
			Installed:    false,
			SafeToInject: false,
			Note:         "未检测到该桌面客户端安装目录",
		}
	}

	slashDir := filepath.ToSlash(resDir)
	lowSlash := strings.ToLower(slashDir)
	if strings.Contains(lowSlash, "/windowsapps/") {
		return skinElectronProbe{
			Installed:    true,
			ResourcesDir: resDir,
			SafeToInject: false,
			Note:         "检测到 MSIX (WindowsApps) 系统签名只读容器保护，仅应用原生配置层",
		}
	}

	if strings.Contains(lowSlash, ".app/contents/resources") {
		contentsDir := filepath.Dir(resDir)
		if exists(filepath.Join(contentsDir, "_CodeSignature")) {
			return skinElectronProbe{
				Installed:    true,
				ResourcesDir: resDir,
				SafeToInject: false,
				Note:         "检测到 macOS CodeSignature 严格签名保护，仅应用原生配置层",
			}
		}
	}

	unpackedCSS := skinFindUnpackedElectronCSS(filepath.Join(resDir, "app"))
	asarPath := filepath.Join(resDir, "app.asar")

	targetPath := unpackedCSS
	isASAR := false
	if targetPath == "" && exists(asarPath) {
		targetPath = asarPath
		isASAR = true
	}
	if targetPath == "" {
		return skinElectronProbe{
			Installed:    true,
			ResourcesDir: resDir,
			SafeToInject: false,
			Note:         "未找到可注入的 app/ 样式或 app.asar 资源包",
		}
	}

	applied := hasBackup(targetPath)
	curTheme := ""
	if applied {
		if !isASAR {
			curTheme = skinExtractPackIDFromCSS(readFileString(targetPath))
		} else if cssText, err := skinReadPatchedCSSFromASAR(targetPath); err == nil {
			curTheme = skinExtractPackIDFromCSS(cssText)
		}
	}

	if isASAR && skinHasElectronAsarIntegrityFuse(resDir) {
		return skinElectronProbe{
			Installed:    true,
			ResourcesDir: resDir,
			TargetFile:   targetPath,
			IsASAR:       true,
			SafeToInject: false,
			Applied:      applied,
			CurrentTheme: curTheme,
			Note:         "检测到 Electron ASAR 完整性熔断锁 (Fuse)，已阻断壳注入以防客户端无法启动",
		}
	}

	procChecker := getSkinProcessChecker()
	if !skinIsCustomTestResourcesEnv(kind) || os.Getenv("AG_SKIN_FORCE_PROC_CHECK") == "1" {
		for _, procName := range skinElectronProcessNames(kind) {
			if procChecker(procName) {
				return skinElectronProbe{
					Installed:    true,
					ResourcesDir: resDir,
					TargetFile:   targetPath,
					IsASAR:       isASAR,
					SafeToInject: false,
					Applied:      applied,
					CurrentTheme: curTheme,
					Note:         fmt.Sprintf("检测到 %s 正在运行中，为防锁死冲突已跳过壳注入（仅应用原生配置层）", procName),
				}
			}
		}
	}

	f, err := os.OpenFile(targetPath, os.O_RDWR, 0)
	if err != nil {
		return skinElectronProbe{
			Installed:    true,
			ResourcesDir: resDir,
			TargetFile:   targetPath,
			IsASAR:       isASAR,
			SafeToInject: false,
			Applied:      applied,
			CurrentTheme: curTheme,
			Note:         "目标资源只读或正被进程独占锁死，仅应用原生配置层",
		}
	}
	_ = f.Close()

	note := "可安全注入主题与 DIY 样式（自动创建 .bak-ohlao 字节级无损备份）"
	if applied {
		note = "已注入 Craft/DIY 深度样式（含 .bak-ohlao 字节级备份，可随时一键还原）"
	}
	return skinElectronProbe{
		Installed:    true,
		ResourcesDir: resDir,
		TargetFile:   targetPath,
		IsASAR:       isASAR,
		SafeToInject: true,
		Applied:      applied,
		CurrentTheme: curTheme,
		Note:         note,
	}
}

func skinExtractPackIDFromCSS(css string) string {
	idx := strings.Index(css, `--ohlao-skin-id: "`)
	if idx < 0 {
		return ""
	}
	sub := css[idx+len(`--ohlao-skin-id: "`):]
	end := strings.IndexByte(sub, '"')
	if end <= 0 {
		return ""
	}
	return "ohlao-" + sub[:end]
}

// ---------- 9. 纯 Go Electron ASAR 尾部无损追加式 CSS 注入与完整性重算 ----------

type skinASAREntryRef struct {
	relPath string
	node    map[string]any
	offset  int64
	size    int
}

func skinFindBestCSSInASARTree(filesMap map[string]any, prefix string) *skinASAREntryRef {
	var candidates []skinASAREntryRef
	var walk func(m map[string]any, cur string)
	walk = func(m map[string]any, cur string) {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			rel := k
			if cur != "" {
				rel = cur + "/" + k
			}
			lowRel := strings.ToLower(rel)
			if lowRel == "node_modules" || strings.HasPrefix(lowRel, "node_modules/") || strings.Contains(lowRel, "/node_modules/") {
				continue
			}
			entry, ok := m[k].(map[string]any)
			if !ok {
				continue
			}
			if subFiles, hasSub := entry["files"].(map[string]any); hasSub {
				walk(subFiles, rel)
				continue
			}
			if unpacked, _ := entry["unpacked"].(bool); unpacked {
				continue
			}
			if !strings.HasSuffix(lowRel, ".css") {
				continue
			}
			offStr, okOff := entry["offset"].(string)
			szFloat, okSz := entry["size"].(float64)
			if !okOff || !okSz {
				continue
			}
			off, err := strconv.ParseInt(offStr, 10, 64)
			if err != nil || off < 0 {
				continue
			}
			candidates = append(candidates, skinASAREntryRef{
				relPath: rel,
				node:    entry,
				offset:  off,
				size:    int(szFloat),
			})
		}
	}
	walk(filesMap, prefix)
	if len(candidates) == 0 {
		return nil
	}
	bestIdx := 0
	bestScore := -1
	for i, c := range candidates {
		low := strings.ToLower(c.relPath)
		score := 1
		if strings.Contains(low, "renderer") || strings.Contains(low, "native-ui") || strings.Contains(low, "out/") || strings.Contains(low, "assets/") {
			score += 4
		}
		base := filepath.Base(low)
		if strings.HasPrefix(base, "index") || strings.HasPrefix(base, "main") || strings.HasPrefix(base, "app") {
			score += 3
		}
		if score > bestScore {
			bestScore = score
			bestIdx = i
		}
	}
	chosen := candidates[bestIdx]
	return &chosen
}

func skinReadASARHeader(f *os.File) (root map[string]any, payloadStart int64, payloadLen int64, err error) {
	st, err := f.Stat()
	if err != nil {
		return nil, 0, 0, err
	}
	if st.Size() < 16 {
		return nil, 0, 0, fmt.Errorf("ASAR 文件过小")
	}
	var hdr [16]byte
	if _, err := io.ReadFull(f, hdr[:]); err != nil {
		return nil, 0, 0, err
	}
	p0 := binary.LittleEndian.Uint32(hdr[0:4])
	h1 := binary.LittleEndian.Uint32(hdr[4:8])
	jsonLen := binary.LittleEndian.Uint32(hdr[12:16])
	if p0 != 4 || jsonLen == 0 || jsonLen > 64*1024*1024 {
		return nil, 0, 0, fmt.Errorf("非标准 Electron ASAR 头部")
	}
	payloadStart = 8 + int64(h1)
	if payloadStart > st.Size() || int64(16+jsonLen) > payloadStart {
		return nil, 0, 0, fmt.Errorf("ASAR 头部边界越界")
	}
	jsonBytes := make([]byte, jsonLen)
	if _, err := io.ReadFull(f, jsonBytes); err != nil {
		return nil, 0, 0, err
	}
	if err := json.Unmarshal(jsonBytes, &root); err != nil {
		return nil, 0, 0, fmt.Errorf("解析 ASAR 索引失败: %w", err)
	}
	return root, payloadStart, st.Size() - payloadStart, nil
}

func skinComputeASARIntegrity(data []byte) map[string]any {
	const blockSize = 4 * 1024 * 1024
	full := skinSHA256Bytes(data)
	blocks := make([]string, 0, (len(data)/blockSize)+1)
	if len(data) == 0 {
		blocks = append(blocks, full)
	} else {
		for off := 0; off < len(data); off += blockSize {
			end := off + blockSize
			if end > len(data) {
				end = len(data)
			}
			blocks = append(blocks, skinSHA256Bytes(data[off:end]))
		}
	}
	return map[string]any{
		"algorithm": "SHA256",
		"hash":      full,
		"blockSize": blockSize,
		"blocks":    blocks,
	}
}

func skinReadPatchedCSSFromASAR(asarPath string) (string, error) {
	f, err := os.Open(asarPath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	root, payloadStart, payloadLen, err := skinReadASARHeader(f)
	if err != nil {
		return "", err
	}
	filesMap, _ := root["files"].(map[string]any)
	ref := skinFindBestCSSInASARTree(filesMap, "")
	if ref == nil || ref.offset+int64(ref.size) > payloadLen {
		return "", fmt.Errorf("ASAR 中未找到样式表")
	}
	if _, err := f.Seek(payloadStart+ref.offset, io.SeekStart); err != nil {
		return "", err
	}
	buf := make([]byte, ref.size)
	if _, err := io.ReadFull(f, buf); err != nil {
		return "", err
	}
	return string(buf), nil
}

func skinRewriteASARCSS(asarPath string, transform func(origCSS, currentCSS string) (patched string, restoreFull bool)) (bool, error) {
	bak := backupPath(asarPath)
	if !exists(bak) {
		if err := copyFile(asarPath, bak); err != nil {
			return false, fmt.Errorf("创建 app.asar.bak-ohlao 备份失败: %w", err)
		}
	}
	curCSS := ""
	if cssNow, cerr := skinReadPatchedCSSFromASAR(asarPath); cerr == nil {
		curCSS = cssNow
	}

	src, err := os.Open(bak)
	if err != nil {
		return false, err
	}

	root, payloadStart, payloadLen, err := skinReadASARHeader(src)
	if err != nil {
		_ = src.Close()
		return false, err
	}
	filesMap, ok := root["files"].(map[string]any)
	if !ok {
		_ = src.Close()
		return false, fmt.Errorf("ASAR 缺少 files 树")
	}
	ref := skinFindBestCSSInASARTree(filesMap, "")
	if ref == nil {
		_ = src.Close()
		return false, fmt.Errorf("ASAR 内未找到可注入的 CSS 样式文件")
	}
	if ref.offset+int64(ref.size) > payloadLen || ref.size > 32*1024*1024 {
		_ = src.Close()
		return false, fmt.Errorf("ASAR 目标 CSS 大小异常")
	}
	if _, err := src.Seek(payloadStart+ref.offset, io.SeekStart); err != nil {
		_ = src.Close()
		return false, err
	}
	origCSS := make([]byte, ref.size)
	if _, err := io.ReadFull(src, origCSS); err != nil {
		_ = src.Close()
		return false, err
	}
	if curCSS == "" {
		curCSS = string(origCSS)
	}
	nextCSSStr, restoreFull := transform(string(origCSS), curCSS)
	if restoreFull {
		_ = src.Close()
		if err := copyFile(bak, asarPath); err != nil {
			return false, err
		}
		_ = os.Remove(bak)
		return true, nil
	}
	defer src.Close()
	patchedCSS := []byte(nextCSSStr)

	ref.node["offset"] = strconv.FormatInt(payloadLen, 10)
	ref.node["size"] = len(patchedCSS)
	ref.node["integrity"] = skinComputeASARIntegrity(patchedCSS)

	var jsonBuf bytes.Buffer
	enc := json.NewEncoder(&jsonBuf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(root); err != nil {
		return false, err
	}
	newJSON := bytes.TrimSuffix(jsonBuf.Bytes(), []byte("\n"))
	jsonLen := uint32(len(newJSON))
	alignedLen := (jsonLen + 3) & ^uint32(3)

	var newHdr [16]byte
	binary.LittleEndian.PutUint32(newHdr[0:4], 4)
	binary.LittleEndian.PutUint32(newHdr[4:8], alignedLen+8)
	binary.LittleEndian.PutUint32(newHdr[8:12], alignedLen+4)
	binary.LittleEndian.PutUint32(newHdr[12:16], jsonLen)

	tmpPath := fmt.Sprintf("%s.tmp-ohlao-%d", asarPath, time.Now().UnixNano())
	out, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return false, err
	}
	cleanupTmp := func() {
		_ = out.Close()
		_ = os.Remove(tmpPath)
	}

	if _, err := out.Write(newHdr[:]); err != nil {
		cleanupTmp()
		return false, err
	}
	if _, err := out.Write(newJSON); err != nil {
		cleanupTmp()
		return false, err
	}
	if pad := int(alignedLen - jsonLen); pad > 0 {
		if _, err := out.Write(make([]byte, pad)); err != nil {
			cleanupTmp()
			return false, err
		}
	}
	if _, err := src.Seek(payloadStart, io.SeekStart); err != nil {
		cleanupTmp()
		return false, err
	}
	if _, err := io.CopyN(out, src, payloadLen); err != nil {
		cleanupTmp()
		return false, err
	}
	if _, err := out.Write(patchedCSS); err != nil {
		cleanupTmp()
		return false, err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return false, err
	}
	if err := os.Rename(tmpPath, asarPath); err != nil {
		_ = os.Remove(tmpPath)
		return false, err
	}
	return true, nil
}

func skinInjectCSSIntoASARWithScopes(asarPath string, pack craftSkinPack, diy skinDIYConfig, scopes skinScopeSet) error {
	_, err := skinRewriteASARCSS(asarPath, func(_, currentCSS string) (string, bool) {
		return injectOrReplaceScopedSkinCSS(currentCSS, pack, diy, scopes), false
	})
	return err
}

func skinInjectCSSIntoASAR(asarPath string, pack craftSkinPack, diy skinDIYConfig) error {
	return skinInjectCSSIntoASARWithScopes(asarPath, pack, diy, allSkinScopeSet())
}

// ---------- 10. 目标状态采集、应用与 100% 无损还原引擎 ----------

type skinTargetStatus struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Layer        string   `json:"layer"`        // "native" | "electron" | "prompt"
	Group        string   `json:"group"`        // "desktop" | "cli"
	Capabilities []string `json:"capabilities"` // ["theme","wallpaper","splash","editor","terminal","sound"]
	Installed    bool     `json:"installed"`
	Applied      bool     `json:"applied"`
	HasBackup    bool     `json:"hasBackup"`
	CurrentTheme string   `json:"currentTheme"`
	ConfigPath   string   `json:"configPath,omitempty"`
	SafeToInject bool     `json:"safeToInject"`
	Note         string   `json:"note"`
}

func agThemeUserConfigPath() string {
	return filepath.Join(homeDir(), ".gemini", "antigravity", "theme-patch", "user", "config.json")
}

func agThemeUserCustomCSSPath() string {
	return filepath.Join(homeDir(), ".gemini", "antigravity", "theme-patch", "user", "custom.css")
}

func normalizeSkinTargetID(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "antigravity", "ag":
		return "antigravity"
	case "cursor", "cursor-ide":
		return "cursor"
	case "vscode", "code", "vs-code":
		return "vscode"
	case "cherry", "cherry-studio", "cherrystudio":
		return "cherry"
	case "nisoo", "aqi":
		return "nisoo"
	case "opencode":
		return "opencode"
	case "claude", "claude-code":
		return "claude"
	case "codex":
		return "codex"
	case "gemini", "gemini-cli":
		return "gemini"
	case "pi":
		return "pi"
	case "windows-terminal", "wt", "windowsterminal", "terminal":
		return "windows-terminal"
	case "opencode-electron", "opencode-desktop":
		return "opencode-electron"
	case "codex-electron", "codex-desktop":
		return "codex-electron"
	case "powershell", "pwsh", "ps1", "prompt-powershell":
		return "powershell"
	case "starship", "prompt-starship":
		return "starship"
	case "oh-my-posh", "omp", "ohmyposh", "prompt-oh-my-posh":
		return "oh-my-posh"
	case "prompt":
		return "prompt"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

var allClientSkinTargetIDs = []string{
	"antigravity",
	"cursor",
	"vscode",
	"windows-terminal",
	"cherry",
	"nisoo",
	"opencode",
	"claude",
	"codex",
	"gemini",
	"pi",
	"opencode-electron",
	"codex-electron",
}

var allCanonicalSkinTargetIDs = []string{
	"antigravity",
	"cursor",
	"vscode",
	"windows-terminal",
	"cherry",
	"nisoo",
	"opencode",
	"claude",
	"codex",
	"gemini",
	"pi",
	"opencode-electron",
	"codex-electron",
	"powershell",
	"starship",
	"oh-my-posh",
}

func hasCanonicalAppliedScope(m map[string]bool) bool {
	for _, sc := range skinCanonicalScopes {
		if m[sc] {
			return true
		}
	}
	return false
}

func collectSkinsTargetsState() []skinTargetStatus {
	mf := loadSkinBackupManifest()
	out := make([]skinTargetStatus, 0, len(allClientSkinTargetIDs))

	// 1. Antigravity (Native + Official Theme Plugin)
	{
		p := agThemeUserConfigPath()
		pluginTheme := filepath.Join(agNativeThemePluginDir(), "themes", "ohlao-craft-active.json")
		inst := resolveDir() != "" || themeInstalled() || exists(filepath.Dir(p)) || exists(p) || exists(pluginTheme)
		raw := readFileString(p)
		skinVal, hasSkin := skinJSONCGetStringField(raw, "skin")
		themeVal, _ := skinJSONCGetStringField(raw, "theme")
		presetVal, _ := skinJSONCGetStringField(raw, "preset")
		darkVal, _ := skinJSONCGetStringField(raw, "darkPreset")
		cur := firstNonEmptyStr(themeVal, presetVal, darkVal)
		if hasSkin && skinVal != "" {
			cur = skinVal + " (" + firstNonEmptyStr(themeVal, presetVal, darkVal) + ")"
		}
		rec, hasRec := mf.Records["antigravity"]
		applied := (hasSkin && skinVal != "") || exists(pluginTheme) || (hasRec && hasCanonicalAppliedScope(rec.AppliedScopes))
		note := "写入原生主题插件 ohlao-craft-themes（在 Antigravity「设置 → 外观 → 预设」选择生效）"
		if !themeInstalled() && !exists(p) && !exists(pluginTheme) {
			note = "支持原生 .agtheme 插件（在 Antigravity「设置 → 外观 → 预设」选择生效）"
		}
		grp, caps := targetCapabilitiesAndGroup("antigravity")
		out = append(out, skinTargetStatus{
			ID:           "antigravity",
			Name:         "Antigravity",
			Layer:        "native",
			Group:        grp,
			Capabilities: caps,
			Installed:    inst,
			Applied:      applied,
			HasBackup:    hasRec,
			CurrentTheme: cur,
			ConfigPath:   p,
			SafeToInject: true,
			Note:         note,
		})
	}

	// 2. Cursor (Native Settings)
	out = append(out, collectVSCodeLikeTargetStatus("cursor", "Cursor", mf))

	// 3. VS Code (Native Settings)
	out = append(out, collectVSCodeLikeTargetStatus("vscode", "VS Code", mf))

	// 4. Windows Terminal (Native 16-Color Scheme + Wallpaper/CRT/Acrylic)
	{
		wtPath := detectWindowsTerminalSettingsPath()
		rec, hasRec := mf.Records["windows-terminal"]
		inst := wtPath != "" && (exists(wtPath) || exists(filepath.Dir(wtPath)))
		if runtime.GOOS == "windows" || inst || hasRec {
			wtRaw := readFileString(wtPath)
			cur, _ := extractWindowsTerminalColorScheme(wtRaw)
			applied := strings.HasPrefix(cur, "OHLAO Craft - ") || (hasRec && len(rec.AppliedScopes) > 0)
			grp, caps := targetCapabilitiesAndGroup("windows-terminal")
			out = append(out, skinTargetStatus{
				ID:           "windows-terminal",
				Name:         "Windows Terminal",
				Layer:        "native",
				Group:        grp,
				Capabilities: caps,
				Installed:    inst,
				Applied:      applied,
				HasBackup:    hasRec || (wtPath != "" && hasBackup(wtPath)),
				CurrentTheme: cur,
				ConfigPath:   wtPath,
				SafeToInject: true,
				Note:         "保注释合并 16 色方案、高清背景图、亚克力与复古 CRT 特效（含无损还原）",
			})
		}
	}

	// 5. Cherry Studio (Desktop CSS)
	out = append(out, collectCherryTargetStatus(mf))

	// 6. Nisoo · 阿栖 (Desktop Appearance JSON)
	out = append(out, collectNisooTargetStatus(mf))

	// 7. OpenCode (Native CLI)
	{
		p := opencodeConfigPath()
		inst := detectPlatformInstalled("opencode") || exists(filepath.Dir(p)) || exists(p)
		cur, _ := skinJSONCGetStringField(readFileString(p), "theme")
		_, hasRec := mf.Records["opencode"]
		grp, caps := targetCapabilitiesAndGroup("opencode")
		out = append(out, skinTargetStatus{
			ID:           "opencode",
			Name:         "OpenCode",
			Layer:        "native",
			Group:        grp,
			Capabilities: caps,
			Installed:    inst,
			Applied:      strings.HasPrefix(cur, "ohlao-"),
			HasBackup:    hasRec,
			CurrentTheme: cur,
			ConfigPath:   p,
			SafeToInject: true,
			Note:         "官方 themes/ohlao-<pack>.json (24-bit + 字体定制) + 保注释更新",
		})
	}

	// 8. Claude Code (Native CLI)
	{
		p := claudeSettingsPath()
		inst := detectPlatformInstalled("claude") || exists(filepath.Dir(p)) || exists(p)
		raw := readFileString(p)
		cur, _ := skinJSONCGetStringField(raw, "theme")
		metaRaw, hasMeta := skinJSONCGetRawField(raw, "ohlaoSkin")
		applied := false
		if hasMeta {
			var meta map[string]any
			if json.Unmarshal([]byte(skinNormalizeJSONCToJSON(metaRaw)), &meta) == nil && len(meta) > 0 {
				applied = true
				if pid, _ := meta["packId"].(string); pid != "" {
					cur = fmt.Sprintf("%s (ohlao-%s)", firstNonEmptyStr(cur, "auto"), pid)
				}
			}
		}
		_, hasRec := mf.Records["claude"]
		grp, caps := targetCapabilitiesAndGroup("claude")
		out = append(out, skinTargetStatus{
			ID:           "claude",
			Name:         "Claude Code",
			Layer:        "native",
			Group:        grp,
			Capabilities: caps,
			Installed:    inst,
			Applied:      applied,
			HasBackup:    hasRec,
			CurrentTheme: cur,
			ConfigPath:   p,
			SafeToInject: true,
			Note:         "原生深浅模式 (dark/light) + StatusLine 状态栏与提示音钩子",
		})
	}

	// 9. Codex (Native CLI)
	{
		dir := codexHomeDir()
		p := filepath.Join(dir, "config.toml")
		inst := detectPlatformInstalled("codex") || exists(dir) || exists(p)
		cur, _ := skinExtractCodexTUITheme(readFileString(p))
		_, hasRec := mf.Records["codex"]
		note := "保注释更新 $CODEX_HOME/config.toml [tui] + 生成 .tmTheme 配色包"
		if skinIsCodexGlobalStateLocked(dir) {
			note += "（检测到全局状态锁/MSIX 保护，已自动跳过 .codex-global-state.json）"
		}
		grp, caps := targetCapabilitiesAndGroup("codex")
		out = append(out, skinTargetStatus{
			ID:           "codex",
			Name:         "Codex",
			Layer:        "native",
			Group:        grp,
			Capabilities: caps,
			Installed:    inst,
			Applied:      strings.HasPrefix(cur, "ohlao-"),
			HasBackup:    hasRec,
			CurrentTheme: cur,
			ConfigPath:   p,
			SafeToInject: true,
			Note:         note,
		})
	}

	// 10. Gemini CLI (Native CLI)
	{
		p := filepath.Join(geminiDir(), "settings.json")
		inst := detectPlatformInstalled("gemini") || exists(geminiDir()) || exists(p)
		raw := readFileString(p)
		cur, _ := skinJSONCGetStringField(raw, "theme")
		if cur == "" {
			if uiRaw, ok := skinJSONCGetRawField(raw, "ui"); ok {
				cur, _ = skinJSONCGetStringField(uiRaw, "theme")
			}
		}
		_, hasRec := mf.Records["gemini"]
		grp, caps := targetCapabilitiesAndGroup("gemini")
		out = append(out, skinTargetStatus{
			ID:           "gemini",
			Name:         "Gemini CLI",
			Layer:        "native",
			Group:        grp,
			Capabilities: caps,
			Installed:    inst,
			Applied:      strings.HasPrefix(cur, "ohlao-"),
			HasBackup:    hasRec,
			CurrentTheme: cur,
			ConfigPath:   p,
			SafeToInject: true,
			Note:         "无损更新 ~/.gemini/settings.json theme 与 ui.customThemes",
		})
	}

	// 11. Pi Coding Agent (Native CLI)
	{
		dir := piAgentDir()
		p := filepath.Join(dir, "settings.json")
		inst := detectPlatformInstalled("pi") || exists(dir) || exists(p)
		raw := readFileString(p)
		cur, _ := skinJSONCGetStringField(raw, "theme")
		_, hasFont := skinJSONCGetStringField(raw, "ohlaoFontFamily")
		_, hasRec := mf.Records["pi"]
		grp, caps := targetCapabilitiesAndGroup("pi")
		out = append(out, skinTargetStatus{
			ID:           "pi",
			Name:         "Pi",
			Layer:        "native",
			Group:        grp,
			Capabilities: caps,
			Installed:    inst,
			Applied:      strings.HasPrefix(cur, "ohlao-") || hasFont,
			HasBackup:    hasRec,
			CurrentTheme: cur,
			ConfigPath:   p,
			SafeToInject: true,
			Note:         "生成 ~/.pi/agent/themes/ohlao-<pack>.json (24-bit) 并无损更新 settings.json",
		})
	}

	// 12. OpenCode Desktop (Electron Layer)
	{
		pr := skinProbeElectronTarget("opencode-electron")
		_, hasRec := mf.Records["opencode-electron"]
		if pr.Installed || hasRec {
			grp, caps := targetCapabilitiesAndGroup("opencode-electron")
			out = append(out, skinTargetStatus{
				ID:           "opencode-electron",
				Name:         "OpenCode Desktop 壳",
				Layer:        "electron",
				Group:        grp,
				Capabilities: caps,
				Installed:    pr.Installed,
				Applied:      pr.Applied,
				HasBackup:    hasRec || (pr.TargetFile != "" && hasBackup(pr.TargetFile)),
				CurrentTheme: pr.CurrentTheme,
				ConfigPath:   firstNonEmptyStr(pr.TargetFile, pr.ResourcesDir),
				SafeToInject: pr.SafeToInject,
				Note:         pr.Note,
			})
		}
	}

	// 14. Codex Desktop (Electron Layer — 展示 MSIX / CodeSignature 安全门禁)
	{
		pr := skinProbeElectronTarget("codex-electron")
		if pr.Installed {
			_, hasRec := mf.Records["codex-electron"]
			grp, caps := targetCapabilitiesAndGroup("codex-electron")
			out = append(out, skinTargetStatus{
				ID:           "codex-electron",
				Name:         "Codex Desktop 壳",
				Layer:        "electron",
				Group:        grp,
				Capabilities: caps,
				Installed:    pr.Installed,
				Applied:      pr.Applied,
				HasBackup:    hasRec || (pr.TargetFile != "" && hasBackup(pr.TargetFile)),
				CurrentTheme: pr.CurrentTheme,
				ConfigPath:   firstNonEmptyStr(pr.TargetFile, pr.ResourcesDir),
				SafeToInject: pr.SafeToInject,
				Note:         pr.Note,
			})
		}
	}

	return out
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func skinIsCodexGlobalStateLocked(codexDir string) bool {
	gsPath := filepath.Join(codexDir, ".codex-global-state.json")
	if !exists(gsPath) {
		return false
	}
	for _, lockName := range []string{".codex-global-state.json.lock", ".lock", "codex.lock"} {
		if exists(filepath.Join(codexDir, lockName)) {
			return true
		}
	}
	if matches, _ := filepath.Glob(filepath.Join(codexDir, "*.lock")); len(matches) > 0 {
		return true
	}
	if lad := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); lad != "" {
		if exists(filepath.Join(lad, "Microsoft", "WindowsApps", "Codex.exe")) {
			return true
		}
	}
	f, err := os.OpenFile(gsPath, os.O_RDWR, 0)
	if err != nil {
		return true
	}
	_ = f.Close()
	return false
}

func buildSkinsStateMap() map[string]any {
	st := loadSkinPersistedState()
	diy := loadSkinDIYConfig()

	activeWP := ""
	if st.AppliedScopes["wallpaper"] {
		if st.ActiveWallpaperID != "" {
			activeWP = st.ActiveWallpaperID
		} else if diy.WallpaperPreset != "" && diy.WallpaperPreset != "custom" {
			activeWP = diy.WallpaperPreset
		} else if diy.WallpaperURL != "" {
			activeWP = "custom"
		}
	}

	activeSplash := ""
	if st.AppliedScopes["splash"] && diy.SplashEnabled {
		activeSplash = firstNonEmptyStr(st.ActiveSplashID, diy.SplashPreset)
	}

	suites := builtinCraftSuites()
	for i := range suites {
		suites[i].Installed = (st.ActiveSuiteID != "" && suites[i].ID == st.ActiveSuiteID)
	}
	wallpapers := builtinWallpaperPresets()
	for i := range wallpapers {
		wallpapers[i].Installed = (activeWP != "" && wallpapers[i].ID == activeWP && st.AppliedScopes["wallpaper"])
	}

	cherryPath := cherryCraftCSSPath()
	cherrySnippet := readFileString(cherryPath)

	installedWS := st.InstalledWorkshopIDs
	if installedWS == nil {
		installedWS = []string{}
	}
	if diy.InstalledWorkshopID != "" {
		installedWS = appendUniqueString(installedWS, diy.InstalledWorkshopID)
	}

	return map[string]any{
		"ok":                   true,
		"activePack":           st.ActivePack,
		"installedSuiteId":     st.ActiveSuiteID,
		"activeSuiteId":        st.ActiveSuiteID,
		"activeWallpaperId":    activeWP,
		"activeSplashId":       activeSplash,
		"activeSoundPack":      diy.SoundPack,
		"activePromptEngine":   diy.PromptEngine,
		"activeScopes":         st.AppliedScopes,
		"installedWorkshopIds": installedWS,
		"includeElectron":      st.IncludeElectron,
		"suites":               suites,
		"wallpapers":           wallpapers,
		"packs":                craftSkinPacks,
		"targets":              collectSkinsTargetsState(),
		"promptEngines":        collectPromptEnginesState(),
		"squadHeroes":          squadHeroCatalog,
		"customMascots":        loadCustomMascotsFromAntigravity(),
		"cherryCssPath":        cherryPath,
		"cherryCssSnippet":     cherrySnippet,
		"diy":                  diy,
	}
}

func captureAntigravityOrigFieldsIfFirst(raw string, rec *skinBackupRecord) {
	if rec == nil || rec.LastWrittenSHA256 != "" {
		return
	}
	rec.OrigTheme, rec.OrigHadTheme = skinJSONCGetStringField(raw, "theme")
	rec.OrigPreset, rec.OrigHadPreset = skinJSONCGetStringField(raw, "preset")
	rec.OrigDarkPreset, rec.OrigHadDarkPreset = skinJSONCGetStringField(raw, "darkPreset")
	rec.OrigSplashPreset, rec.OrigHadSplashPreset = skinJSONCGetStringField(raw, "splashPreset")
	rec.OrigThemeVarsRaw, rec.OrigHadThemeVars = skinJSONCGetRawField(raw, "themeVars")
	rec.OrigDarkThemeVarsRaw, rec.OrigHadDarkThemeVars = skinJSONCGetRawField(raw, "darkThemeVars")
	rec.OrigSplashRaw, rec.OrigHadSplash = skinJSONCGetRawField(raw, "splash")
	_, rec.OrigHadEnabled = skinJSONCGetRawField(raw, "enabled")
	rec.OrigMascotMemberRaw, rec.OrigHadMascotMember = skinJSONCGetRawField(raw, "mascotMember")
	rec.OrigMascotQuickSwitchRaw, rec.OrigHadMascotQuickSwitch = skinJSONCGetRawField(raw, "mascotQuickSwitch")
	rec.OrigMascotHoverBarRaw, rec.OrigHadMascotHoverBar = skinJSONCGetRawField(raw, "mascotHoverBar")
	rec.OrigMascotBubbleRaw, rec.OrigHadMascotBubble = skinJSONCGetRawField(raw, "mascotBubble")
	rec.OrigMascotSizeRaw, rec.OrigHadMascotSize = skinJSONCGetRawField(raw, "mascotSize")
	if origModRaw, hasOrigMod := skinJSONCGetRawField(raw, "modules"); hasOrigMod && strings.TrimSpace(origModRaw) != "" {
		rec.OrigHadModules = true
		rec.OrigBootSplashRaw, rec.OrigHadBootSplash = skinJSONCGetRawField(origModRaw, "bootSplash")
		rec.OrigMascotPetRaw, rec.OrigHadMascotPet = skinJSONCGetRawField(origModRaw, "mascotPet")
	}
}

func applyMascotFieldsToAntigravityJSON(doc string, diy skinDIYConfig) (string, error) {
	next := doc
	var err error
	if next, err = skinJSONCSetField(next, "mascotMember", sanitizeSkinMascotMember(diy.MascotMember), "  "); err != nil {
		return "", err
	}
	if next, err = skinJSONCSetField(next, "mascotQuickSwitch", diy.MascotQuickSwitch, "  "); err != nil {
		return "", err
	}
	if next, err = skinJSONCSetField(next, "mascotHoverBar", diy.MascotHoverBar, "  "); err != nil {
		return "", err
	}
	if next, err = skinJSONCSetField(next, "mascotBubble", diy.MascotBubble, "  "); err != nil {
		return "", err
	}
	if next, err = skinJSONCSetField(next, "mascotSize", sanitizeSkinMascotSize(diy.MascotSize), "  "); err != nil {
		return "", err
	}
	modRaw, hasMod := skinJSONCGetRawField(next, "modules")
	if !hasMod || strings.TrimSpace(modRaw) == "" {
		modRaw = "{}"
	}
	nextMod, merr := skinJSONCSetField(modRaw, "mascotPet", diy.MascotEnabled, "    ")
	if merr != nil {
		return "", merr
	}
	return skinJSONCSetRawField(next, "modules", nextMod, "  ")
}

// syncMascotPrefsToAntigravityLocked 当用户在面板单独保存看板娘偏好（未勾选 antigravity 主题重刷）时，精准无损同步 6 项看板娘配置到 user/config.json。
func syncMascotPrefsToAntigravityLocked(diy skinDIYConfig) error {
	cfgPath := agThemeUserConfigPath()
	raw := readFileString(cfgPath)
	mf := loadSkinBackupManifest()
	_, hadExistingRec := mf.Records["antigravity"]
	prevSHA := skinSHA256File(cfgPath)
	rec, berr := ensureSkinConfigBackup(&mf, "antigravity", cfgPath)
	if berr != nil {
		return berr
	}
	captureAntigravityOrigFieldsIfFirst(raw, &rec)
	wasCleanTracked := rec.LastWrittenSHA256 == "" || (prevSHA != "" && prevSHA == rec.LastWrittenSHA256)

	next := raw
	if _, hasEnabled := skinJSONCGetRawField(next, "enabled"); !hasEnabled {
		if updated, err := skinJSONCSetField(next, "enabled", true, "  "); err == nil {
			next = updated
		}
	}
	next, err := applyMascotFieldsToAntigravityJSON(next, diy)
	if err != nil {
		return err
	}
	outBytes := []byte(next)
	if err := atomicWriteFile(cfgPath, outBytes, 0o600); err != nil {
		return err
	}
	if wasCleanTracked {
		rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
	}
	ensureBackupFieldMaps(&rec)
	if hadExistingRec && len(rec.AppliedScopes) == 0 {
		_, caps := targetCapabilitiesAndGroup("antigravity")
		for _, c := range caps {
			rec.AppliedScopes[c] = true
		}
	}
	rec.AppliedScopes["mascot"] = true
	mf.Records["antigravity"] = rec
	return saveSkinBackupManifest(mf)
}

func applySkinToSingleTarget(basePack craftSkinPack, diy skinDIYConfig, targetID string, includeElectron bool, mf *skinBackupManifest) (applied bool, skippedReason string, err error) {
	return applySkinToSingleTargetWithScopes(basePack, diy, targetID, includeElectron, allSkinScopeSet(), mf)
}

func applySkinToSingleTargetWithScopes(basePack craftSkinPack, diy skinDIYConfig, targetID string, includeElectron bool, scopes skinScopeSet, mf *skinBackupManifest) (applied bool, skippedReason string, err error) {
	pack := effectivePackWithDIY(basePack, diy)
	themeName := "ohlao-" + pack.ID

	if targetID != "prompt" {
		_, caps := targetCapabilitiesAndGroup(targetID)
		if !scopes.IntersectsCapabilities(caps) {
			return false, "当前所选模块不适用于该客户端", nil
		}
	}

	switch targetID {
	case "cursor":
		return applyVSCodeLikeSkinTarget("cursor", pack, diy, scopes, mf)

	case "vscode":
		return applyVSCodeLikeSkinTarget("vscode", pack, diy, scopes, mf)

	case "cherry":
		return applyCherrySkinTarget(pack, diy, scopes, mf)

	case "nisoo":
		return applyNisooSkinTarget(pack, diy, scopes, mf)

	case "claude":
		return applyClaudeSkinTarget(pack, diy, scopes, mf)

	case "antigravity":
		cfgPath := agThemeUserConfigPath()
		cssPath := agThemeUserCustomCSSPath()
		raw := readFileString(cfgPath)
		prevSHA := skinSHA256File(cfgPath)

		rec, berr := ensureSkinConfigBackup(mf, "antigravity", cfgPath)
		if berr != nil {
			return false, "", berr
		}
		captureAntigravityOrigFieldsIfFirst(raw, &rec)
		wasCleanTracked := rec.LastWrittenSHA256 == "" || (prevSHA != "" && prevSHA == rec.LastWrittenSHA256)

		// 联动 Antigravity 原生主题插件 ohlao-craft-themes（支持色板与 home/chat 高清壁纸）
		if scopes.Theme || scopes.Wallpaper {
			_ = syncAntigravityNativeThemePlugin(pack, diy, scopes)
		}

		next := raw
		if scopes.Theme || scopes.Splash || scopes.All {
			if _, hasEnabled := skinJSONCGetRawField(next, "enabled"); !hasEnabled {
				if next, err = skinJSONCSetField(next, "enabled", true, "  "); err != nil {
					return false, "", err
				}
			}
		}

		if scopes.Theme {
			if pack.Mode == "light" {
				if next, err = skinJSONCSetField(next, "preset", pack.AGPreset, "  "); err != nil {
					return false, "", err
				}
			} else {
				if next, err = skinJSONCSetField(next, "darkPreset", pack.AGPreset, "  "); err != nil {
					return false, "", err
				}
			}
			if next, err = skinJSONCSetField(next, "theme", pack.AGPreset, "  "); err != nil {
				return false, "", err
			}
			if next, err = skinJSONCSetField(next, "skin", pack.ID, "  "); err != nil {
				return false, "", err
			}
			resetAGVarKey := func(doc, key string, hadOrig bool, origRaw string) (string, error) {
				if hadOrig && strings.TrimSpace(origRaw) != "" {
					return skinJSONCSetRawField(doc, key, origRaw, "  ")
				}
				return skinJSONCDeleteField(doc, key)
			}
			// 对开源主题或启用了强调色/字体 DIY 时，同步注入精确 CSS 变量到 themeVars / darkThemeVars；切换回普通 Craft 包或对侧深浅模式时自动清理残留覆盖
			if pack.Category == "opensource" || diy.AccentOverride != "" || diy.Palette != nil || (scopes.Editor && diy.FontFamily != "") {
				varsDIY := diy
				if !scopes.Editor {
					varsDIY.FontFamily = ""
					varsDIY.FontSize = 14
				}
				vars := buildAntigravityThemeVars(pack, varsDIY)
				if pack.Mode == "dark" {
					if next, err = skinJSONCSetField(next, "darkThemeVars", vars, "  "); err != nil {
						return false, "", err
					}
					if next, err = resetAGVarKey(next, "themeVars", rec.OrigHadThemeVars, rec.OrigThemeVarsRaw); err != nil {
						return false, "", err
					}
				} else {
					if next, err = skinJSONCSetField(next, "themeVars", vars, "  "); err != nil {
						return false, "", err
					}
					if next, err = resetAGVarKey(next, "darkThemeVars", rec.OrigHadDarkThemeVars, rec.OrigDarkThemeVarsRaw); err != nil {
						return false, "", err
					}
				}
			} else {
				if next, err = resetAGVarKey(next, "themeVars", rec.OrigHadThemeVars, rec.OrigThemeVarsRaw); err != nil {
					return false, "", err
				}
				if next, err = resetAGVarKey(next, "darkThemeVars", rec.OrigHadDarkThemeVars, rec.OrigDarkThemeVarsRaw); err != nil {
					return false, "", err
				}
			}
		}

		if scopes.Splash {
			if diy.SplashPreset != "" || !diy.SplashEnabled || diy.SplashMediaURL != "" || diy.SplashTitle != "" || diy.SplashHero != "" || len(diy.SplashRoster) > 0 {
				agSplashPreset := diy.SplashPreset
				if agSplashPreset == "arcade-squad" {
					agSplashPreset = "squad-op"
				}
				if agSplashPreset != "" {
					if next, err = skinJSONCSetField(next, "splashPreset", agSplashPreset, "  "); err != nil {
						return false, "", err
					}
				}
				heroVal := sanitizeSkinSplashHero(diy.SplashHero)
				rosterVal := sanitizeSkinSplashRoster(diy.SplashRoster, heroVal)
				splashObj := map[string]any{
					"enabled":    diy.SplashEnabled,
					"preset":     diy.SplashPreset,
					"durationMs": diy.SplashDurationMs,
					"title":      diy.SplashTitle,
					"hero":       heroVal,
					"splashHero": heroVal,
					"roster":     rosterVal,
				}
				if diy.SplashMediaURL != "" {
					splashObj["mediaUrl"] = diy.SplashMediaURL
				}
				if next, err = skinJSONCSetField(next, "splash", splashObj, "  "); err != nil {
					return false, "", err
				}
				if modRaw, hasMod := skinJSONCGetRawField(next, "modules"); hasMod && strings.TrimSpace(modRaw) != "" {
					if nextMod, merr := skinJSONCSetField(modRaw, "bootSplash", diy.SplashEnabled, "    "); merr == nil {
						if updatedRoot, rerr := skinJSONCSetRawField(next, "modules", nextMod, "  "); rerr == nil {
							next = updatedRoot
						}
					}
				}
			}
		}

		if scopes.All {
			if next, err = applyMascotFieldsToAntigravityJSON(next, diy); err != nil {
				return false, "", err
			}
		}

		needCustomCSS := false
		if scopes.All {
			needCustomCSS = diyHasCustomDesktopEffects(diy)
		} else {
			if scopes.Wallpaper && (diy.WallpaperPreset != "" || diy.WallpaperURL != "" || (diy.BgOpacity > 0 && diy.BgOpacity < 100)) {
				needCustomCSS = true
			}
			if scopes.Editor && (diy.FontFamily != "" || (diy.FontSize > 0 && diy.FontSize != 14) || !diy.FontLigatures || diy.SmoothCursor || diy.WindowAcrylic || diy.RetroCRT || (diy.BorderRadius > 0 && diy.BorderRadius != 10) || (diy.GlassBlur > 0 && diy.GlassBlur != 12)) {
				needCustomCSS = true
			}
			if scopes.Theme && diy.CustomCSS != "" {
				needCustomCSS = true
			}
			if exists(cssPath) && strings.Contains(readFileString(cssPath), skinCSSMarkerStart) {
				needCustomCSS = true
			}
		}

		if needCustomCSS {
			if serr := ensureSkinSecondaryBackup(&rec, "antigravity", cssPath); serr != nil {
				return false, "", serr
			}
			patchedCSS := injectOrReplaceScopedSkinCSS(readFileString(cssPath), pack, diy, scopes)
			if err := atomicWriteFile(cssPath, []byte(patchedCSS), 0o600); err != nil {
				return false, "", err
			}
		}

		if next != raw {
			outBytes := []byte(next)
			if err := atomicWriteFile(cfgPath, outBytes, 0o600); err != nil {
				return false, "", err
			}
			if wasCleanTracked {
				rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
			}
		}
		_, agCaps := targetCapabilitiesAndGroup("antigravity")
		markTargetScopesApplied(&rec, scopes, agCaps)
		mf.Records["antigravity"] = rec
		return true, "", nil

	case "opencode":
		cfgPath := opencodeConfigPath()
		raw := readFileString(cfgPath)
		prevSHA := skinSHA256File(cfgPath)
		origTheme, hadTheme := skinJSONCGetStringField(raw, "theme")

		if !scopes.Theme && scopes.Editor {
			// 仅同步字体/编辑器层时，只更新已存在的 ohlao-* 主题定义中的字体，绝不覆盖用户当前其他主题名
			if !strings.HasPrefix(origTheme, "ohlao-") {
				return false, "未勾选主题配色（保留当前主题不变）", nil
			}
			curPackID := strings.TrimPrefix(origTheme, "ohlao-")
			curPack, okP := findCraftSkinPack(curPackID)
			if !okP {
				curPack = pack
			}
			themeJSON, terr := buildOpenCodeThemeJSON(effectivePackWithDIY(curPack, diy), diy)
			if terr != nil {
				return false, "", terr
			}
			themePath := filepath.Join(filepath.Dir(cfgPath), "themes", origTheme+".json")
			if err := atomicWriteFile(themePath, themeJSON, 0o644); err != nil {
				return false, "", err
			}
			rec, _ := ensureSkinConfigBackup(mf, "opencode", cfgPath)
			rec.CreatedFiles = appendUniqueString(rec.CreatedFiles, themePath)
			markTargetScopesApplied(&rec, scopes, []string{"editor"})
			mf.Records["opencode"] = rec
			return true, "", nil
		}

		themePath := filepath.Join(filepath.Dir(cfgPath), "themes", themeName+".json")
		rec, berr := ensureSkinConfigBackup(mf, "opencode", cfgPath)
		if berr != nil {
			return false, "", berr
		}
		wasClean := rec.LastWrittenSHA256 == "" || (prevSHA != "" && prevSHA == rec.LastWrittenSHA256)
		if rec.LastWrittenSHA256 == "" {
			rec.OrigTheme, rec.OrigHadTheme = origTheme, hadTheme
		}

		ocDIY := diy
		if !scopes.Editor {
			ocDIY.FontFamily = ""
		}
		themeJSON, err := buildOpenCodeThemeJSON(pack, ocDIY)
		if err != nil {
			return false, "", err
		}
		if err := atomicWriteFile(themePath, themeJSON, 0o644); err != nil {
			return false, "", err
		}
		rec.CreatedFiles = appendUniqueString(rec.CreatedFiles, themePath)

		next := raw
		if strings.TrimSpace(next) == "" {
			if next, err = skinJSONCSetField("", "$schema", "https://opencode.ai/config.json", "  "); err != nil {
				return false, "", err
			}
		}
		if next, err = skinJSONCSetField(next, "theme", themeName, "  "); err != nil {
			return false, "", err
		}
		outBytes := []byte(next)
		if err := atomicWriteFile(cfgPath, outBytes, 0o600); err != nil {
			return false, "", err
		}
		if wasClean {
			rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
		}
		_, ocCaps := targetCapabilitiesAndGroup("opencode")
		markTargetScopesApplied(&rec, scopes, ocCaps)
		mf.Records["opencode"] = rec
		return true, "", nil

	case "pi":
		dir := piAgentDir()
		cfgPath := filepath.Join(dir, "settings.json")
		themePath := filepath.Join(dir, "themes", themeName+".json")
		raw := readFileString(cfgPath)
		prevSHA := skinSHA256File(cfgPath)
		origTheme, hadTheme := skinJSONCGetStringField(raw, "theme")

		rec, berr := ensureSkinConfigBackup(mf, "pi", cfgPath)
		if berr != nil {
			return false, "", berr
		}
		wasClean := rec.LastWrittenSHA256 == "" || (prevSHA != "" && prevSHA == rec.LastWrittenSHA256)
		if rec.LastWrittenSHA256 == "" {
			rec.OrigTheme, rec.OrigHadTheme = origTheme, hadTheme
		}
		recordOrigJSONCFieldOnce(&rec, "pi.", raw, "ohlaoFontFamily")

		next := raw
		if scopes.Theme {
			themeJSON, terr := buildPiThemeJSON(pack)
			if terr != nil {
				return false, "", terr
			}
			if err := atomicWriteFile(themePath, themeJSON, 0o644); err != nil {
				return false, "", err
			}
			rec.CreatedFiles = appendUniqueString(rec.CreatedFiles, themePath)
			if next, err = skinJSONCSetField(next, "theme", themeName, "  "); err != nil {
				return false, "", err
			}
		}
		if scopes.Editor {
			if diy.FontFamily != "" {
				if next, err = skinJSONCSetField(next, "ohlaoFontFamily", diy.FontFamily, "  "); err != nil {
					return false, "", err
				}
			} else {
				next, _ = restoreOrDeleteRecordedJSONCField(next, rec, "pi.", "ohlaoFontFamily", "  ")
			}
		}
		if next == raw && !scopes.Theme {
			return false, "未配置编辑器字体项", nil
		}
		outBytes := []byte(next)
		if err := atomicWriteFile(cfgPath, outBytes, 0o600); err != nil {
			return false, "", err
		}
		if wasClean {
			rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
		}
		_, piCaps := targetCapabilitiesAndGroup("pi")
		markTargetScopesApplied(&rec, scopes, piCaps)
		mf.Records["pi"] = rec
		return true, "", nil

	case "gemini":
		cfgPath := filepath.Join(geminiDir(), "settings.json")
		raw := readFileString(cfgPath)
		origTheme, hadTheme := skinJSONCGetStringField(raw, "theme")

		rec, berr := ensureSkinConfigBackup(mf, "gemini", cfgPath)
		if berr != nil {
			return false, "", berr
		}
		if rec.LastWrittenSHA256 == "" {
			rec.OrigTheme, rec.OrigHadTheme = origTheme, hadTheme
		}

		next, err := skinJSONCSetField(raw, "theme", themeName, "  ")
		if err != nil {
			return false, "", err
		}
		uiRaw, hasUI := skinJSONCGetRawField(next, "ui")
		if !hasUI || strings.TrimSpace(uiRaw) == "" {
			uiRaw = "{}"
		}
		ctRaw, hasCT := skinJSONCGetRawField(uiRaw, "customThemes")
		if !hasCT || strings.TrimSpace(ctRaw) == "" {
			ctRaw = "{}"
		}
		ctObjJSON, err := skinMarshalInlineValue(buildGeminiCustomThemeObject(pack), "      ")
		if err == nil {
			if nextCT, cerr := skinJSONCSetRawField(ctRaw, themeName, ctObjJSON, "      "); cerr == nil {
				if nextUI, uerr := skinJSONCSetRawField(uiRaw, "customThemes", nextCT, "    "); uerr == nil {
					if nextUI2, uerr2 := skinJSONCSetField(nextUI, "theme", themeName, "    "); uerr2 == nil {
						if updatedRoot, rerr := skinJSONCSetRawField(next, "ui", nextUI2, "  "); rerr == nil {
							next = updatedRoot
						}
					}
				}
			}
		}

		outBytes := []byte(next)
		if err := atomicWriteFile(cfgPath, outBytes, 0o600); err != nil {
			return false, "", err
		}
		rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
		markTargetScopesApplied(&rec, scopes, []string{"theme"})
		mf.Records["gemini"] = rec
		return true, "", nil

	case "codex":
		dir := codexHomeDir()
		tomlPath := filepath.Join(dir, "config.toml")
		tmThemePath := filepath.Join(dir, "themes", themeName+".tmTheme")
		raw := readFileString(tomlPath)
		origTheme, hadTheme := skinExtractCodexTUITheme(raw)

		rec, berr := ensureSkinConfigBackup(mf, "codex", tomlPath)
		if berr != nil {
			return false, "", berr
		}
		if rec.LastWrittenSHA256 == "" {
			rec.OrigTheme, rec.OrigHadTheme = origTheme, hadTheme
		}

		if err := atomicWriteFile(tmThemePath, buildCodexTmThemeXML(pack), 0o644); err != nil {
			return false, "", err
		}
		rec.CreatedFiles = appendUniqueString(rec.CreatedFiles, tmThemePath)

		nextToml := skinPatchCodexTUITOML(raw, themeName)
		outBytes := []byte(nextToml)
		if err := atomicWriteFile(tomlPath, outBytes, 0o600); err != nil {
			return false, "", err
		}
		rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
		markTargetScopesApplied(&rec, scopes, []string{"theme"})
		mf.Records["codex"] = rec
		return true, "", nil

	case "windows-terminal":
		wtPath := detectWindowsTerminalSettingsPath()
		if wtPath == "" {
			return false, "未检测到 Windows Terminal 配置目录", nil
		}
		raw := readFileString(wtPath)
		prevSHA := skinSHA256File(wtPath)
		origScheme, hadScheme := extractWindowsTerminalColorScheme(raw)

		rec, berr := ensureSkinConfigBackup(mf, "windows-terminal", wtPath)
		if berr != nil {
			return false, "", berr
		}
		if exists(wtPath) {
			if err := backupOnce(wtPath); err != nil {
				return false, "", err
			}
		}
		wasClean := rec.LastWrittenSHA256 == "" || (prevSHA != "" && prevSHA == rec.LastWrittenSHA256)
		if rec.LastWrittenSHA256 == "" {
			rec.OrigTheme, rec.OrigHadTheme = origScheme, hadScheme
		}

		nextWT, err := patchWindowsTerminalSettingsJSONCWithScopes(raw, pack, diy, scopes, &rec)
		if err != nil {
			return false, "", err
		}
		outBytes := []byte(nextWT)
		if err := atomicWriteFile(wtPath, outBytes, 0o600); err != nil {
			return false, "", err
		}
		if wasClean {
			rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
		}
		_, wtCaps := targetCapabilitiesAndGroup("windows-terminal")
		markTargetScopesApplied(&rec, scopes, wtCaps)
		mf.Records["windows-terminal"] = rec
		return true, "", nil

	case "opencode-electron", "codex-electron":
		if !includeElectron {
			return false, "未勾选 Electron 桌面壳深度换肤", nil
		}
		pr := skinProbeElectronTarget(targetID)
		if !pr.Installed {
			return false, "未安装", nil
		}
		_, elCaps := targetCapabilitiesAndGroup(targetID)
		if !pr.SafeToInject {
			return false, pr.Note, nil
		}

		rec, berr := ensureSkinConfigBackup(mf, targetID, "")
		if berr != nil {
			return false, "", berr
		}

		if pr.IsASAR {
			if err := skinInjectCSSIntoASARWithScopes(pr.TargetFile, pack, diy, scopes); err != nil {
				return false, "", err
			}
			rec.ElectronTargetPath = pr.TargetFile
			rec.ElectronBackupPath = backupPath(pr.TargetFile)
		} else {
			bak := backupPath(pr.TargetFile)
			if !exists(bak) {
				if err := copyFile(pr.TargetFile, bak); err != nil {
					return false, "", err
				}
			}
			patched := injectOrReplaceScopedSkinCSS(readFileString(pr.TargetFile), pack, diy, scopes)
			if err := atomicWriteFile(pr.TargetFile, []byte(patched), 0o644); err != nil {
				return false, "", err
			}
			rec.ElectronTargetPath = pr.TargetFile
			rec.ElectronBackupPath = bak
		}
		markTargetScopesApplied(&rec, scopes, elCaps)
		mf.Records[targetID] = rec
		return true, "", nil

	case "powershell":
		psPath, perr := resolvePromptTargetPath("powershell")
		if perr != nil {
			return false, "", perr
		}
		rec, berr := ensureSkinConfigBackup(mf, "powershell", psPath)
		if berr != nil {
			return false, "", berr
		}
		if exists(psPath) {
			if err := backupOnce(psPath); err != nil {
				return false, "", err
			}
		}
		raw := readFileString(psPath)
		patched := injectOrReplaceMarkedBlock(raw, buildPowerShellPromptBlock(pack), psPromptMarkerStart, psPromptMarkerEnd)
		outBytes := []byte(patched)
		if err := atomicWriteFile(psPath, outBytes, 0o600); err != nil {
			return false, "", err
		}
		rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
		markTargetScopesApplied(&rec, scopes, []string{"terminal"})
		mf.Records["powershell"] = rec
		return true, "", nil

	case "starship":
		ssPath, serr := resolvePromptTargetPath("starship")
		if serr != nil {
			return false, "", serr
		}
		raw := readFileString(ssPath)
		rec, berr := ensureSkinConfigBackup(mf, "starship", ssPath)
		if berr != nil {
			return false, "", berr
		}
		if exists(ssPath) {
			if err := backupOnce(ssPath); err != nil {
				return false, "", err
			}
		}
		nextToml, origPal, hadOrigPal := patchStarshipTOML(raw, pack)
		if rec.LastWrittenSHA256 == "" {
			rec.OrigTheme, rec.OrigHadTheme = origPal, hadOrigPal
		}
		outBytes := []byte(nextToml)
		if err := atomicWriteFile(ssPath, outBytes, 0o600); err != nil {
			return false, "", err
		}
		rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
		markTargetScopesApplied(&rec, scopes, []string{"terminal"})
		mf.Records["starship"] = rec
		return true, "", nil

	case "oh-my-posh":
		ompPath, oerr := resolvePromptTargetPath("oh-my-posh")
		if oerr != nil {
			return false, "", oerr
		}
		raw := readFileString(ompPath)
		if strings.TrimSpace(raw) != "" {
			hasCmdSeg, cerr := ompJSONHasCommandSegment(raw)
			if cerr != nil {
				return false, "", cerr
			}
			if hasCmdSeg {
				return false, "", fmt.Errorf("安全门禁阻断：检测到目标 Oh-My-Posh 配置包含可执行 command 段落，已拒绝挂载")
			}
		}
		origPalRaw, hadOrigPal := skinJSONCGetRawField(raw, "palette")
		rec, berr := ensureSkinConfigBackup(mf, "oh-my-posh", ompPath)
		if berr != nil {
			return false, "", berr
		}
		if exists(ompPath) {
			if err := backupOnce(ompPath); err != nil {
				return false, "", err
			}
		}
		if rec.LastWrittenSHA256 == "" {
			rec.OrigOMPPaletteRaw, rec.OrigHadOMPPalette = origPalRaw, hadOrigPal
		}

		var outBytes []byte
		if strings.TrimSpace(raw) != "" {
			patchedOMP, perr := skinJSONCSetField(raw, "palette", buildOMPPaletteMap(pack), "  ")
			if perr != nil {
				return false, "", perr
			}
			outBytes = []byte(patchedOMP)
		} else {
			genBytes, gerr := buildOhMyPoshThemeJSON(pack)
			if gerr != nil {
				return false, "", gerr
			}
			outBytes = genBytes
		}
		if err := atomicWriteFile(ompPath, outBytes, 0o600); err != nil {
			return false, "", err
		}
		rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)

		namedTheme := filepath.Join(filepath.Dir(ompPath), "ohlao-"+sanitizePromptSafeSlug(pack.ID)+".omp.json")
		if namedTheme != ompPath {
			if themeBytes, terr := buildOhMyPoshThemeJSON(pack); terr == nil {
				if atomicWriteFile(namedTheme, themeBytes, 0o600) == nil {
					rec.CreatedFiles = appendUniqueString(rec.CreatedFiles, namedTheme)
				}
			}
		}

		markTargetScopesApplied(&rec, scopes, []string{"terminal"})
		mf.Records["oh-my-posh"] = rec
		return true, "", nil

	case "prompt":
		if diy.PromptEngine == "" || diy.PromptEngine == "off" {
			return false, "未启用终端提示符引擎", nil
		}
		return applySkinToSingleTargetWithScopes(basePack, diy, diy.PromptEngine, includeElectron, scopes, mf)
	}

	return false, "未知换肤目标", nil
}

func cleanOhlaoThemeArtifacts(dir, prefix, suffix string) {
	if !exists(dir) {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		name := ent.Name()
		if strings.HasPrefix(name, prefix) && strings.HasSuffix(name, suffix) {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

func restoreSkinSingleTarget(targetID string, mf *skinBackupManifest) (bool, error) {
	return restoreSkinSingleTargetWithScopes(targetID, allSkinScopeSet(), mf)
}

func restoreSkinSingleTargetWithScopes(targetID string, scopes skinScopeSet, mf *skinBackupManifest) (bool, error) {
	_, caps := targetCapabilitiesAndGroup(targetID)
	if !scopes.IntersectsCapabilities(caps) {
		return false, nil
	}

	switch targetID {
	case "cursor", "vscode":
		return restoreVSCodeLikeSkinTarget(targetID, scopes, mf)
	case "cherry":
		return restoreCherrySkinTarget(scopes, mf)
	case "nisoo":
		return restoreNisooSkinTarget(scopes, mf)
	}

	rec, hasRec := mf.Records[targetID]
	changed := false

	// 非全量按模块精准卸载分支 (!scopes.All)
	if !scopes.All {
		stillHasScopes := markTargetScopesRemoved(&rec, scopes)

		switch targetID {
		case "antigravity":
			if scopes.Theme || scopes.Wallpaper {
				if removeAntigravityNativeThemePluginScopes(scopes) {
					changed = true
				}
			}
			cssPath := rec.SecondaryPath
			if cssPath == "" {
				cssPath = agThemeUserCustomCSSPath()
			}
			if exists(cssPath) {
				curCSS := readFileString(cssPath)
				nextCSS := stripScopedSkinCSS(curCSS, scopes)
				if nextCSS != curCSS {
					if strings.TrimSpace(nextCSS) == "" && hasRec && !rec.SecondaryExisted {
						_ = os.Remove(cssPath)
					} else {
						_ = atomicWriteFile(cssPath, []byte(nextCSS), 0o600)
					}
					changed = true
				}
			}
			cfgPath := rec.ConfigPath
			if cfgPath == "" {
				cfgPath = agThemeUserConfigPath()
			}
			if exists(cfgPath) {
				raw := readFileString(cfgPath)
				prevSHA := skinSHA256File(cfgPath)
				wasClean := hasRec && rec.LastWrittenSHA256 != "" && prevSHA == rec.LastWrittenSHA256
				next := raw
				var err error
				if scopes.Theme {
					next, _ = skinJSONCDeleteField(next, "skin")
					if rec.OrigHadTheme {
						next, err = skinJSONCSetField(next, "theme", rec.OrigTheme, "  ")
					} else {
						next, err = skinJSONCDeleteField(next, "theme")
					}
					if err == nil {
						if rec.OrigHadPreset {
							next, err = skinJSONCSetField(next, "preset", rec.OrigPreset, "  ")
						} else {
							next, err = skinJSONCDeleteField(next, "preset")
						}
					}
					if err == nil {
						if rec.OrigHadDarkPreset {
							next, err = skinJSONCSetField(next, "darkPreset", rec.OrigDarkPreset, "  ")
						} else {
							next, err = skinJSONCDeleteField(next, "darkPreset")
						}
					}
					if err == nil {
						if rec.OrigHadThemeVars && strings.TrimSpace(rec.OrigThemeVarsRaw) != "" {
							next, err = skinJSONCSetRawField(next, "themeVars", rec.OrigThemeVarsRaw, "  ")
						} else {
							next, err = skinJSONCDeleteField(next, "themeVars")
						}
					}
					if err == nil {
						if rec.OrigHadDarkThemeVars && strings.TrimSpace(rec.OrigDarkThemeVarsRaw) != "" {
							next, err = skinJSONCSetRawField(next, "darkThemeVars", rec.OrigDarkThemeVarsRaw, "  ")
						} else {
							next, err = skinJSONCDeleteField(next, "darkThemeVars")
						}
					}
				}
				if err == nil && scopes.Splash {
					if rec.OrigHadSplashPreset {
						next, err = skinJSONCSetField(next, "splashPreset", rec.OrigSplashPreset, "  ")
					} else {
						next, err = skinJSONCDeleteField(next, "splashPreset")
					}
					if err == nil {
						if rec.OrigHadSplash && strings.TrimSpace(rec.OrigSplashRaw) != "" {
							next, err = skinJSONCSetRawField(next, "splash", rec.OrigSplashRaw, "  ")
						} else {
							next, err = skinJSONCDeleteField(next, "splash")
						}
					}
					if err == nil {
						if modRaw, hasMod := skinJSONCGetRawField(next, "modules"); hasMod && strings.TrimSpace(modRaw) != "" {
							nextMod := modRaw
							if rec.OrigHadBootSplash && strings.TrimSpace(rec.OrigBootSplashRaw) != "" {
								nextMod, _ = skinJSONCSetRawField(nextMod, "bootSplash", rec.OrigBootSplashRaw, "    ")
							} else if hasRec {
								nextMod, _ = skinJSONCDeleteField(nextMod, "bootSplash")
							}
							if nextMod != modRaw {
								next, _ = skinJSONCSetRawField(next, "modules", nextMod, "  ")
							}
						}
					}
				}
				if err != nil {
					return false, err
				}
				if next != raw {
					outBytes := []byte(next)
					if err := atomicWriteFile(cfgPath, outBytes, 0o600); err != nil {
						return false, err
					}
					if wasClean && stillHasScopes {
						rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
					}
					changed = true
				}
			}
			if !stillHasScopes {
				if rec.BackupFile != "" {
					_ = os.Remove(rec.BackupFile)
				}
				if rec.SecondaryBackupFile != "" {
					_ = os.Remove(rec.SecondaryBackupFile)
				}
				delete(mf.Records, "antigravity")
			} else if hasRec {
				mf.Records["antigravity"] = rec
			}
			return changed, nil

		case "windows-terminal":
			wtPath := rec.ConfigPath
			if wtPath == "" {
				wtPath = detectWindowsTerminalSettingsPath()
			}
			if wtPath != "" && exists(wtPath) {
				raw := readFileString(wtPath)
				prevSHA := skinSHA256File(wtPath)
				wasClean := hasRec && rec.LastWrittenSHA256 != "" && prevSHA == rec.LastWrittenSHA256
				next := revertWindowsTerminalSettingsJSONCWithScopes(raw, rec, scopes)
				if next != raw {
					outBytes := []byte(next)
					if err := atomicWriteFile(wtPath, outBytes, 0o600); err != nil {
						return false, err
					}
					if wasClean && stillHasScopes {
						rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
					}
					changed = true
				}
			}
			if !stillHasScopes {
				if rec.BackupFile != "" {
					_ = os.Remove(rec.BackupFile)
				}
				if wtPath != "" {
					_ = os.Remove(backupPath(wtPath))
				}
				delete(mf.Records, "windows-terminal")
			} else if hasRec {
				mf.Records["windows-terminal"] = rec
			}
			return changed, nil

		case "claude":
			cfgPath := rec.ConfigPath
			if cfgPath == "" {
				cfgPath = claudeSettingsPath()
			}
			if scopes.Theme {
				cleanOhlaoThemeArtifacts(filepath.Join(filepath.Dir(cfgPath), "themes"), "ohlao-", ".json")
				changed = true
			}
			if scopes.Splash {
				bannerP := filepath.Join(skinDataRootDir(), "cli-banner.txt")
				if exists(bannerP) {
					_ = os.Remove(bannerP)
					changed = true
				}
			}
			if exists(cfgPath) {
				raw := readFileString(cfgPath)
				prevSHA := skinSHA256File(cfgPath)
				wasClean := hasRec && rec.LastWrittenSHA256 != "" && prevSHA == rec.LastWrittenSHA256
				next, err := restoreClaudeScopedMeta(raw, rec, scopes)
				if err != nil {
					return false, err
				}
				if next != raw {
					outBytes := []byte(next)
					if err := atomicWriteFile(cfgPath, outBytes, 0o600); err != nil {
						return false, err
					}
					if wasClean && stillHasScopes {
						rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
					}
					changed = true
				}
			}
			if !stillHasScopes {
				if rec.BackupFile != "" {
					_ = os.Remove(rec.BackupFile)
				}
				delete(mf.Records, "claude")
			} else if hasRec {
				mf.Records["claude"] = rec
			}
			return changed, nil

		case "pi":
			cfgPath := rec.ConfigPath
			if cfgPath == "" {
				cfgPath = filepath.Join(piAgentDir(), "settings.json")
			}
			if scopes.Theme {
				cleanOhlaoThemeArtifacts(filepath.Join(piAgentDir(), "themes"), "ohlao-", ".json")
				changed = true
			}
			if exists(cfgPath) {
				raw := readFileString(cfgPath)
				prevSHA := skinSHA256File(cfgPath)
				wasClean := hasRec && rec.LastWrittenSHA256 != "" && prevSHA == rec.LastWrittenSHA256
				next := raw
				var err error
				if scopes.Theme {
					if rec.OrigHadTheme {
						next, err = skinJSONCSetField(next, "theme", rec.OrigTheme, "  ")
					} else if cur, _ := skinJSONCGetStringField(next, "theme"); strings.HasPrefix(cur, "ohlao-") {
						next, err = skinJSONCDeleteField(next, "theme")
					}
				}
				if err == nil && scopes.Editor {
					next, err = restoreOrDeleteRecordedJSONCField(next, rec, "pi.", "ohlaoFontFamily", "  ")
				}
				if err != nil {
					return false, err
				}
				if next != raw {
					outBytes := []byte(next)
					if err := atomicWriteFile(cfgPath, outBytes, 0o600); err != nil {
						return false, err
					}
					if wasClean && stillHasScopes {
						rec.LastWrittenSHA256 = skinSHA256Bytes(outBytes)
					}
					changed = true
				}
			}
			if !stillHasScopes {
				if rec.BackupFile != "" {
					_ = os.Remove(rec.BackupFile)
				}
				delete(mf.Records, "pi")
			} else if hasRec {
				mf.Records["pi"] = rec
			}
			return changed, nil

		case "opencode":
			if !scopes.Theme && scopes.Editor {
				cfgPath := opencodeConfigPath()
				curTheme, _ := skinJSONCGetStringField(readFileString(cfgPath), "theme")
				if strings.HasPrefix(curTheme, "ohlao-") {
					if p, okP := findCraftSkinPack(strings.TrimPrefix(curTheme, "ohlao-")); okP {
						noFontDIY := loadSkinDIYConfig()
						noFontDIY.FontFamily = ""
						if tJSON, terr := buildOpenCodeThemeJSON(effectivePackWithDIY(p, noFontDIY), noFontDIY); terr == nil {
							_ = atomicWriteFile(filepath.Join(filepath.Dir(cfgPath), "themes", curTheme+".json"), tJSON, 0o644)
							changed = true
						}
					}
				}
				if !stillHasScopes {
					delete(mf.Records, "opencode")
				} else if hasRec {
					mf.Records["opencode"] = rec
				}
				return changed, nil
			}
			// 若卸载了 theme，直接走完整无损还原

		case "opencode-electron", "codex-electron":
			tgt := rec.ElectronTargetPath
			bak := rec.ElectronBackupPath
			if tgt == "" {
				pr := skinProbeElectronTarget(targetID)
				if pr.TargetFile != "" && hasBackup(pr.TargetFile) {
					tgt = pr.TargetFile
					bak = backupPath(pr.TargetFile)
				}
			}
			if tgt != "" && bak != "" && exists(bak) {
				if strings.HasSuffix(strings.ToLower(tgt), ".asar") {
					_, err := skinRewriteASARCSS(tgt, func(_, currentCSS string) (string, bool) {
						stripped := stripScopedSkinCSS(currentCSS, scopes)
						if !strings.Contains(stripped, skinCSSMarkerStart) {
							return "", true
						}
						return stripped, false
					})
					if err != nil {
						return false, err
					}
					changed = true
				} else {
					cur := readFileString(tgt)
					stripped := stripScopedSkinCSS(cur, scopes)
					if !strings.Contains(stripped, skinCSSMarkerStart) {
						if err := copyFile(bak, tgt); err != nil {
							return false, err
						}
						_ = os.Remove(bak)
					} else {
						if err := atomicWriteFile(tgt, []byte(stripped), 0o644); err != nil {
							return false, err
						}
					}
					changed = true
				}
			}
			if !stillHasScopes && (tgt == "" || !exists(bak)) {
				delete(mf.Records, targetID)
			} else if hasRec {
				mf.Records[targetID] = rec
			}
			return changed, nil
		}
		// 对于单能力目标（codex / gemini 仅 theme；powershell / starship / oh-my-posh 仅 terminal），当命中其唯一能力时直接走下方的完整无损还原！
	}

	for _, cf := range rec.CreatedFiles {
		if exists(cf) {
			_ = os.Remove(cf)
			changed = true
		}
	}
	switch targetID {
	case "antigravity":
		if removeAntigravityNativeThemePluginScopes(allSkinScopeSet()) {
			changed = true
		}
	case "opencode":
		cleanOhlaoThemeArtifacts(filepath.Join(filepath.Dir(opencodeConfigPath()), "themes"), "ohlao-", ".json")
	case "pi":
		cleanOhlaoThemeArtifacts(filepath.Join(piAgentDir(), "themes"), "ohlao-", ".json")
	case "claude":
		cleanOhlaoThemeArtifacts(filepath.Join(filepath.Dir(claudeSettingsPath()), "themes"), "ohlao-", ".json")
	case "codex":
		cleanOhlaoThemeArtifacts(filepath.Join(codexHomeDir(), "themes"), "ohlao-", ".tmTheme")
	case "oh-my-posh":
		if p, err := resolvePromptTargetPath("oh-my-posh"); err == nil {
			cleanOhlaoThemeArtifacts(filepath.Dir(p), "ohlao-", ".omp.json")
		}
	}

	// 还原 Antigravity 附加的 user/custom.css 与 Oh-My-Posh 附加的 PowerShell 引导块
	if (targetID == "antigravity" || targetID == "oh-my-posh") && rec.SecondaryPath != "" {
		if targetID == "oh-my-posh" && rec.SecondaryLastSHA256 != "" && skinSHA256File(rec.SecondaryPath) != rec.SecondaryLastSHA256 {
			if exists(rec.SecondaryPath) {
				curPS := readFileString(rec.SecondaryPath)
				stripped := stripMarkedPromptBlock(curPS, ompPromptMarkerStart, ompPromptMarkerEnd)
				if stripped != curPS {
					_ = atomicWriteFile(rec.SecondaryPath, []byte(stripped), 0o600)
					changed = true
				}
			}
		} else if !rec.SecondaryExisted {
			if exists(rec.SecondaryPath) {
				_ = os.Remove(rec.SecondaryPath)
				changed = true
			}
		} else if rec.SecondaryBackupFile != "" && exists(rec.SecondaryBackupFile) {
			if origSec, err := os.ReadFile(rec.SecondaryBackupFile); err == nil {
				_ = atomicWriteFile(rec.SecondaryPath, origSec, 0o600)
				changed = true
			}
		}
		if rec.SecondaryBackupFile != "" {
			_ = os.Remove(rec.SecondaryBackupFile)
		}
	}

	if targetID == "opencode-electron" || targetID == "codex-electron" {
		tgt := rec.ElectronTargetPath
		bak := rec.ElectronBackupPath
		if tgt == "" {
			pr := skinProbeElectronTarget(targetID)
			if pr.TargetFile != "" && hasBackup(pr.TargetFile) {
				tgt = pr.TargetFile
				bak = backupPath(pr.TargetFile)
			}
		}
		if tgt != "" && bak != "" && exists(bak) {
			if f, err := os.OpenFile(tgt, os.O_RDWR, 0); err != nil {
				return false, fmt.Errorf("%s 资源文件正被占用，请先关闭客户端后再还原: %w", targetID, err)
			} else {
				_ = f.Close()
			}
			if err := copyFile(bak, tgt); err != nil {
				return false, err
			}
			_ = os.Remove(bak)
			changed = true
		}
		delete(mf.Records, targetID)
		return changed || hasRec, nil
	}

	cfgPath := rec.ConfigPath
	if cfgPath == "" {
		switch targetID {
		case "antigravity":
			cfgPath = agThemeUserConfigPath()
		case "opencode":
			cfgPath = opencodeConfigPath()
		case "pi":
			cfgPath = filepath.Join(piAgentDir(), "settings.json")
		case "gemini":
			cfgPath = filepath.Join(geminiDir(), "settings.json")
		case "claude":
			cfgPath = claudeSettingsPath()
		case "codex":
			cfgPath = filepath.Join(codexHomeDir(), "config.toml")
		case "windows-terminal":
			cfgPath = detectWindowsTerminalSettingsPath()
		case "powershell", "starship", "oh-my-posh":
			if p, err := resolvePromptTargetPath(targetID); err == nil {
				cfgPath = p
			}
		}
	}

	if hasRec && rec.LastWrittenSHA256 != "" && skinSHA256File(cfgPath) == rec.LastWrittenSHA256 {
		if !rec.Existed {
			if exists(cfgPath) {
				if err := os.Remove(cfgPath); err != nil {
					return false, err
				}
				changed = true
			}
		} else if rec.BackupFile != "" && exists(rec.BackupFile) {
			origBytes, err := os.ReadFile(rec.BackupFile)
			if err != nil {
				return false, err
			}
			if err := atomicWriteFile(cfgPath, origBytes, 0o600); err != nil {
				return false, err
			}
			changed = true
		}
		if rec.BackupFile != "" {
			_ = os.Remove(rec.BackupFile)
		}
		if (targetID == "windows-terminal" || targetID == "powershell" || targetID == "starship" || targetID == "oh-my-posh") && cfgPath != "" {
			_ = os.Remove(backupPath(cfgPath))
		}
		delete(mf.Records, targetID)
		return changed, nil
	}

	if cfgPath != "" && exists(cfgPath) {
		raw := readFileString(cfgPath)
		next := raw
		var err error
		switch targetID {
		case "codex":
			next = skinRevertCodexTUITOML(raw, rec.OrigTheme, rec.OrigHadTheme)
		case "windows-terminal":
			next = revertWindowsTerminalSettingsJSONCWithScopes(raw, rec, allSkinScopeSet())
			_ = os.Remove(backupPath(cfgPath))
		case "powershell":
			next = stripMarkedPromptBlock(raw, psPromptMarkerStart, psPromptMarkerEnd)
			_ = os.Remove(backupPath(cfgPath))
		case "starship":
			next = revertStarshipTOML(raw, rec.OrigTheme, rec.OrigHadTheme)
			_ = os.Remove(backupPath(cfgPath))
		case "oh-my-posh":
			if rec.OrigHadOMPPalette && strings.TrimSpace(rec.OrigOMPPaletteRaw) != "" {
				next, err = skinJSONCSetRawField(raw, "palette", rec.OrigOMPPaletteRaw, "  ")
			} else if hasRec {
				next, err = skinJSONCDeleteField(raw, "palette")
			}
			_ = os.Remove(backupPath(cfgPath))
		case "antigravity":
			next, _ = skinJSONCDeleteField(next, "skin")
			if hasRec && !rec.OrigHadEnabled {
				next, _ = skinJSONCDeleteField(next, "enabled")
			}
			if rec.OrigHadTheme {
				next, err = skinJSONCSetField(next, "theme", rec.OrigTheme, "  ")
			} else {
				next, err = skinJSONCDeleteField(next, "theme")
			}
			if err == nil {
				if rec.OrigHadPreset {
					next, err = skinJSONCSetField(next, "preset", rec.OrigPreset, "  ")
				} else {
					next, err = skinJSONCDeleteField(next, "preset")
				}
			}
			if err == nil {
				if rec.OrigHadDarkPreset {
					next, err = skinJSONCSetField(next, "darkPreset", rec.OrigDarkPreset, "  ")
				} else {
					next, err = skinJSONCDeleteField(next, "darkPreset")
				}
			}
			if err == nil {
				if rec.OrigHadSplashPreset {
					next, err = skinJSONCSetField(next, "splashPreset", rec.OrigSplashPreset, "  ")
				} else {
					next, err = skinJSONCDeleteField(next, "splashPreset")
				}
			}
			if err == nil {
				if rec.OrigHadThemeVars && strings.TrimSpace(rec.OrigThemeVarsRaw) != "" {
					next, err = skinJSONCSetRawField(next, "themeVars", rec.OrigThemeVarsRaw, "  ")
				} else {
					next, err = skinJSONCDeleteField(next, "themeVars")
				}
			}
			if err == nil {
				if rec.OrigHadDarkThemeVars && strings.TrimSpace(rec.OrigDarkThemeVarsRaw) != "" {
					next, err = skinJSONCSetRawField(next, "darkThemeVars", rec.OrigDarkThemeVarsRaw, "  ")
				} else {
					next, err = skinJSONCDeleteField(next, "darkThemeVars")
				}
			}
			if err == nil {
				if rec.OrigHadSplash && strings.TrimSpace(rec.OrigSplashRaw) != "" {
					next, err = skinJSONCSetRawField(next, "splash", rec.OrigSplashRaw, "  ")
				} else {
					next, err = skinJSONCDeleteField(next, "splash")
				}
			}
			if err == nil {
				restoreOrDelRaw := func(doc, key string, hadOrig bool, origRaw string) (string, error) {
					if hadOrig && strings.TrimSpace(origRaw) != "" {
						return skinJSONCSetRawField(doc, key, origRaw, "  ")
					}
					if hasRec {
						return skinJSONCDeleteField(doc, key)
					}
					return doc, nil
				}
				if next, err = restoreOrDelRaw(next, "mascotMember", rec.OrigHadMascotMember, rec.OrigMascotMemberRaw); err == nil {
					next, err = restoreOrDelRaw(next, "mascotQuickSwitch", rec.OrigHadMascotQuickSwitch, rec.OrigMascotQuickSwitchRaw)
				}
				if err == nil {
					next, err = restoreOrDelRaw(next, "mascotHoverBar", rec.OrigHadMascotHoverBar, rec.OrigMascotHoverBarRaw)
				}
				if err == nil {
					next, err = restoreOrDelRaw(next, "mascotBubble", rec.OrigHadMascotBubble, rec.OrigMascotBubbleRaw)
				}
				if err == nil {
					next, err = restoreOrDelRaw(next, "mascotSize", rec.OrigHadMascotSize, rec.OrigMascotSizeRaw)
				}
			}
			if err == nil {
				if modRaw, hasMod := skinJSONCGetRawField(next, "modules"); hasMod && strings.TrimSpace(modRaw) != "" {
					nextMod := modRaw
					var merr error
					if rec.OrigHadBootSplash && strings.TrimSpace(rec.OrigBootSplashRaw) != "" {
						nextMod, merr = skinJSONCSetRawField(nextMod, "bootSplash", rec.OrigBootSplashRaw, "    ")
					} else if hasRec {
						nextMod, merr = skinJSONCDeleteField(nextMod, "bootSplash")
					}
					if merr == nil {
						if rec.OrigHadMascotPet && strings.TrimSpace(rec.OrigMascotPetRaw) != "" {
							nextMod, merr = skinJSONCSetRawField(nextMod, "mascotPet", rec.OrigMascotPetRaw, "    ")
						} else if hasRec {
							nextMod, merr = skinJSONCDeleteField(nextMod, "mascotPet")
						}
					}
					if merr == nil && nextMod != "" && nextMod != modRaw {
						if hasRec && !rec.OrigHadModules {
							if _, _, remProps, perr := skinJSONCParseObject(strings.TrimPrefix(nextMod, "\xEF\xBB\xBF")); perr == nil && len(remProps) == 0 {
								if delRoot, derr := skinJSONCDeleteField(next, "modules"); derr == nil {
									next = delRoot
									nextMod = ""
								}
							}
						}
						if nextMod != "" {
							if updatedRoot, rerr := skinJSONCSetRawField(next, "modules", nextMod, "  "); rerr == nil {
								next = updatedRoot
							}
						}
					}
				}
			}
		case "claude":
			next, _ = skinJSONCDeleteField(next, "ohlaoSkin")
			if rec.OrigHadTheme {
				next, err = skinJSONCSetField(next, "theme", rec.OrigTheme, "  ")
			} else if hasRec {
				next, err = skinJSONCDeleteField(next, "theme")
			}
		case "gemini":
			if rec.OrigHadTheme {
				next, err = skinJSONCSetField(next, "theme", rec.OrigTheme, "  ")
			} else if cur, _ := skinJSONCGetStringField(next, "theme"); strings.HasPrefix(cur, "ohlao-") {
				next, err = skinJSONCDeleteField(next, "theme")
			}
			if uiRaw, ok := skinJSONCGetRawField(next, "ui"); ok {
				if uiTheme, _ := skinJSONCGetStringField(uiRaw, "theme"); strings.HasPrefix(uiTheme, "ohlao-") {
					if nextUI, uerr := skinJSONCDeleteField(uiRaw, "theme"); uerr == nil {
						if updated, rerr := skinJSONCSetRawField(next, "ui", nextUI, "  "); rerr == nil {
							next = updated
						}
					}
				}
			}
		default: // opencode, pi
			next, _ = skinJSONCDeleteField(next, "ohlaoFontFamily")
			if rec.OrigHadTheme {
				next, err = skinJSONCSetField(next, "theme", rec.OrigTheme, "  ")
			} else if cur, _ := skinJSONCGetStringField(next, "theme"); strings.HasPrefix(cur, "ohlao-") {
				next, err = skinJSONCDeleteField(next, "theme")
			}
		}
		if err != nil {
			return false, err
		}
		if next != raw {
			if err := atomicWriteFile(cfgPath, []byte(next), 0o600); err != nil {
				return false, err
			}
			changed = true
		}
	}

	if rec.BackupFile != "" {
		_ = os.Remove(rec.BackupFile)
	}
	delete(mf.Records, targetID)
	return changed, nil
}

func executeSkinsApplyLocked(packID string, rawTargets []string, includeElectron bool, diy skinDIYConfig) (map[string]any, int) {
	return executeSkinsApplyWithScopesLocked(packID, "", rawTargets, includeElectron, diy, allSkinScopeSet())
}

func executeSkinsApplyWithScopesLocked(packID, suiteID string, rawTargets []string, includeElectron bool, diy skinDIYConfig, scopes skinScopeSet) (map[string]any, int) {
	pack, ok := findCraftSkinPack(packID)
	if !ok {
		return map[string]any{
			"ok":      false,
			"packId":  packID,
			"scopes":  scopes.List,
			"applied": []string{},
			"skipped": []string{},
			"errors":  []string{"未知主题包: " + packID},
			"state":   buildSkinsStateMap(),
		}, http.StatusBadRequest
	}

	currentTargets := collectSkinsTargetsState()
	instMap := map[string]skinTargetStatus{}
	for _, t := range currentTargets {
		instMap[t.ID] = t
	}
	for _, pe := range collectPromptEnginesState() {
		instMap[pe.ID] = pe
	}

	var selected []string
	seen := map[string]bool{}
	explicitSelection := false
	for _, rt := range rawTargets {
		norm := normalizeSkinTargetID(rt)
		if norm == "" || norm == "all" {
			continue
		}
		explicitSelection = true
		if !seen[norm] {
			seen[norm] = true
			selected = append(selected, norm)
		}
	}
	if !explicitSelection {
		for _, t := range currentTargets {
			if !t.Installed {
				continue
			}
			if t.Layer == "electron" && !includeElectron {
				continue
			}
			if !scopes.IntersectsCapabilities(t.Capabilities) {
				continue
			}
			seen[t.ID] = true
			selected = append(selected, t.ID)
		}
		if scopes.Terminal && diy.PromptEngine != "" && diy.PromptEngine != "off" && !seen[diy.PromptEngine] {
			seen[diy.PromptEngine] = true
			selected = append(selected, diy.PromptEngine)
		}
	}

	mf := loadSkinBackupManifest()
	st := loadSkinPersistedState()
	// 仅在包含 terminal 模块且非受限显式客户端列表时，清理已切换走的其他提示符引擎
	if scopes.Terminal && !explicitSelection {
		for _, pe := range []string{"powershell", "starship", "oh-my-posh"} {
			if pe != diy.PromptEngine && !seen[pe] {
				if _, has := mf.Records[pe]; has {
					if did, _ := restoreSkinSingleTarget(pe, &mf); did {
						delete(st.AppliedTargets, pe)
					}
				}
			}
		}
	}

	applied := make([]string, 0, len(selected))
	skipped := make([]string, 0)
	errs := make([]string, 0)

	for _, tid := range selected {
		didApply, skipWhy, err := applySkinToSingleTargetWithScopes(pack, diy, tid, includeElectron, scopes, &mf)
		if err != nil {
			errs = append(errs, tid+": "+err.Error())
			continue
		}
		if didApply {
			applied = append(applied, tid)
			if scopes.Theme || st.AppliedTargets[tid] == "" {
				st.AppliedTargets[tid] = pack.ID
			}
		} else if skipWhy != "" {
			skipped = append(skipped, fmt.Sprintf("%s (%s)", tid, skipWhy))
		} else if _, known := instMap[tid]; !known {
			errs = append(errs, "未知换肤目标: "+tid)
		}
	}

	_ = saveSkinBackupManifest(mf)
	if scopes.Theme {
		st.ActivePack = pack.ID
	}
	if suiteID != "" {
		st.ActiveSuiteID = suiteID
	} else if !scopes.All && st.ActiveSuiteID != "" {
		// 用户单独改了某个子模块，不再将整套标记为完全一致激活态
		st.ActiveSuiteID = ""
	}
	if scopes.Wallpaper {
		if diy.WallpaperPreset != "" && diy.WallpaperPreset != "custom" {
			st.ActiveWallpaperID = diy.WallpaperPreset
		} else if diy.WallpaperURL != "" {
			st.ActiveWallpaperID = "custom"
		} else {
			st.ActiveWallpaperID = ""
		}
	}
	if scopes.Splash {
		if diy.SplashEnabled {
			st.ActiveSplashID = diy.SplashPreset
		} else {
			st.ActiveSplashID = ""
		}
	}
	if st.AppliedScopes == nil {
		st.AppliedScopes = map[string]bool{}
	}
	for _, sc := range skinCanonicalScopes {
		if scopes.Has(sc) {
			st.AppliedScopes[sc] = true
		}
	}
	st.IncludeElectron = includeElectron
	if err := saveSkinPersistedState(st); err != nil {
		errs = append(errs, "保存换肤状态失败: "+err.Error())
	}

	if len(applied) > 0 {
		emit(fmt.Sprintf("已下发外观配置（%s）至 %d 个客户端: %s", strings.Join(scopes.List, "+"), len(applied), strings.Join(applied, ", ")), "ok")
	}

	agPreset := ""
	for _, a := range applied {
		if a == "antigravity" {
			agPreset = "OHLAO Craft · " + pack.Name
			break
		}
	}
	return map[string]any{
		"ok":      len(errs) == 0,
		"packId":  pack.ID,
		"suiteId": st.ActiveSuiteID,
		"scopes":  scopes.List,
		"applied": applied,
		"skipped": skipped,
		"receipt": buildSkinApplyReceipt(applied, skipped, agPreset, false),
		"errors":  errs,
		"state":   buildSkinsStateMap(),
	}, http.StatusOK
}

func executeSkinsApply(packID string, rawTargets []string, includeElectron bool) (map[string]any, int) {
	return executeSkinsApplyWithScopes(packID, "", rawTargets, includeElectron, nil)
}

func executeSkinsApplyWithScopes(packID, suiteID string, rawTargets []string, includeElectron bool, rawScopes []string) (map[string]any, int) {
	skinMu.Lock()
	defer skinMu.Unlock()
	diy := loadSkinDIYConfig()
	scopes := parseSkinScopes(rawScopes)
	if suiteID != "" {
		if suite, ok := findCraftSuite(suiteID); ok {
			if len(rawScopes) == 0 && len(suite.DefaultScopes) > 0 {
				scopes = parseSkinScopes(suite.DefaultScopes)
			}
			merged := mergeDIYByScopes(diy, suiteToDIYConfig(suite, diy), scopes)
			if saved, err := saveSkinDIYConfig(merged); err == nil {
				diy = saved
			}
			if scopes.Splash {
				if diy.CLIBannerEnabled {
					bannerText := fmt.Sprintf("✦ %s · OHLAO Multi-Terminal Studio (%s)\n", diy.SplashTitle, firstNonEmptyStr(diy.PackID, suite.PackID))
					_ = atomicWriteFile(filepath.Join(skinDataRootDir(), "cli-banner.txt"), []byte(bannerText), 0o600)
				} else {
					_ = os.Remove(filepath.Join(skinDataRootDir(), "cli-banner.txt"))
				}
			}
			if packID == "" {
				packID = suite.PackID
			}
		}
	} else if suite, isSuite := findCraftSuite(packID); isSuite {
		suiteID = suite.ID
		if len(rawScopes) == 0 && len(suite.DefaultScopes) > 0 {
			scopes = parseSkinScopes(suite.DefaultScopes)
		}
		merged := mergeDIYByScopes(diy, suiteToDIYConfig(suite, diy), scopes)
		if saved, err := saveSkinDIYConfig(merged); err == nil {
			diy = saved
		}
		packID = suite.PackID
	}
	if packID == "" {
		st := loadSkinPersistedState()
		packID = firstNonEmptyStr(diy.PackID, st.ActivePack, "liquid")
	}
	return executeSkinsApplyWithScopesLocked(packID, suiteID, rawTargets, includeElectron, diy, scopes)
}

func executeSkinsRestore(rawTargets []string) map[string]any {
	return executeSkinsRestoreWithScopes(rawTargets, nil)
}

func executeSkinsRestoreWithScopes(rawTargets []string, rawScopes []string) map[string]any {
	skinMu.Lock()
	defer skinMu.Unlock()

	scopes := parseSkinScopes(rawScopes)
	hasExplicitScopes := len(rawScopes) > 0
	mf := loadSkinBackupManifest()
	st := loadSkinPersistedState()

	var selected []string
	seen := map[string]bool{}
	explicit := false
	for _, rt := range rawTargets {
		norm := normalizeSkinTargetID(rt)
		if norm == "" || norm == "all" {
			continue
		}
		explicit = true
		if norm == "prompt" {
			for _, pe := range []string{"powershell", "starship", "oh-my-posh"} {
				if !seen[pe] {
					seen[pe] = true
					selected = append(selected, pe)
				}
			}
			continue
		}
		if !seen[norm] {
			seen[norm] = true
			selected = append(selected, norm)
		}
	}
	if !explicit {
		for _, tid := range allCanonicalSkinTargetIDs {
			selected = append(selected, tid)
		}
	}

	restored := make([]string, 0)
	errs := make([]string, 0)
	for _, tid := range selected {
		didRestore, err := restoreSkinSingleTargetWithScopes(tid, scopes, &mf)
		if err != nil {
			errs = append(errs, tid+": "+err.Error())
			continue
		}
		if _, stillRecorded := mf.Records[tid]; !stillRecorded {
			delete(st.AppliedTargets, tid)
		}
		if didRestore {
			restored = append(restored, tid)
		}
	}

	_ = saveSkinBackupManifest(mf)

	// 统计剩余所有客户端备份记录中仍处于激活状态的模块集合（不论本次是否传入了显式 targets 数组）
	remainingScopes := map[string]bool{}
	for _, rec := range mf.Records {
		if len(rec.AppliedScopes) == 0 {
			_, caps := targetCapabilitiesAndGroup(rec.TargetID)
			for _, c := range caps {
				remainingScopes[c] = true
			}
		} else {
			for _, sc := range skinCanonicalScopes {
				if rec.AppliedScopes[sc] {
					remainingScopes[sc] = true
				}
			}
		}
	}

	if st.AppliedScopes == nil {
		st.AppliedScopes = map[string]bool{}
	}
	diy := loadSkinDIYConfig()
	def := defaultSkinDIYConfig()
	diyDirty := false

	for _, sc := range skinCanonicalScopes {
		if !scopes.Has(sc) || remainingScopes[sc] {
			continue
		}
		delete(st.AppliedScopes, sc)
		st.ActiveSuiteID = ""
		switch sc {
		case "theme":
			st.ActivePack = ""
			diy.PackID = ""
			diy.AccentOverride = ""
			diy.Palette = nil
			diy.CustomCSS = ""
			diyDirty = true
		case "wallpaper":
			st.ActiveWallpaperID = ""
			diy.WallpaperPreset = ""
			diy.WallpaperURL = ""
			diy.WallpaperFit = def.WallpaperFit
			diy.BgOpacity = def.BgOpacity
			diyDirty = true
		case "splash":
			st.ActiveSplashID = ""
			bannerP := filepath.Join(skinDataRootDir(), "cli-banner.txt")
			if exists(bannerP) {
				_ = os.Remove(bannerP)
			}
			if scopes.All {
				diy.SplashEnabled = def.SplashEnabled
			} else {
				diy.SplashEnabled = false
			}
			diy.SplashPreset = def.SplashPreset
			diy.SplashMediaURL = ""
			diy.SplashMediaDataURL = ""
			diy.CLIBannerEnabled = false
			diy.CliBannerStyle = "none"
			diyDirty = true
		case "editor":
			diy.FontFamily = ""
			diy.FontSize = def.FontSize
			diy.FontLigatures = def.FontLigatures
			diy.SmoothCursor = false
			diy.WindowAcrylic = false
			diy.RetroCRT = false
			diy.CursorShape = def.CursorShape
			diyDirty = true
		case "terminal":
			diy.StatuslineStyle = def.StatuslineStyle
			diy.StatuslineModules = append([]string(nil), def.StatuslineModules...)
			diy.PromptEngine = "off"
			diyDirty = true
		case "sound":
			diy.SoundEnabled = false
			diy.SoundPack = "off"
			diyDirty = true
		}
	}

	// 同步清理其所有关联模块均已彻底卸载的创意工坊已装标记，杜绝刷新后卡片状态复活
	if len(st.InstalledWorkshopIDs) > 0 {
		var keptWS []string
		for _, wsID := range st.InstalledWorkshopIDs {
			wsSc := st.WorkshopItemScopes[wsID]
			stillActive := false
			if len(wsSc) == 0 {
				stillActive = len(remainingScopes) > 0 && !scopes.All
			} else {
				parsedWS := parseSkinScopes(wsSc)
				for _, sc := range skinCanonicalScopes {
					if parsedWS.Has(sc) && remainingScopes[sc] {
						stillActive = true
						break
					}
				}
			}
			if stillActive {
				keptWS = append(keptWS, wsID)
			} else if st.WorkshopItemScopes != nil {
				delete(st.WorkshopItemScopes, wsID)
			}
		}
		st.InstalledWorkshopIDs = keptWS
	}

	if scopes.All && len(remainingScopes) == 0 {
		st.ActivePack = ""
		st.ActiveSuiteID = ""
		st.ActiveWallpaperID = ""
		st.ActiveSplashID = ""
		st.AppliedScopes = map[string]bool{}
		st.InstalledWorkshopIDs = nil
		st.WorkshopItemScopes = map[string][]string{}
		st.IncludeElectron = false
	}

	if len(st.InstalledWorkshopIDs) == 0 {
		if diy.InstalledWorkshopID != "" && (scopes.All || !explicit || hasExplicitScopes) {
			diy.InstalledWorkshopID = ""
			diyDirty = true
		}
	} else if diy.InstalledWorkshopID != "" {
		foundCur := false
		for _, id := range st.InstalledWorkshopIDs {
			if id == diy.InstalledWorkshopID {
				foundCur = true
				break
			}
		}
		if !foundCur {
			diy.InstalledWorkshopID = st.InstalledWorkshopIDs[len(st.InstalledWorkshopIDs)-1]
			diyDirty = true
		}
	}

	if diyDirty {
		_, _ = saveSkinDIYConfig(diy)
	}
	_ = saveSkinPersistedState(st)

	if len(restored) > 0 {
		emit(fmt.Sprintf("已清理/还原外观配置（%s）: %s", strings.Join(scopes.List, "+"), strings.Join(restored, ", ")), "ok")
	}

	return map[string]any{
		"ok":       len(errs) == 0,
		"scopes":   scopes.List,
		"restored": restored,
		"errors":   errs,
		"state":    buildSkinsStateMap(),
	}
}

// ---------- 11. 创意工坊直连桥（支持开放自定义源 + 严格 HTTPS 防 SSRF） ----------

var (
	defaultWorkshopOrigins    = []string{defaultWorkshopOrigin, "https://craft.nisoogo.cv", "https://craft.ohlaoai.com"}
	workshopOriginsOverride   []string
	workshopAllowLoopbackTest bool
)

func getWorkshopOrigins() ([]string, bool) {
	skinHookMu.RLock()
	if len(workshopOriginsOverride) > 0 {
		out := append([]string(nil), workshopOriginsOverride...)
		allow := workshopAllowLoopbackTest
		skinHookMu.RUnlock()
		return out, allow
	}
	skinHookMu.RUnlock()

	out := make([]string, 0, 4)
	seen := map[string]bool{}
	add := func(raw string) {
		u := strings.TrimRight(strings.TrimSpace(raw), "/")
		if u == "" || seen[strings.ToLower(u)] {
			return
		}
		seen[strings.ToLower(u)] = true
		out = append(out, u)
	}
	setMu.Lock()
	custom := strings.TrimSpace(cfg.CustomWorkshopURL)
	setMu.Unlock()
	if custom != "" {
		add(custom)
	}
	for _, o := range defaultWorkshopOrigins {
		add(o)
	}
	return out, false
}

func setWorkshopOriginsForTest(origins []string, allowLoopback bool) func() {
	skinHookMu.Lock()
	prevO := workshopOriginsOverride
	prevL := workshopAllowLoopbackTest
	workshopOriginsOverride = append([]string(nil), origins...)
	workshopAllowLoopbackTest = allowLoopback
	skinHookMu.Unlock()
	return func() {
		skinHookMu.Lock()
		workshopOriginsOverride = prevO
		workshopAllowLoopbackTest = prevL
		skinHookMu.Unlock()
	}
}

func isAllowedWorkshopURL(rawURL string) bool {
	u, err := neturl.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" || u.User != nil {
		return false
	}
	origins, allowLoop := getWorkshopOrigins()
	host := strings.ToLower(u.Hostname())
	if strings.EqualFold(u.Scheme, "https") {
		if host == "craft.nisoogo.cv" || host == "tomo.nisoogo.cv" || host == "craft.ohlaoai.com" {
			return true
		}
		for _, o := range origins {
			if ou, oerr := neturl.Parse(o); oerr == nil && strings.EqualFold(ou.Hostname(), host) {
				return true
			}
		}
	}
	if allowLoop && (strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")) && (host == "127.0.0.1" || host == "localhost") {
		return true
	}
	return false
}

// POST /api/settings/workshop-url — 配置或重置自定义创意工坊订阅源（严格 HTTPS + 防内网 SSRF）
func apiSettingsWorkshopURL(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json")
	var req struct {
		URL string `json:"url"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req)
	}
	raw := strings.TrimRight(strings.TrimSpace(req.URL), "/")
	if raw != "" {
		norm, err := validateCustomSub2APISiteURL(raw)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "工坊源地址无效：" + err.Error()})
			return
		}
		raw = norm
	}
	setMu.Lock()
	cfg.CustomWorkshopURL = raw
	setMu.Unlock()
	saveSettings()
	if raw != "" {
		emit("已切换创意工坊源: "+raw, "ok")
	} else {
		emit("已恢复默认创意工坊源: "+defaultWorkshopOrigin, "dim")
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":                true,
		"workshopUrl":       activeWorkshopOrigin(),
		"customWorkshopUrl": raw,
	})
}

// POST /api/settings/sponsor — 切换开源版可选 Sponsor 推荐卡片显示状态
func apiSettingsSponsor(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("content-type", "application/json")
	var req struct {
		Hide bool `json:"hide"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req)
	}
	setMu.Lock()
	cfg.HideSponsor = req.Hide
	setMu.Unlock()
	saveSettings()
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":          true,
		"hideSponsor": req.Hide,
		"brand":       editionBrandMap(),
	})
}

func newWorkshopSafeHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return fmt.Errorf("redirect limit exceeded")
			}
			if !isAllowedWorkshopURL(req.URL.String()) {
				return fmt.Errorf("blocked redirect to untrusted host: %s", req.URL.Host)
			}
			return nil
		},
	}
}

type workshopItemDTO struct {
	ID               string         `json:"id"`
	App              string         `json:"app"`
	Kind             string         `json:"kind"`
	Name             string         `json:"name"`
	Author           string         `json:"author"`
	Version          string         `json:"version"`
	Mode             string         `json:"mode"`
	Summary          string         `json:"summary"`
	Tags             []string       `json:"tags"`
	Swatches         []string       `json:"swatches"`
	Featured         bool           `json:"featured"`
	Downloads        int            `json:"downloads"`
	Likes            int            `json:"likes"`
	Installed        bool           `json:"installed"`
	DefaultScopes    []string       `json:"defaultScopes,omitempty"`
	IncludedScopes   []string       `json:"includedScopes,omitempty"`
	SupportedClients []string       `json:"supportedClients,omitempty"`
	SelectedScopes   []string       `json:"selectedScopes,omitempty"`
	SelectedClients  []string       `json:"selectedClients,omitempty"`
	WallpaperPreview string         `json:"wallpaperPreview,omitempty"`
	DownloadURL      string         `json:"downloadUrl,omitempty"`
	Format           string         `json:"format,omitempty"`
	PackageURL       string         `json:"packageUrl,omitempty"`
	SHA256           string         `json:"sha256,omitempty"`
	PluginID         string         `json:"pluginId,omitempty"`
	Theme            map[string]any `json:"theme,omitempty"`
	Payload          map[string]any `json:"payload,omitempty"`
	DIY              *skinDIYConfig `json:"diy,omitempty"`
}

func builtinFeaturedWorkshopItems() []workshopItemDTO {
	mk := func(id, kind, name, author, mode, summary string, tags, swatches []string, diy skinDIYConfig) workshopItemDTO {
		if diy.SplashPreset == "" {
			diy.SplashEnabled = true
			diy.SplashPreset = "minimal-fade"
		}
		d := normalizeSkinDIYConfig(diy)
		defScopes := defaultScopesForWorkshopKind(kind)
		return workshopItemDTO{
			ID:               id,
			App:              "ohlao-assistant",
			Kind:             kind,
			Name:             name,
			Author:           author,
			Version:          "1.0.0",
			Mode:             mode,
			Summary:          summary,
			Tags:             tags,
			Swatches:         swatches,
			Featured:         true,
			Downloads:        120,
			Likes:            36,
			DefaultScopes:    defScopes,
			SupportedClients: append([]string(nil), defaultSuiteSupportedClients...),
			DIY:              &d,
		}
	}
	// 双向对齐 ohlao-workshop 4~7 字纯中文短名与 v2.5 四大结构化分类（兼容旧分类测试种子）
	return []workshopItemDTO{
		mk("suite-frost-gold", "suite", "霜降黑金套装", "官方精选", "dark",
			"曜黑暖金整套方案：流光背景、徽章启动动画、丝滑光标与胶囊状态栏",
			[]string{"主题套装", "霜降黑金", "成套"},
			[]string{"#0B0A08", "#191611", "#E2BE68", "#DCC080"},
			skinDIYConfig{
				PackID: "frost-gold", WallpaperPreset: "frost-gold-atelier", WallpaperFit: "cover",
				FontFamily: "Maple Mono", FontSize: 14, FontLigatures: true, SmoothCursor: true, WindowAcrylic: true,
				BorderRadius: 12, GlassBlur: 14, BgOpacity: 92, StatuslineStyle: "pill",
				SplashEnabled: true, SplashPreset: "frost-gold-crest", SplashHero: "cmei", SplashTitle: "霜降黑金",
				CLIBannerEnabled: true, CliBannerStyle: "crest", SoundEnabled: true, SoundPack: "chime",
			}),
		mk("wallpaper-liquid-ice-aurora", "wallpaper", "液态冰晶背景", "官方精选", "light",
			"清爽冰蓝折射光斑桌面背景，仅替换背景图层不影响既有配色与状态栏",
			[]string{"桌面背景", "浅色毛玻璃", "独立模块"},
			[]string{"#F4F9FF", "#DFECFA", "#7CC4FA", "#007AFF"},
			skinDIYConfig{
				PackID: "liquid", WallpaperPreset: "liquid-ice-aurora", WallpaperFit: "cover",
				GlassBlur: 14, BgOpacity: 90,
			}),
		mk("wallpaper-warm-paper-ink", "wallpaper", "素构水墨背景", "官方精选", "light",
			"暖米宣纸与远山淡墨层次桌面背景，适合长时间阅读与编码",
			[]string{"桌面背景", "宣纸水墨", "低眩光"},
			[]string{"#FAF7F2", "#EFE9DE", "#C9C0B1", "#78716C"},
			skinDIYConfig{
				PackID: "bento", WallpaperPreset: "warm-paper-ink", WallpaperFit: "cover",
				GlassBlur: 8, BgOpacity: 92,
			}),
		mk("terminal-multi-statusline", "terminal", "多维信息状态栏", "官方精选", "dark",
			"分段展示模型、分组、缓存率、余额与上下文用量的终端状态栏配置",
			[]string{"终端状态栏", "Powerline", "独立模块"},
			[]string{"#1E1E2E", "#313244", "#CBA6F7", "#89B4FA"},
			skinDIYConfig{
				PackID: "catppuccin-mocha", StatuslineStyle: "powerline",
				StatuslineModules: []string{"brand", "group", "model", "cache", "balance", "ctxbar", "git"},
			}),
		mk("catppuccin-mocha-suite", "terminal-diy", "摩卡薰衣暗夜", "开源移植 · 工坊", "dark",
			"柔和摩卡 16 色 ANSI、语法高亮与分段状态栏组合方案",
			[]string{"开源经典", "Catppuccin", "Powerline"},
			[]string{"#1E1E2E", "#313244", "#CBA6F7", "#89B4FA"},
			skinDIYConfig{
				PackID: "catppuccin-mocha", FontFamily: "JetBrains Mono", FontSize: 14, FontLigatures: true,
				BorderRadius: 12, GlassBlur: 14, BgOpacity: 96, StatuslineStyle: "powerline",
				StatuslineModules: []string{"brand", "group", "model", "cache", "balance", "ctxbar", "git"},
			}),
		mk("tokyo-night-storm-suite", "terminal-diy", "东京夜雨霓虹", "开源移植 · 工坊", "dark",
			"东京暗夜蓝紫配色、JetBrains Mono 连字与霓虹状态栏方案",
			[]string{"开源经典", "Tokyo Night", "暗色"},
			[]string{"#1A1B26", "#24283B", "#7AA2F7", "#BB9AF7"},
			skinDIYConfig{
				PackID: "tokyo-night", FontFamily: "JetBrains Mono", FontSize: 14, FontLigatures: true,
				BorderRadius: 10, GlassBlur: 16, BgOpacity: 94, StatuslineStyle: "neon",
				StatuslineModules: []string{"brand", "model", "cache", "ctxbar", "git", "cost"},
			}),
		mk("nord-frost-minimal", "terminal-diy", "北欧极地冰霜", "开源移植 · 工坊", "dark",
			"北欧冰川低饱和灰蓝与精简状态栏，专注长时间编码会话",
			[]string{"开源经典", "Nord", "护眼极简"},
			[]string{"#2E3440", "#3B4252", "#88C0D0", "#81A1C1"},
			skinDIYConfig{
				PackID: "nord", FontFamily: "Cascadia Code", FontSize: 14, FontLigatures: true,
				BorderRadius: 8, GlassBlur: 8, BgOpacity: 100, StatuslineStyle: "minimal",
				StatuslineModules: []string{"brand", "cache", "balance", "ctxbar"},
			}),
		mk("dracula-pro-neon", "desktop-skin", "德古拉紫魅", "开源移植 · 工坊", "dark",
			"经典紫粉高对比配色、Fira Code 连字与桌面端卡片微光边框",
			[]string{"开源经典", "Dracula", "高对比"},
			[]string{"#282A36", "#343746", "#BD93F9", "#FF79C6"},
			skinDIYConfig{
				PackID: "dracula", AccentOverride: "#FF79C6", FontFamily: "Fira Code", FontSize: 14, FontLigatures: true,
				BorderRadius: 12, GlassBlur: 12, BgOpacity: 96, StatuslineStyle: "neon",
				CustomCSS: ":root { --ohlao-glow: rgba(255, 121, 198, 0.22); }",
			}),
		mk("ohlao-frost-gold-luxury", "desktop-skin", "霜降黑金旗舰", "官方精选", "dark",
			"暖金暗色毛玻璃、14px 圆角与胶囊状态栏桌面加终端联动配置",
			[]string{"黑金配色", "毛玻璃", "深色"},
			[]string{"#0B0A08", "#191611", "#E2BE68", "#DCC080"},
			skinDIYConfig{
				PackID: "frost-gold", FontFamily: "JetBrains Mono", FontSize: 14, FontLigatures: true,
				BorderRadius: 14, GlassBlur: 18, BgOpacity: 95, StatuslineStyle: "pill",
				StatuslineModules: []string{"brand", "group", "cache", "balance", "ctxbar", "cost"},
			}),
		mk("ohlao-cyber-statusline-pro", "statusline-preset", "极客全能状态栏", "官方精选", "dark",
			"模型、分组、缓存命中率、余额、上下文进度条与 Git 分支组合状态栏",
			[]string{"StatusLine", "效率工具", "多模块"},
			[]string{"#000000", "#090B10", "#38BDF8", "#A78BFA"},
			skinDIYConfig{
				PackID: "obsidian", StatuslineStyle: "powerline",
				StatuslineModules: []string{"brand", "group", "model", "cache", "balance", "ctxbar", "git", "cost"},
			}),
		mk("ohlao-arcade-squad-splash", "splash", "街机选角天团", "官方精选", "dark",
			"6 人角色斜切街机选角启动画面，支持锁定指定角色或随机轮换。",
			[]string{"启动动画", "角色选角", "高帧率"},
			[]string{"#101223", "#1B1F3B", "#38BDF8", "#F472B6"},
			skinDIYConfig{
				PackID: "obsidian", SplashEnabled: true, SplashPreset: "arcade-squad",
				SplashDurationMs: 2200, SplashTitle: "街机选角天团", SplashHero: "hajimi",
				SplashRoster: []string{"hajimi", "cmei", "gmei", "dafeiyu", "doubao", "kmei"},
				CLIBannerEnabled: true, CliBannerStyle: "arcade", FontLigatures: true,
			}),
		mk("ohlao-frost-gold-crest-splash", "splash", "霜降黑金徽章", "官方精选", "dark",
			"黑金徽章样式启动画面，低眩光柔和过渡，适配霜降黑金主题",
			[]string{"启动动画", "霜降黑金", "徽章"},
			[]string{"#090A0D", "#141720", "#D9B65B", "#F0D27A"},
			skinDIYConfig{
				PackID: "frost-gold", FontFamily: "Maple Mono", SplashEnabled: true, SplashPreset: "frost-gold-crest",
				SplashDurationMs: 1800, SplashTitle: "霜降黑金", CLIBannerEnabled: true, CliBannerStyle: "crest", FontLigatures: true,
			}),
		mk("ohlao-mech-sound-pack", "sound", "机械青轴音效", "官方精选", "dark",
			"清脆段落机械轴反馈音效，覆盖任务完成、报错提醒、余额预警与缓存掉线事件",
			[]string{"提示音效", "机械轴", "零黑框"},
			[]string{"#1E1E2E", "#313244", "#38BDF8", "#34D399"},
			skinDIYConfig{
				PackID: "tokyo-night", SoundEnabled: true, SoundPack: "mechanical",
				SoundEvents: []string{"task_done", "task_error", "low_balance", "cache_drop"},
			}),
		mk("ohlao-geek-prompt-pack", "prompt", "极客终端提示符", "官方精选", "dark",
			"一键无损同步 Starship 调色板与赛博终端欢迎横幅，完整保留用户自定义模块",
			[]string{"终端提示符", "Starship", "无损同步"},
			[]string{"#1A1B26", "#24283B", "#7AA2F7", "#BB9AF7"},
			skinDIYConfig{
				PackID: "tokyo-night", PromptEngine: "starship", CLIBannerEnabled: true, CliBannerStyle: "cyber",
			}),
		mk("ohlao-zero-cfg-profile", "profile", "推荐默认配置包", "官方精选", "dark",
			"不含密钥的常用开发界面配置：摩卡暗夜主题、状态栏、提示音与终端提示符组合",
			[]string{"开发配置", "零密钥", "快速应用"},
			[]string{"#1E1E2E", "#313244", "#CBA6F7", "#A6E3A1"},
			skinDIYConfig{
				PackID: "catppuccin-mocha", FontFamily: "JetBrains Mono", FontSize: 14, FontLigatures: true,
				StatuslineStyle:   "powerline",
				StatuslineModules: []string{"brand", "group", "model", "cache", "balance", "ctxbar", "git"},
				SplashEnabled:     true, SplashPreset: "arcade-squad", SplashHero: "auto",
				CLIBannerEnabled: true, CliBannerStyle: "arcade",
				SoundEnabled: true, SoundPack: "arcade",
				SoundEvents: []string{"task_done", "task_error", "low_balance", "cache_drop"},
			}),
	}
}

func fetchWorkshopItemsOnline(kindFilter, queryFilter string) ([]workshopItemDTO, string, bool) {
	origins, _ := getWorkshopOrigins()
	cli := newWorkshopSafeHTTPClient(5 * time.Second)
	endpoints := []string{
		"/assistant-index.json",
		"/api/v1/index?app=ohlao-assistant",
		"/workshop-index.json",
	}

	for _, origin := range origins {
		base := strings.TrimRight(origin, "/")
		for _, epPath := range endpoints {
			u := base + epPath
			if !isAllowedWorkshopURL(u) {
				continue
			}
			resp, err := cli.Get(u)
			if err != nil {
				continue
			}
			body, rerr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
			resp.Body.Close()
			if rerr != nil || resp.StatusCode != http.StatusOK {
				continue
			}
			var parsed struct {
				Items []workshopItemDTO `json:"items"`
			}
			if json.Unmarshal(body, &parsed) != nil || len(parsed.Items) == 0 {
				continue
			}
			filtered := filterWorkshopItemsList(parsed.Items, kindFilter, queryFilter)
			return filtered, origin, false
		}
	}

	return filterWorkshopItemsList(builtinFeaturedWorkshopItems(), kindFilter, queryFilter), "builtin-fallback", true
}

func filterWorkshopItemsList(items []workshopItemDTO, kindFilter, queryFilter string) []workshopItemDTO {
	kf := strings.ToLower(strings.TrimSpace(kindFilter))
	qf := strings.ToLower(strings.TrimSpace(queryFilter))
	diy := loadSkinDIYConfig()
	st := loadSkinPersistedState()
	installedSet := map[string]bool{}
	if diy.InstalledWorkshopID != "" {
		installedSet[diy.InstalledWorkshopID] = true
	}
	for _, id := range st.InstalledWorkshopIDs {
		if id != "" {
			installedSet[id] = true
		}
	}

	out := make([]workshopItemDTO, 0, len(items))
	for _, it := range items {
		// 严格隔离创意工坊三大独立产品专区：排除智能体 (nisoo) 与独立桌宠 (pet/mascot)，仅展示 OHLAO 助手专区资产
		lapp := strings.ToLower(strings.TrimSpace(it.App))
		if lapp == "nisoo" || lapp == "erdai" || lapp == "aqi" || lapp == "pet" {
			continue
		}
		lk := strings.ToLower(strings.TrimSpace(it.Kind))
		switch lk {
		case "suite", "wallpaper", "splash", "terminal", "theme", "terminal-diy", "statusline-preset", "opencode-theme", "desktop-skin", "background", "font", "bundle", "sound", "prompt", "profile", "":
		default:
			continue
		}
		if kf != "" && kf != "all" {
			matched := false
			switch kf {
			case "suite":
				matched = lk == "suite" || lk == "desktop-skin" || lk == "bundle"
			case "wallpaper":
				matched = lk == "wallpaper" || lk == "background"
			case "terminal":
				matched = lk == "terminal" || lk == "terminal-diy" || lk == "statusline-preset" || lk == "sound" || lk == "prompt"
			default:
				matched = lk == kf
			}
			if !matched {
				continue
			}
		}
		if qf != "" {
			hay := strings.ToLower(it.ID + " " + it.Name + " " + it.Author + " " + it.Summary + " " + strings.Join(it.Tags, " "))
			if !strings.Contains(hay, qf) {
				continue
			}
		}
		if len(it.DefaultScopes) == 0 {
			it.DefaultScopes = defaultScopesForWorkshopKind(lk)
		}
		it.Installed = installedSet[it.ID]
		out = append(out, it)
	}
	return out
}

func extractDIYFromWorkshopItem(item workshopItemDTO, current skinDIYConfig) (skinDIYConfig, string) {
	next := current
	if item.DIY != nil {
		if rawDIY, err := json.Marshal(item.DIY); err == nil {
			_ = json.Unmarshal(rawDIY, &next)
		}
	} else if len(item.Payload) > 0 {
		// 兼容 payload 内部嵌套 diy / profile.diy / terminalUX 或直接平铺 DIY / splash / sound / prompt 字段
		if subDIYRaw, err := json.Marshal(item.Payload["diy"]); err == nil && string(subDIYRaw) != "null" && len(subDIYRaw) > 2 {
			_ = json.Unmarshal(subDIYRaw, &next)
		} else if profMap, ok := item.Payload["profile"].(map[string]any); ok && len(profMap) > 0 {
			if pDIYRaw, err := json.Marshal(profMap["diy"]); err == nil && string(pDIYRaw) != "null" && len(pDIYRaw) > 2 {
				_ = json.Unmarshal(pDIYRaw, &next)
			}
			if tuxRaw, err := json.Marshal(profMap["terminalUX"]); err == nil && string(tuxRaw) != "null" && len(tuxRaw) > 2 {
				_ = json.Unmarshal(tuxRaw, &next)
			}
			if thmMap, okT := profMap["theme"].(map[string]any); okT {
				if ap, _ := thmMap["activePack"].(string); strings.TrimSpace(ap) != "" {
					next.PackID = strings.TrimSpace(ap)
				}
			}
		} else if fullRaw, err := json.Marshal(item.Payload); err == nil {
			_ = json.Unmarshal(fullRaw, &next)
		}
	}
	switch strings.ToLower(strings.TrimSpace(item.Kind)) {
	case "splash":
		next.SplashEnabled = true
		if next.SplashTitle == "" && item.Name != "" {
			next.SplashTitle = item.Name
		}
	case "sound":
		next.SoundEnabled = true
		if next.SoundPack == "" || next.SoundPack == "off" {
			next.SoundPack = "mechanical"
		}
	case "prompt":
		if next.PromptEngine == "" || next.PromptEngine == "off" {
			next.PromptEngine = "starship"
		}
	}

	// 兼容创意工坊标准 theme 作品（theme.vars / theme.customCss / theme.mode）
	if len(item.Theme) > 0 {
		if cssStr, ok := item.Theme["customCss"].(string); ok && strings.TrimSpace(cssStr) != "" && next.CustomCSS == "" {
			next.CustomCSS = cssStr
		}
		if varsMap, ok := item.Theme["vars"].(map[string]any); ok && len(varsMap) > 0 {
			getStr := func(k string) string {
				v, _ := varsMap[k].(string)
				return sanitizeSkinHexColor(v)
			}
			pal := &skinDIYPaletteOverride{
				Background: getStr("--background"),
				Surface:    getStr("--sidebar"),
				Card:       getStr("--card"),
				Foreground: getStr("--foreground"),
				Accent:     firstNonEmptyStr(getStr("--primary"), getStr("--accent")),
				Border:     getStr("--border"),
			}
			if pal.Background != "" || pal.Accent != "" || pal.Foreground != "" {
				next.Palette = pal
				if next.AccentOverride == "" && pal.Accent != "" {
					next.AccentOverride = pal.Accent
				}
			}
		}
	}

	next = normalizeSkinDIYConfig(next)
	// 安全隔离：外部创意工坊作品严禁设置本机盘符/file: 路径或非白名单外链媒体，仅放行白名单 https:// 工坊地址
	if !strings.HasPrefix(strings.ToLower(next.WallpaperURL), "https://") || !isAllowedWorkshopURL(next.WallpaperURL) {
		next.WallpaperURL = ""
	}
	if !strings.HasPrefix(strings.ToLower(next.SplashMediaURL), "https://") || !isAllowedWorkshopURL(next.SplashMediaURL) {
		next.SplashMediaURL = ""
	}
	next.InstalledWorkshopID = strings.TrimSpace(item.ID)

	packID := next.PackID
	if _, ok := findCraftSkinPack(packID); !ok {
		// 若作品直接以内置包名前缀命名（如 catppuccin-mocha-suite）或按深浅模式智能匹配基底包
		for _, p := range craftSkinPacks {
			if strings.HasPrefix(strings.ToLower(item.ID), p.ID) {
				packID = p.ID
				break
			}
		}
		if _, ok2 := findCraftSkinPack(packID); !ok2 {
			if strings.EqualFold(item.Mode, "dark") {
				packID = "obsidian"
			} else {
				packID = "liquid"
			}
		}
	}
	next.PackID = packID
	return next, packID
}

var (
	publishSecretTokenRe     = regexp.MustCompile(`(?i)\b(?:(?:sk|pak|uak|rk|pk|ak)[-_][A-Za-z0-9._-]{6,}|eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}|gh[pousr]_[A-Za-z0-9_]{10,}|github_pat_[A-Za-z0-9_]{12,}|AIza[0-9A-Za-z_-]{16,}|AKIA[0-9A-Z]{12,}|xox[baprs]-[A-Za-z0-9-]{10,}|hf_[A-Za-z0-9]{16,}|Bearer\s+[A-Za-z0-9._~+/=-]{6,})`)
	publishGenericAuthURIRe  = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^/\s"@]*:[^/\s"@]+@`)
	publishPEMPrivateKeyRe   = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`)
	publishSensitiveKVJSONRe = regexp.MustCompile(`(?i)"[^"]*(?:api[_-]?key|auth[_-]?token|access[_-]?token|refresh[_-]?token|session[_-]?token|client[_-]?secret|secret|password|passwd|private[_-]?key|cookie|authorization|bearer|jwt|credential|uak|pak)"\s*:\s*"[^"]+"`)
	publishProfileKeyNameRe  = regexp.MustCompile(`(?i)(?:^|[_-])(?:api[_-]?key|access[_-]?token|refresh[_-]?token|auth[_-]?token|secret|passwd|password|private[_-]?key|cookie|authorization|bearer|session[_-]?token|jwt|credential|client[_-]?secret|uak|pak)(?:$|[_-])`)
	publishEnvSecretKeyRe    = regexp.MustCompile(`(?i)(?:key|token|secret|pass|auth|cookie|bearer|jwt|credential|uak|pak)`)
	publishWinAbsPathRe      = regexp.MustCompile(`[A-Za-z]:\\[\\\S]+`)
	publishUnixHomeRe        = regexp.MustCompile(`(?:/Users/|/home/)[A-Za-z0-9._-]+(?:/[^\s"';)]*)?`)
)

func containsWorkshopProfileSecretLeak(raw []byte) bool {
	if len(raw) == 0 {
		return false
	}
	if publishSecretTokenRe.Match(raw) || publishGenericAuthURIRe.Match(raw) || publishPEMPrivateKeyRe.Match(raw) || publishSensitiveKVJSONRe.Match(raw) {
		return true
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return false
	}
	var walk func(v any, inEnvLike bool, depth int) bool
	walk = func(v any, inEnvLike bool, depth int) bool {
		if depth > 16 || v == nil {
			return false
		}
		switch node := v.(type) {
		case string:
			b := []byte(node)
			return publishSecretTokenRe.Match(b) || publishGenericAuthURIRe.Match(b) || publishPEMPrivateKeyRe.Match(b)
		case []any:
			for _, item := range node {
				if walk(item, inEnvLike, depth+1) {
					return true
				}
			}
		case map[string]any:
			for k, sub := range node {
				kLow := strings.ToLower(strings.TrimSpace(k))
				nonEmpty := false
				switch sv := sub.(type) {
				case string:
					st := strings.TrimSpace(sv)
					nonEmpty = st != "" && !strings.EqualFold(st, "<REDACTED>") && !strings.EqualFold(st, "[REDACTED]")
				case float64, bool:
					nonEmpty = true
				case map[string]any:
					nonEmpty = len(sv) > 0
				case []any:
					nonEmpty = len(sv) > 0
				}
				if nonEmpty && kLow != "envkeys" && kLow != "requiredenvkeys" {
					if publishProfileKeyNameRe.MatchString(k) || (inEnvLike && publishEnvSecretKeyRe.MatchString(k)) {
						return true
					}
					// env / headers / secrets 容器内禁止携带任何非空明文字符串值
					if inEnvLike {
						if sVal, okS := sub.(string); okS && strings.TrimSpace(sVal) != "" && !strings.EqualFold(strings.TrimSpace(sVal), "<REDACTED>") {
							return true
						}
					}
				}
				nextEnvLike := inEnvLike || kLow == "env" || kLow == "headers" || kLow == "secrets"
				if walk(sub, nextEnvLike, depth+1) {
					return true
				}
			}
		}
		return false
	}
	return walk(parsed, false, 0)
}

func scrubWorkshopPublishString(s string) string {
	s = publishSecretTokenRe.ReplaceAllString(s, "[REDACTED]")
	s = publishGenericAuthURIRe.ReplaceAllString(s, "[REDACTED]@")
	s = publishPEMPrivateKeyRe.ReplaceAllString(s, "[REDACTED]")
	s = publishWinAbsPathRe.ReplaceAllString(s, "")
	s = publishUnixHomeRe.ReplaceAllString(s, "")
	return strings.TrimSpace(s)
}

// ---------- 12. 导出的 HTTP 接口与 CLI 命令入口 ----------

func apiSkinsState(w http.ResponseWriter, r *http.Request) {
	skinMu.Lock()
	resp := buildSkinsStateMap()
	skinMu.Unlock()
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func apiSkinsApply(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PackID          string    `json:"packId"`
		SuiteID         string    `json:"suiteId"`
		Targets         *[]string `json:"targets"`
		Scopes          []string  `json:"scopes"`
		IncludeElectron bool      `json:"includeElectron"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	if body.Targets != nil && len(*body.Targets) == 0 {
		skinMu.Lock()
		stateSnap := buildSkinsStateMap()
		skinMu.Unlock()
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      false,
			"error":   "请至少勾选 1 个要下发的目标客户端",
			"errors":  []string{"请至少勾选 1 个要下发的目标客户端"},
			"applied": []string{},
			"skipped": []string{},
			"state":   stateSnap,
		})
		return
	}
	var rawTargets []string
	if body.Targets != nil {
		rawTargets = *body.Targets
	}
	resp, code := executeSkinsApplyWithScopes(body.PackID, body.SuiteID, rawTargets, body.IncludeElectron, body.Scopes)
	w.Header().Set("content-type", "application/json")
	if code != http.StatusOK {
		w.WriteHeader(code)
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func apiSkinsRestore(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Targets *[]string `json:"targets"`
		Scopes  []string  `json:"scopes"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	if body.Targets != nil && len(*body.Targets) == 0 {
		skinMu.Lock()
		stateSnap := buildSkinsStateMap()
		skinMu.Unlock()
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":       false,
			"error":    "请至少勾选 1 个要还原的目标客户端",
			"errors":   []string{"请至少勾选 1 个要还原的目标客户端"},
			"restored": []string{},
			"state":    stateSnap,
		})
		return
	}
	var rawTargets []string
	if body.Targets != nil {
		rawTargets = *body.Targets
	}
	resp := executeSkinsRestoreWithScopes(rawTargets, body.Scopes)
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}

func apiSkinsDIYGet(w http.ResponseWriter, r *http.Request) {
	skinMu.Lock()
	diy := loadSkinDIYConfig()
	skinMu.Unlock()
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":                true,
		"diy":               diy,
		"suites":            builtinCraftSuites(),
		"wallpapers":        builtinWallpaperPresets(),
		"statuslinePreview": renderSkinStatuslinePreview(diy),
		"options": map[string]any{
			"fonts":             recommendedDIYFonts,
			"wallpaperPresets":  builtinWallpaperPresets(),
			"wallpaperFits":     skinAllowedWallpaperFits,
			"chatColumnStyles":  skinAllowedChatColumnStyles,
			"cursorShapes":      skinAllowedCursorShapes,
			"scopes":            skinCanonicalScopes,
			"statuslineStyles":  allowedStatuslineStyles,
			"statuslineThemes":  allowedStatuslineThemes,
			"statuslineModules": allowedStatuslineMods,
			"splashPresets":     allowedSplashPresets,
			"splashHeroes":      skinAllowedSplashHeroes,
			"squadRoster":       skinAllowedSquadHeroIDs,
			"squadHeroes":       squadHeroCatalog,
			"soundPacks":        skinAllowedSoundPacks,
			"soundEvents":       skinAllowedSoundEvents,
			"cliBannerStyles":   skinAllowedCliBannerStyles,
			"promptEngines":     skinAllowedPromptEngines,
			"mascotSizes":       skinAllowedMascotSizes,
			"mascotMembers":     skinAllowedSquadHeroIDs,
			"customMascots":     loadCustomMascotsFromAntigravity(),
			"workshopKinds":     skinAllowedWorkshopKinds,
		},
	})
}

func apiSkinsDIYApply(w http.ResponseWriter, r *http.Request) {
	rawBody, _ := io.ReadAll(io.LimitReader(r.Body, 8*1024*1024))

	skinMu.Lock()
	defer skinMu.Unlock()

	curDIY := loadSkinDIYConfig()
	var env struct {
		DIYRaw          json.RawMessage `json:"diy"`
		PackID          string          `json:"packId"`
		SuiteID         string          `json:"suiteId"`
		Targets         *[]string       `json:"targets"`
		Scopes          []string        `json:"scopes"`
		IncludeElectron *bool           `json:"includeElectron"`
		ApplyNow        *bool           `json:"applyNow"`
		Reset           bool            `json:"reset"`
	}
	_ = json.Unmarshal(rawBody, &env)

	applyNow := !env.Reset
	if env.ApplyNow != nil {
		applyNow = *env.ApplyNow
	}
	if applyNow && env.Targets != nil && len(*env.Targets) == 0 {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      false,
			"error":   "请至少勾选 1 个要下发的目标客户端",
			"errors":  []string{"请至少勾选 1 个要下发的目标客户端"},
			"applied": []string{},
			"skipped": []string{},
			"state":   buildSkinsStateMap(),
		})
		return
	}

	scopes := parseSkinScopes(env.Scopes)
	hasExplicitScopes := len(env.Scopes) > 0

	var candidateDIY skinDIYConfig
	if env.Reset {
		candidateDIY = defaultSkinDIYConfig()
	} else if env.SuiteID != "" {
		if suite, okS := findCraftSuite(env.SuiteID); okS {
			candidateDIY = suiteToDIYConfig(suite, curDIY)
		} else {
			candidateDIY = curDIY
		}
		if len(env.DIYRaw) > 0 && string(env.DIYRaw) != "null" {
			_ = json.Unmarshal(env.DIYRaw, &candidateDIY)
		}
	} else if len(env.DIYRaw) > 0 && string(env.DIYRaw) != "null" {
		candidateDIY = curDIY
		_ = json.Unmarshal(env.DIYRaw, &candidateDIY)
	} else {
		// 支持前端直接平铺传 DIY 字段，未传字段沿用当前已存配置
		candidateDIY = curDIY
		_ = json.Unmarshal(rawBody, &candidateDIY)
	}
	if strings.TrimSpace(env.PackID) != "" {
		candidateDIY.PackID = strings.TrimSpace(env.PackID)
	}

	hasMascotKeys := rawJSONHasAnyMascotKey(rawBody)
	var nextDIY skinDIYConfig
	if env.Reset || !hasExplicitScopes {
		nextDIY = candidateDIY
	} else {
		nextDIY = mergeDIYByScopes(curDIY, candidateDIY, scopes)
		if hasMascotKeys {
			nextDIY.MascotEnabled = candidateDIY.MascotEnabled
			nextDIY.MascotMember = candidateDIY.MascotMember
			nextDIY.MascotQuickSwitch = candidateDIY.MascotQuickSwitch
			nextDIY.MascotHoverBar = candidateDIY.MascotHoverBar
			nextDIY.MascotBubble = candidateDIY.MascotBubble
			nextDIY.MascotSize = candidateDIY.MascotSize
			nextDIY.PetType = candidateDIY.PetType
			nextDIY.PixelPetPluginID = candidateDIY.PixelPetPluginID
			nextDIY.DesktopOverlay = candidateDIY.DesktopOverlay
			nextDIY = normalizeSkinDIYConfig(nextDIY)
		}
	}

	savedDIY, err := saveSkinDIYConfig(nextDIY)
	if err != nil {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error(), "errors": []string{err.Error()}})
		return
	}
	if env.Reset || scopes.Splash {
		if savedDIY.CLIBannerEnabled {
			bannerText := fmt.Sprintf("✦ %s · OHLAO Multi-Terminal Studio (%s)\n", savedDIY.SplashTitle, firstNonEmptyStr(savedDIY.PackID, "craft"))
			_ = atomicWriteFile(filepath.Join(skinDataRootDir(), "cli-banner.txt"), []byte(bannerText), 0o600)
		} else {
			_ = os.Remove(filepath.Join(skinDataRootDir(), "cli-banner.txt"))
		}
	}

	applied := []string{}
	skipped := []string{}
	errs := []string{}
	st := loadSkinPersistedState()
	incElec := st.IncludeElectron
	if env.IncludeElectron != nil {
		incElec = *env.IncludeElectron
	}
	targetPack := firstNonEmptyStr(env.PackID, savedDIY.PackID, st.ActivePack, "liquid")
	if env.Reset || (scopes.Terminal && savedDIY.PromptEngine == "off") {
		mf := loadSkinBackupManifest()
		cleanedAny := false
		for _, pe := range []string{"powershell", "starship", "oh-my-posh"} {
			if _, has := mf.Records[pe]; has {
				if did, _ := restoreSkinSingleTarget(pe, &mf); did {
					cleanedAny = true
					delete(st.AppliedTargets, pe)
				}
			}
		}
		if cleanedAny {
			_ = saveSkinBackupManifest(mf)
			_ = saveSkinPersistedState(st)
		}
	}
	if applyNow {
		if _, ok := findCraftSkinPack(targetPack); !ok {
			targetPack = "liquid"
		}
		var targetsForApply []string
		if env.Targets != nil {
			targetsForApply = append([]string(nil), (*env.Targets)...)
		}
		applyRes, _ := executeSkinsApplyWithScopesLocked(targetPack, env.SuiteID, targetsForApply, incElec, savedDIY, scopes)
		if a, ok := applyRes["applied"].([]string); ok {
			applied = a
		}
		if s, ok := applyRes["skipped"].([]string); ok {
			skipped = s
		}
		if e, ok := applyRes["errors"].([]string); ok {
			errs = e
		}
	}
	// 当请求显式提交了看板娘设置且本轮尚未通过 scopes.All 对 antigravity 写入看板娘字段时，立即将 6 项看板娘偏好写入 user/config.json 并对齐时间戳
	if !env.Reset && hasMascotKeys {
		agAppliedInList := false
		for _, a := range applied {
			if a == "antigravity" {
				agAppliedInList = true
				break
			}
		}
		agMascotAlreadySynced := applyNow && scopes.All && agAppliedInList
		if !agMascotAlreadySynced && (env.Targets == nil || sliceHasNormalizedTarget(*env.Targets, "antigravity")) {
			if merr := syncMascotPrefsToAntigravityLocked(savedDIY); merr != nil {
				errs = append(errs, "antigravity mascot: "+merr.Error())
			} else if !agAppliedInList {
				applied = append(applied, "antigravity")
			}
		}
		if refreshed, rerr := saveSkinDIYConfig(savedDIY); rerr == nil {
			savedDIY = refreshed
		}
	} else {
		for _, a := range applied {
			if a == "antigravity" {
				if refreshed, rerr := saveSkinDIYConfig(savedDIY); rerr == nil {
					savedDIY = refreshed
				}
				break
			}
		}
	}

	agPresetLabel := ""
	for _, a := range applied {
		if a == "antigravity" {
			if p, ok := findCraftSkinPack(targetPack); ok {
				agPresetLabel = "OHLAO Craft · " + p.Name
			}
			break
		}
	}
	go syncPetOverlayWithDIY(savedDIY)
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":                len(errs) == 0,
		"diy":               savedDIY,
		"scopes":            scopes.List,
		"statuslinePreview": renderSkinStatuslinePreview(savedDIY),
		"applied":           applied,
		"skipped":           skipped,
		"receipt":           buildSkinApplyReceipt(applied, skipped, agPresetLabel, false),
		"errors":            errs,
		"state":             buildSkinsStateMap(),
	})
}

func sliceHasNormalizedTarget(list []string, want string) bool {
	for _, x := range list {
		n := normalizeSkinTargetID(x)
		if n == want || n == "all" {
			return true
		}
	}
	return false
}

func apiWorkshopItems(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	q := r.URL.Query().Get("q")
	items, source, offline := fetchWorkshopItemsOnline(kind, q)

	skinMu.Lock()
	diy := loadSkinDIYConfig()
	st := loadSkinPersistedState()
	skinMu.Unlock()

	installedIDs := append([]string(nil), st.InstalledWorkshopIDs...)
	if diy.InstalledWorkshopID != "" {
		installedIDs = appendUniqueString(installedIDs, diy.InstalledWorkshopID)
	}
	if installedIDs == nil {
		installedIDs = []string{}
	}

	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":              true,
		"source":          source,
		"offlineFallback": offline,
		"installedId":     diy.InstalledWorkshopID,
		"installedIds":    installedIDs,
		"count":           len(items),
		"items":           items,
	})
}

func apiWorkshopInstall(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID              string           `json:"id"`
		Item            *workshopItemDTO `json:"item"`
		Targets         *[]string        `json:"targets"`
		Scopes          []string         `json:"scopes"`
		IncludeElectron *bool            `json:"includeElectron"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(io.LimitReader(r.Body, 2*1024*1024)).Decode(&body)
	}
	if body.Targets != nil && len(*body.Targets) == 0 {
		skinMu.Lock()
		stateSnap := buildSkinsStateMap()
		skinMu.Unlock()
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":      false,
			"error":   "请至少勾选 1 个要下发的目标客户端",
			"errors":  []string{"请至少勾选 1 个要下发的目标客户端"},
			"applied": []string{},
			"skipped": []string{},
			"state":   stateSnap,
		})
		return
	}

	var chosen *workshopItemDTO
	if body.Item != nil && (body.Item.ID != "" || body.Item.Name != "") {
		c := *body.Item
		if c.ID == "" {
			c.ID = "workshop-custom"
		}
		chosen = &c
	} else {
		wantID := strings.TrimSpace(body.ID)
		if wantID == "" {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "errors": []string{"缺少工坊作品 id"}})
			return
		}
		// 1. 先尝试从白名单云端下载单品详情，失败则查索引及离线内置库
		origins, _ := getWorkshopOrigins()
		cli := newWorkshopSafeHTTPClient(5 * time.Second)
		for _, origin := range origins {
			dlURL := strings.TrimRight(origin, "/") + "/api/v1/items/" + neturl.PathEscape(wantID) + "/download"
			if !isAllowedWorkshopURL(dlURL) {
				continue
			}
			resp, err := cli.Get(dlURL)
			if err != nil {
				continue
			}
			raw, rerr := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
			resp.Body.Close()
			if rerr == nil && resp.StatusCode == http.StatusOK {
				var it workshopItemDTO
				if json.Unmarshal(raw, &it) == nil && it.ID != "" {
					chosen = &it
					break
				}
			}
		}
		if chosen == nil {
			items, _, _ := fetchWorkshopItemsOnline("all", "")
			for i := range items {
				if items[i].ID == wantID {
					chosen = &items[i]
					break
				}
			}
		}
		if chosen == nil {
			for _, b := range builtinFeaturedWorkshopItems() {
				if b.ID == wantID {
					bCopy := b
					chosen = &bCopy
					break
				}
			}
		}
	}

	if chosen == nil {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "errors": []string{"未找到指定的创意工坊作品: " + body.ID}})
		return
	}

	skinMu.Lock()
	defer skinMu.Unlock()

	rawScopes := body.Scopes
	if len(rawScopes) == 0 && len(chosen.SelectedScopes) > 0 {
		rawScopes = chosen.SelectedScopes
	}
	if len(rawScopes) == 0 && len(chosen.DefaultScopes) > 0 {
		rawScopes = chosen.DefaultScopes
	}
	if len(rawScopes) == 0 {
		rawScopes = defaultScopesForWorkshopKind(chosen.Kind)
	}
	effScopes := parseSkinScopes(rawScopes)

	curDIY := loadSkinDIYConfig()
	candidateDIY, packID := extractDIYFromWorkshopItem(*chosen, curDIY)
	nextDIY := mergeDIYByScopes(curDIY, candidateDIY, effScopes)
	nextDIY.InstalledWorkshopID = strings.TrimSpace(chosen.ID)
	savedDIY, err := saveSkinDIYConfig(nextDIY)
	if err != nil {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "errors": []string{err.Error()}})
		return
	}

	if effScopes.Splash && (savedDIY.CLIBannerEnabled || (savedDIY.CliBannerStyle != "" && savedDIY.CliBannerStyle != "none")) {
		bannerText := fmt.Sprintf("✦ %s · OHLAO Multi-Terminal Studio (%s)\n", savedDIY.SplashTitle, firstNonEmptyStr(savedDIY.PackID, packID))
		_ = atomicWriteFile(filepath.Join(skinDataRootDir(), "cli-banner.txt"), []byte(bannerText), 0o600)
	}
	st := loadSkinPersistedState()
	incElec := st.IncludeElectron
	if body.IncludeElectron != nil {
		incElec = *body.IncludeElectron
	}
	var installTargets []string
	if body.Targets != nil {
		installTargets = append([]string(nil), (*body.Targets)...)
	} else if len(chosen.SelectedClients) > 0 {
		installTargets = append([]string(nil), chosen.SelectedClients...)
	}

	suiteID := ""
	if strings.EqualFold(chosen.Kind, "suite") {
		suiteID = chosen.ID
	}
	applyRes, _ := executeSkinsApplyWithScopesLocked(packID, suiteID, installTargets, incElec, savedDIY, effScopes)

	// 持久化记录该工坊作品已安装状态及其生效模块，供卡片 [一键卸载] 秒级回退
	st = loadSkinPersistedState()
	st.InstalledWorkshopIDs = appendUniqueString(st.InstalledWorkshopIDs, chosen.ID)
	if st.WorkshopItemScopes == nil {
		st.WorkshopItemScopes = map[string][]string{}
	}
	st.WorkshopItemScopes[chosen.ID] = effScopes.List
	_ = saveSkinPersistedState(st)

	emit(fmt.Sprintf("已从创意工坊安装「%s」（%s）", firstNonEmptyStr(chosen.Name, chosen.ID), strings.Join(effScopes.List, "+")), "ok")
	w.Header().Set("content-type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":          applyRes["ok"],
		"installedId": chosen.ID,
		"packId":      packID,
		"scopes":      effScopes.List,
		"applied":     applyRes["applied"],
		"skipped":     applyRes["skipped"],
		"errors":      applyRes["errors"],
		"diy":         savedDIY,
		"state":       buildSkinsStateMap(),
	})
}

func apiWorkshopPublish(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title         string          `json:"title"`
		Name          string          `json:"name"`
		Author        string          `json:"author"`
		Summary       string          `json:"summary"`
		Kind          string          `json:"kind"`
		App           string          `json:"app"`
		PetType       string          `json:"petType"`
		Format        string          `json:"format"`
		SourceRepoURL string          `json:"sourceRepoUrl"`
		MediaBase64   string          `json:"mediaBase64"`
		MediaExt      string          `json:"mediaExt"`
		Targets       []string        `json:"targets"`
		Tags          []string        `json:"tags"`
		PackID        string          `json:"packId"`
		DIYRaw        json.RawMessage `json:"diy"`
		ProfileRaw    json.RawMessage `json:"profile"`
	}
	var rawBody []byte
	if r.Body != nil {
		// 对齐 apiSkinsDIYApply 的 8MB 上限（兼容 6MB Base64 自定义启动媒体与 JSON 封装开销）
		var rerr error
		rawBody, rerr = io.ReadAll(io.LimitReader(r.Body, 8*1024*1024+1))
		if rerr != nil {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "读取投稿请求失败"})
			return
		}
		if len(rawBody) > 8*1024*1024 {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "投稿载荷超过 8MB 上限，请压缩启动媒体后重试"})
			return
		}
		if len(bytes.TrimSpace(rawBody)) > 0 {
			if jerr := json.Unmarshal(rawBody, &body); jerr != nil {
				w.Header().Set("content-type", "application/json")
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "无效的 JSON 请求格式"})
				return
			}
		}
	}

	kind := strings.ToLower(strings.TrimSpace(body.Kind))
	switch kind {
	case "suite", "wallpaper", "splash", "terminal", "terminal-diy", "statusline-preset", "opencode-theme", "desktop-skin", "theme", "sound", "prompt", "profile", "bundle", "mascot", "pet-skin", "pet-motion", "font", "background":
	case "editor":
		kind = "font"
	case "statusline":
		kind = "statusline-preset"
	case "chat-column":
		kind = "suite"
	default:
		kind = "suite"
	}

	// profile 快照投稿执行严格二次密钥扫描门禁：一旦发现 sk- / JWT / 敏感键直接 400 阻断
	if kind == "profile" && (containsWorkshopProfileSecretLeak(rawBody) || containsWorkshopProfileSecretLeak(body.ProfileRaw)) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "安全门禁阻断：检测到 profile 载荷包含疑似明文密钥或敏感凭据"})
		return
	}
	if len(body.ProfileRaw) > 0 && containsWorkshopProfileSecretLeak(body.ProfileRaw) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "安全门禁阻断：检测到 profile 字段包含疑似明文密钥或敏感凭据"})
		return
	}

	title := scrubWorkshopPublishString(firstNonEmptyStr(body.Title, body.Name))
	if title == "" {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": "请填写作品标题"})
		return
	}
	author := scrubWorkshopPublishString(firstNonEmptyStr(body.Author, "OHLAO 社区创作者"))
	summary := scrubWorkshopPublishString(body.Summary)

	skinMu.Lock()
	st := loadSkinPersistedState()
	diy := loadSkinDIYConfig()
	skinMu.Unlock()

	// 优先合并前端请求实时传入的 diy 草稿与 packId，避免未点击保存即投稿时丢失当前表单修改
	if len(body.DIYRaw) > 0 && string(bytes.TrimSpace(body.DIYRaw)) != "null" {
		_ = json.Unmarshal(body.DIYRaw, &diy)
	}
	reqPackID := strings.TrimSpace(body.PackID)
	if reqPackID != "" {
		diy.PackID = reqPackID
	}
	diy = normalizeSkinDIYConfig(diy)

	baseID := firstNonEmptyStr(reqPackID, diy.PackID, st.ActivePack, "liquid")
	basePack, ok := findCraftSkinPack(baseID)
	if !ok {
		basePack = craftSkinPacks[0]
	}
	diy.PackID = basePack.ID
	effPack := effectivePackWithDIY(basePack, diy)

	// 严禁携带任何本机绝对路径或非白名单媒体路径
	pubDIY := diy
	pubDIY.InstalledWorkshopID = ""
	pubDIY.UpdatedAt = ""
	if !strings.HasPrefix(strings.ToLower(pubDIY.WallpaperURL), "https://") {
		pubDIY.WallpaperURL = ""
	}
	if !isAllowedWorkshopURL(pubDIY.SplashMediaURL) {
		pubDIY.SplashMediaURL = ""
	}
	pubDIY.SplashMediaDataURL = ""
	pubDIY.SplashTitle = scrubWorkshopPublishString(pubDIY.SplashTitle)
	pubDIY.CustomCSS = scrubWorkshopPublishString(sanitizeSkinCustomCSS(pubDIY.CustomCSS))

	cleanTags := make([]string, 0, len(body.Tags)+2)
	for _, t := range body.Tags {
		ct := scrubWorkshopPublishString(t)
		if ct != "" && len(cleanTags) < 6 {
			cleanTags = append(cleanTags, ct)
		}
	}
	if len(cleanTags) == 0 {
		switch kind {
		case "sound":
			cleanTags = []string{"提示音效", effPack.Name}
		case "prompt":
			cleanTags = []string{"终端提示符", effPack.Name}
		case "profile":
			cleanTags = []string{"开发快照", effPack.Name}
		default:
			cleanTags = []string{"终端DIY", effPack.Name}
		}
	}

	payloadEnvelope := map[string]any{
		"diy": pubDIY,
	}
	if kind == "profile" {
		if len(body.ProfileRaw) > 0 && string(bytes.TrimSpace(body.ProfileRaw)) != "null" {
			var parsedProf map[string]any
			if json.Unmarshal(body.ProfileRaw, &parsedProf) == nil && len(parsedProf) > 0 {
				payloadEnvelope["profile"] = parsedProf
			}
		}
		if _, hasProf := payloadEnvelope["profile"]; !hasProf {
			payloadEnvelope["profile"] = map[string]any{
				"schema": "ohlao-profile-v1",
				"theme":  map[string]any{"activePack": effPack.ID, "includeElectron": false},
				"diy":    pubDIY,
			}
		}
	}

	vars := buildAntigravityThemeVars(effPack, pubDIY)
	submitApp := "ohlao-assistant"
	if kind == "mascot" || kind == "pet-skin" || kind == "pet-motion" {
		submitApp = "pet"
	}
	submitPayload := map[string]any{
		"app":           submitApp,
		"kind":          kind,
		"name":          title,
		"author":        author,
		"version":       "1.0.0",
		"mode":          effPack.Mode,
		"summary":       summary,
		"tags":          cleanTags,
		"swatches":      effPack.Swatches,
		"defaultScopes": defaultScopesForWorkshopKind(kind),
		"diy":           pubDIY,
		"payload":       payloadEnvelope,
		"theme": map[string]any{
			"mode":      effPack.Mode,
			"vars":      vars,
			"customCss": pubDIY.CustomCSS,
		},
	}
	if strings.TrimSpace(body.Format) != "" {
		submitPayload["format"] = strings.ToLower(strings.TrimSpace(body.Format))
	}
	if srcRepo := strings.TrimSpace(body.SourceRepoURL); strings.HasPrefix(strings.ToLower(srcRepo), "https://") {
		submitPayload["sourceRepoUrl"] = srcRepo
		submitPayload["sourceUrl"] = srcRepo
		submitPayload["attribution"] = true
	}
	if len(body.Targets) > 0 {
		submitPayload["supportedClients"] = body.Targets
	}
	if submitApp == "pet" {
		pt := strings.ToLower(strings.TrimSpace(body.PetType))
		if pt != "3d" && pt != "pixel" && pt != "live2d" {
			pt = "3d"
		}
		submitPayload["pet"] = map[string]any{
			"schema":    "ohlao-pet-v1",
			"name":      title,
			"petType":   pt,
			"roleTitle": firstNonEmptyStr(summary, "社区桌宠角色"),
			"tagline":   firstNonEmptyStr(summary, title),
			"accent":    effPack.Accent,
			"motions":   []string{"idle", "waking", "working", "cheer"},
		}
	}
	if mb := strings.TrimSpace(body.MediaBase64); mb != "" {
		submitPayload["mediaBase64"] = mb
		ext := strings.ToLower(strings.TrimSpace(body.MediaExt))
		if ext == "" {
			if comma := strings.IndexByte(mb, ','); comma > 0 {
				hdr := strings.ToLower(mb[:comma])
				switch {
				case strings.Contains(hdr, "image/png"):
					ext = ".png"
				case strings.Contains(hdr, "image/jpeg"), strings.Contains(hdr, "image/jpg"):
					ext = ".jpg"
				case strings.Contains(hdr, "image/webp"):
					ext = ".webp"
				case strings.Contains(hdr, "image/gif"):
					ext = ".gif"
				case strings.Contains(hdr, "video/mp4"):
					ext = ".mp4"
				case strings.Contains(hdr, "video/webm"):
					ext = ".webm"
				case strings.Contains(hdr, "application/zip"), strings.Contains(hdr, "octet-stream"):
					ext = ".agtheme"
				}
			}
		}
		if ext != "" {
			submitPayload["mediaExt"] = ext
		}
	} else if kind == "splash" && diy.SplashMediaDataURL != "" {
		if comma := strings.IndexByte(diy.SplashMediaDataURL, ','); comma > 0 {
			hdr := strings.ToLower(diy.SplashMediaDataURL[:comma])
			submitPayload["mediaBase64"] = diy.SplashMediaDataURL
			switch {
			case strings.Contains(hdr, "image/png"):
				submitPayload["mediaExt"] = ".png"
			case strings.Contains(hdr, "image/jpeg") || strings.Contains(hdr, "image/jpg"):
				submitPayload["mediaExt"] = ".jpg"
			case strings.Contains(hdr, "image/webp"):
				submitPayload["mediaExt"] = ".webp"
			case strings.Contains(hdr, "video/mp4"):
				submitPayload["mediaExt"] = ".mp4"
			case strings.Contains(hdr, "video/webm"):
				submitPayload["mediaExt"] = ".webm"
			}
		}
	}

	origins, _ := getWorkshopOrigins()
	cli := newWorkshopSafeHTTPClient(6 * time.Second)
	var lastErr string

	postOnce := func(origin string, payload map[string]any) (int, map[string]any, error) {
		submitURL := strings.TrimRight(origin, "/") + "/api/v1/submit"
		if !isAllowedWorkshopURL(submitURL) {
			return 0, nil, fmt.Errorf("blocked workshop url: %s", submitURL)
		}
		rawBytes, err := json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
		req, err := http.NewRequest(http.MethodPost, submitURL, bytes.NewReader(rawBytes))
		if err != nil {
			return 0, nil, err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := cli.Do(req)
		if err != nil {
			return 0, nil, err
		}
		respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
		resp.Body.Close()
		var parsed map[string]any
		_ = json.Unmarshal(respBytes, &parsed)
		return resp.StatusCode, parsed, nil
	}

	for _, origin := range origins {
		code, parsed, err := postOnce(origin, submitPayload)
		if err != nil {
			lastErr = err.Error()
			continue
		}
		errCode, _ := parsed["error"].(string)
		// 仅当远端旧版节点明确返回 unsupported_kind 时才回退为 theme 信封，且严禁将 app 改为 shared 以防跨专区污染；
		// 凡 profile_contains_secret / invalid_media_signature 等业务或安全校验 400 一律原样返回阻断！
		if code == http.StatusBadRequest && strings.EqualFold(strings.TrimSpace(errCode), "unsupported_kind") && kind != "theme" {
			compatPayload := map[string]any{
				"app":      "ohlao-assistant",
				"kind":     "theme",
				"name":     title,
				"author":   author,
				"version":  "1.0.0",
				"mode":     effPack.Mode,
				"summary":  summary,
				"tags":     cleanTags,
				"swatches": effPack.Swatches,
				"theme":    submitPayload["theme"],
			}
			code, parsed, err = postOnce(origin, compatPayload)
			if err != nil {
				lastErr = err.Error()
				continue
			}
			errCode, _ = parsed["error"].(string)
		}
		if code >= 200 && code < 300 {
			idStr, _ := parsed["id"].(string)
			statusStr, _ := parsed["status"].(string)
			msgStr, _ := parsed["message"].(string)
			emit("已提交 DIY 作品「"+title+"」至创意工坊", "ok")
			w.Header().Set("content-type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":      true,
				"id":      idStr,
				"status":  firstNonEmptyStr(statusStr, "pending"),
				"message": firstNonEmptyStr(msgStr, "投稿已提交至创意工坊，审核通过后展示"),
				"origin":  origin,
			})
			return
		}
		errDetail, _ := parsed["detail"].(string)
		errMsg, _ := parsed["message"].(string)
		resolvedErr := firstNonEmptyStr(errDetail, errMsg, errCode, fmt.Sprintf("HTTP %d", code))
		// 4xx 客户端校验/安全拦截属于确定性拒绝，直接透传状态码与错误详情，不再盲试备用节点
		if code >= 400 && code < 500 {
			w.Header().Set("content-type", "application/json")
			w.WriteHeader(code)
			respMap := map[string]any{
				"ok":    false,
				"error": resolvedErr,
			}
			if errCode != "" {
				respMap["code"] = errCode
			}
			_ = json.NewEncoder(w).Encode(respMap)
			return
		}
		lastErr = resolvedErr
	}

	w.Header().Set("content-type", "application/json")
	w.WriteHeader(http.StatusBadGateway)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":    false,
		"error": firstNonEmptyStr(lastErr, "连接创意工坊服务器失败"),
	})
}

func cliSkin(args []string) int {
	loadSettings()
	asJSON := false
	doList := false
	doRestore := false
	includeElectron := false
	var targets []string
	var scopes []string
	var packArg string

	addCSV := func(dst *[]string, val string) {
		for _, part := range strings.Split(val, ",") {
			if p := strings.TrimSpace(part); p != "" {
				*dst = append(*dst, p)
			}
		}
	}

	for i := 0; i < len(args); i++ {
		a := strings.TrimSpace(args[i])
		switch {
		case a == "--json":
			asJSON = true
		case a == "--list" || a == "-l" || a == "list":
			doList = true
		case a == "--restore" || a == "-r" || a == "restore" || a == "reset" || a == "remove" || a == "uninstall" || a == "--remove" || a == "--uninstall":
			doRestore = true
		case a == "--include-electron" || a == "--electron":
			includeElectron = true
		case a == "--target" || a == "--targets" || a == "-t":
			if i+1 < len(args) {
				i++
				addCSV(&targets, args[i])
			}
		case strings.HasPrefix(a, "--target="):
			addCSV(&targets, strings.TrimPrefix(a, "--target="))
		case strings.HasPrefix(a, "--targets="):
			addCSV(&targets, strings.TrimPrefix(a, "--targets="))
		case a == "--scope" || a == "--scopes" || a == "-s":
			if i+1 < len(args) {
				i++
				addCSV(&scopes, args[i])
			}
		case strings.HasPrefix(a, "--scope="):
			addCSV(&scopes, strings.TrimPrefix(a, "--scope="))
		case strings.HasPrefix(a, "--scopes="):
			addCSV(&scopes, strings.TrimPrefix(a, "--scopes="))
		case a == "--help" || a == "-h" || a == "help":
			fmt.Println(`用法:
  ohlao skin --list [--json]                                       列出主题套装、13 套配色库与客户端状态
  ohlao skin <packId|suiteId> [--scope all|wallpaper|splash]       按所选模块与目标客户端下发配置
  ohlao skin remove [--scope wallpaper|splash|all] [--target id]   一键卸载指定模块或完整还原原始外观`)
			return 0
		case a == "apply":
		default:
			if strings.HasPrefix(a, "-") {
				fmt.Fprintf(os.Stderr, "未知参数: %s\n", a)
				return 1
			}
			if packArg == "" {
				packArg = a
			}
		}
	}

	if len(args) == 0 || (doList && !doRestore && packArg == "") {
		skinMu.Lock()
		st := buildSkinsStateMap()
		skinMu.Unlock()
		if asJSON {
			b, _ := marshalJSONPrettyNoEscape(st)
			fmt.Println(string(b))
			return 0
		}
		active, _ := st["activePack"].(string)
		fmt.Println("OHLAO 外观与换肤中心 — 内置 13 套配色库 (Craft 原创 + 开源经典):")
		for _, p := range craftSkinPacks {
			mark := " "
			if p.ID == active {
				mark = "*"
			}
			modeLabel := "浅色"
			if p.Mode == "dark" {
				modeLabel = "深色"
			}
			catLabel := "Craft"
			if p.Category == "opensource" {
				catLabel = "开源 "
			}
			fmt.Printf("  %s %-18s [%s/%s] %s — %s (主色 %s / 背景 %s)\n",
				mark, p.ID, catLabel, modeLabel, p.Name, p.Subtitle, p.Accent, p.Background)
		}
		fmt.Println("\n目标客户端检测:")
		if tlist, ok := st["targets"].([]skinTargetStatus); ok {
			for _, t := range tlist {
				inst := "未装"
				if t.Installed {
					inst = "已装"
				}
				layerLabel := "原生层"
				if t.Layer == "electron" {
					layerLabel = "桌面壳"
				}
				cur := firstNonEmptyStr(t.CurrentTheme, "默认")
				fmt.Printf("  %-22s [%s/%s] 当前=%-24s %s\n", t.Name+" ("+t.ID+")", inst, layerLabel, cur, t.Note)
			}
		}
		return 0
	}

	if doRestore {
		res := executeSkinsRestoreWithScopes(targets, scopes)
		if asJSON {
			b, _ := marshalJSONPrettyNoEscape(res)
			fmt.Println(string(b))
		} else {
			restored, _ := res["restored"].([]string)
			errs, _ := res["errors"].([]string)
			if len(restored) > 0 {
				fmt.Printf("已无损还原: %s\n", strings.Join(restored, ", "))
			} else {
				fmt.Println("无需还原（当前未检测到匹配模块的换肤改动）")
			}
			for _, e := range errs {
				fmt.Fprintf(os.Stderr, "错误: %s\n", e)
			}
		}
		if ok, _ := res["ok"].(bool); !ok {
			return 1
		}
		return 0
	}

	res, code := executeSkinsApplyWithScopes(packArg, "", targets, includeElectron, scopes)
	if asJSON {
		b, _ := marshalJSONPrettyNoEscape(res)
		fmt.Println(string(b))
	} else {
		applied, _ := res["applied"].([]string)
		skipped, _ := res["skipped"].([]string)
		errs, _ := res["errors"].([]string)
		if code == http.StatusOK {
			fmt.Printf("已应用外观 [%s] -> 生效: %s\n", packArg, firstNonEmptyStr(strings.Join(applied, ", "), "无"))
			if len(skipped) > 0 {
				fmt.Printf("已跳过: %s\n", strings.Join(skipped, "; "))
			}
		}
		for _, e := range errs {
			fmt.Fprintf(os.Stderr, "错误: %s\n", e)
		}
	}
	if ok, _ := res["ok"].(bool); !ok || code != http.StatusOK {
		return 1
	}
	return 0
}
