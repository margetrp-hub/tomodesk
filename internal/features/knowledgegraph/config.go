package knowledgegraph

import "github.com/margetrp-hub/tomodesk/internal/core/appctx"

var host = &appctx.Host{}

// Configure injects the shared runtime host into the knowledgegraph package.
func Configure(h *appctx.Host) {
	if h != nil {
		host = h
	}
}
