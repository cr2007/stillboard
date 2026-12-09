//go:build !linux

package app

// sandboxProblem: only Linux has the bwrap sandbox.
func sandboxProblem() string { return "" }
