//go:build !unix

package core

import "os/exec"

func setNPMProcessGroup(*exec.Cmd) {}
