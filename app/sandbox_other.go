//go:build !linux

package app

// sandboxProblem returns "": only Linux has the bwrap sandbox.
func sandboxProblem() string { return "" }
