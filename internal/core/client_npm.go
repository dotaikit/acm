package core

import (
	"fmt"
	"strings"
)

func UpdateBlockedMessage(id string) string {
	name := id
	switch id {
	case "codex":
		name = "Codex"
	case "claude":
		name = "Claude"
	case "gemini":
		name = "Gemini"
	case "grok":
		name = "Grok"
	}
	return fmt.Sprintf("acm: error: npm did not upgrade %s, because acm manages that copy. Nothing was changed. Run 'acm client update %s'.", name, id)
}

func NpmManagedGlobalUpgrade(args []string) (string, bool) {
	global := false
	prefix := false
	command := ""
	var packages []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			packages = append(packages, args[i+1:]...)
			i = len(args)
		case arg == "-g" || arg == "--global" || arg == "--global=true":
			global = true
		case arg == "--global=false":
		case arg == "--prefix" || strings.HasPrefix(arg, "--prefix="):
			prefix = true
			if arg == "--prefix" {
				i++
			}
		case arg == "--location":
			if i+1 < len(args) && args[i+1] == "global" {
				global = true
			}
			i++
		case strings.HasPrefix(arg, "--location="):
			if strings.TrimPrefix(arg, "--location=") == "global" {
				global = true
			}
		case strings.HasPrefix(arg, "-"):
		case command == "":
			switch arg {
			case "install", "i", "add", "update", "upgrade", "up":
				command = arg
			default:
				return "", false
			}
		default:
			packages = append(packages, arg)
		}
	}
	if prefix || !global || !npmChangesPackages(command) || len(packages) != 1 {
		return "", false
	}
	return managedPackageID(packages[0])
}

func npmChangesPackages(command string) bool {
	switch command {
	case "install", "i", "add", "update", "upgrade", "up":
		return true
	default:
		return false
	}
}

func managedPackageID(pkg string) (string, bool) {
	for _, spec := range managedClientSpecs() {
		name, ok := npmPackage(spec.ID)
		if !ok {
			continue
		}
		if pkg == name || pkg == name+"@latest" {
			return spec.ID, true
		}
	}
	return "", false
}
