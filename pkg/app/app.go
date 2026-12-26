package app

import (
	"github.com/margetrp-hub/tomodesk/internal/runtime"
	"github.com/margetrp-hub/tomodesk/pkg/edition"
)

// ApplyEdition configures the TomoDesk runtime with the supplied distribution edition.
func ApplyEdition(ed edition.Config) {
	runtime.ApplyEdition(ed)
}

// Run launches TomoDesk (CLI subcommand, desktop pet overlay, or native desktop GUI)
// using the supplied distribution edition configuration.
func Run(ed edition.Config) {
	runtime.Run(ed)
}
