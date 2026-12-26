package web

import "embed"

// DistFS embeds the compiled React frontend bundle under web/dist.
//
//go:embed all:dist
var DistFS embed.FS
