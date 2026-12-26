package embedded

import "embed"

// ThemeFS embeds the built-in theme, analytics sidecar, and mascot manifest assets.
//
//go:embed all:assets/theme
var ThemeFS embed.FS

// AgyFastFS embeds the MIT-licensed agy-fast Antigravity plugin assets.
//
//go:embed all:assets/agy-fast
var AgyFastFS embed.FS
