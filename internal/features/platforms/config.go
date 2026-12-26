package platforms

import (
	"github.com/margetrp-hub/tomodesk/internal/core/appctx"
)

// Deps holds optional runtime hook callbacks so test overrides in internal/runtime
// stay race-free without mutating package-level variables concurrently.
type Deps struct {
	OpenURI          func(uri string) error
	OpenCherryURI    func(uri string) error
	ZedSetUserEnv    func(name, val string) error
	ZedDeleteUserEnv func(name string) error
}

var (
	host = &appctx.Host{}
	deps Deps
)

// Configure injects the shared runtime Host and optional hook callbacks.
func Configure(h *appctx.Host, d Deps) {
	if h != nil {
		host = h
	}
	deps = d
}

func callOpenURI(uri string) error {
	if deps.OpenURI != nil {
		return deps.OpenURI(uri)
	}
	if OpenURIFunc != nil {
		return OpenURIFunc(uri)
	}
	return host.OpenURI(uri)
}

func callOpenCherryURI(uri string) error {
	if deps.OpenCherryURI != nil {
		return deps.OpenCherryURI(uri)
	}
	if OpenCherryURIFunc != nil {
		return OpenCherryURIFunc(uri)
	}
	return DefaultOpenCherryURI(uri)
}

func callZedSetUserEnv(name, val string) error {
	if deps.ZedSetUserEnv != nil {
		return deps.ZedSetUserEnv(name, val)
	}
	if ZedSetUserEnvHook != nil {
		return ZedSetUserEnvHook(name, val)
	}
	return DefaultZedSetUserEnv(name, val)
}

func callZedDeleteUserEnv(name string) error {
	if deps.ZedDeleteUserEnv != nil {
		return deps.ZedDeleteUserEnv(name)
	}
	if ZedDeleteUserEnvHook != nil {
		return ZedDeleteUserEnvHook(name)
	}
	return DefaultZedDeleteUserEnv(name)
}
