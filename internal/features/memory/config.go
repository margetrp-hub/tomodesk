package memory

import (
	"regexp"
	"strings"

	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
	"github.com/margetrp-hub/tomodesk/internal/core/billing"
)

type (
	HealthItem          = memoryHealthItem
	CleanCandidate      = memoryCleanCandidate
	HealthClientSummary = memoryHealthClientSummary
)

// TranslateCredential describes an API key credential usable for memory note translation.
type TranslateCredential struct {
	BaseURL  string
	APIKey   string
	Protocol string // "anthropic" | "responses" | "openai" | ""
	Model    string
}

// Deps injects minimal callbacks from peer features into the memory & statusline domain.
type Deps struct {
	DetectPlatformInstalled     func(id string) bool
	ConfiguredExtraSessionDirs  func() []string
	BillingFetcher              func(ep, key string) billing.Summary
	ExeResolver                 func() (string, error)
	ResolveTranslateCredentials func() []TranslateCredential
}

var (
	host = &appctx.Host{}
	deps Deps

	uuidStemRe = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

// Configure injects the shared runtime host and peer callbacks into the memory package.
func Configure(h *appctx.Host, d Deps) {
	if h != nil {
		host = h
	}
	deps = d
}

func hasFlag(args []string, name string) bool {
	for _, a := range args {
		if strings.EqualFold(strings.TrimSpace(a), name) {
			return true
		}
	}
	return false
}
