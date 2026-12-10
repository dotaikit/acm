//go:build !darwin

package core

func probeDarwinHostArch() (bool, bool) { return false, false }
