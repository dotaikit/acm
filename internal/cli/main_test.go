package cli

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"syscall"
	"testing"
)

// TestMain isolates the default home used by Run and its tests.
func TestMain(m *testing.M) {
	if os.Getenv("ACM_CLI_TEST_HOME") != "" {
		// A re-executed test can supply its own temporary home.
		os.Exit(m.Run())
	}
	home, err := os.MkdirTemp("", "acm-cli-test-home-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, name := range []string{"HOME", "USERPROFILE", "ACM_CLI_TEST_HOME"} {
		if err := os.Setenv(name, home); err != nil {
			fmt.Fprintln(os.Stderr, err)
			_ = os.RemoveAll(home)
			os.Exit(1)
		}
	}
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}

func makeTestSymlink(t *testing.T, target, path string) {
	t.Helper()
	err := os.Symlink(target, path)
	const privilegeNotHeld = syscall.Errno(1314) // ERROR_PRIVILEGE_NOT_HELD
	if runtime.GOOS == "windows" && errors.Is(err, privilegeNotHeld) {
		t.Skip("creating a symbolic link requires Windows Developer Mode or symlink privileges")
	}
	if err != nil {
		t.Fatal(err)
	}
}
