//go:build !unix

package core

func LaunchManagedClient(path string, args, env []string) (int, error) {
	return runPlain(path, args, env, nil, nil, nil)
}
