//go:build !windows

package console

// AttachParentForCLI is a no-op on Unix platforms where stdio is attached natively.
func AttachParentForCLI() func() {
	return func() {}
}
