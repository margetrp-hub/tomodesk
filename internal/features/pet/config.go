package pet

import (
	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
)

var host = &appctx.Host{}

// Configure wires the shared runtime Host into the pet package.
func Configure(h *appctx.Host) {
	if h != nil {
		host = h
	}
}
