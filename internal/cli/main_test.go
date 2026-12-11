package cli

import (
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"testing"
)

// TestMain points HOME at a temporary directory when it is the account's
// real home, so no test reads the host's ~/.acm. Helper subprocesses get a
// temporary HOME from their test and keep it.
func TestMain(m *testing.M) {
	account, err := user.Current()
	if err != nil || filepath.Clean(os.Getenv("HOME")) != filepath.Clean(account.HomeDir) {
		os.Exit(m.Run())
	}
	home, err := os.MkdirTemp("", "acm-cli-test-home-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("HOME", home)
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}
