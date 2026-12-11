//go:build !windows

package server

import "os/exec"

func configureHiddenCommand(_ *exec.Cmd) {}

func windowsProfileDirs() []string { return nil }
