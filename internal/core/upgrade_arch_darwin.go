//go:build darwin

package core

import "syscall"

// probeDarwinHostArch reads the real machine. A missing sysctl is reported
// as false so an Intel Mac keeps its amd64 asset.
func probeDarwinHostArch() (translated bool, arm64 bool) {
	if value, err := syscall.SysctlUint32("sysctl.proc_translated"); err == nil && value == 1 {
		translated = true
	}
	if value, err := syscall.SysctlUint32("hw.optional.arm64"); err == nil && value == 1 {
		arm64 = true
	}
	return translated, arm64
}
