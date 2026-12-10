//go:build !unix

package core

import "os/exec"

func setChildProcessGroup(*exec.Cmd) {}
