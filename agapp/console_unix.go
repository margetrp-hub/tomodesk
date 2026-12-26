//go:build !windows

package main

func attachParentConsoleForCLI() func() {
	return func() {}
}
