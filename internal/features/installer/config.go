package installer

import (
	"regexp"
	"time"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
)

// Deps supplies narrow callbacks to avoid upward or cyclic dependencies with cockpit/insights/profile.
type Deps struct {
	ConfiguredExtraSessionDirs   func() []string
	CountEnvConflicts            func() int
	InspectExpiredProfileStashes func(now time.Time) (int64, int)
	PruneExpiredProfileStashes   func(now time.Time) (int64, int)
	RelaunchAntigravity          func() error
}

var (
	host = &appctx.Host{}
	deps Deps

	safeModelIdentRe   = regexp.MustCompile(`^[A-Za-z0-9._:/-]{1,96}$`)
	gateSkTokenRe      = regexp.MustCompile(`(?i)\b(?:sk|rk|pk|pak|uak|ak)[-_][A-Za-z0-9._-]{8,}`)
	gateBearerRe       = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{8,}`)
	gateBasicAuthURLRe = regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://[^/\s"@]*:[^/\s"@]+@`)
)

// RegisterExtraAllowedOpenHosts merges installer's official download domains into runtime's allowlist.
func RegisterExtraAllowedOpenHosts(dst map[string]bool) {
	if dst == nil {
		return
	}
	for _, ah := range extraBootstrapAllowedHosts {
		dst[ah] = true
	}
}

// Configure injects the shared runtime Host and optional feature callbacks.
func Configure(h *appctx.Host, d Deps) {
	if h != nil {
		host = h
		if h.AllowedOpenHTTPSHosts != nil {
			RegisterExtraAllowedOpenHosts(h.AllowedOpenHTTPSHosts())
		}
	}
	deps = d
}
