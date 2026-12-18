//go:build !windows

package picore

func terminalOutput() func() { return func() {} }
