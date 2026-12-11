//go:build unix

package core

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestManagedDirectoryModesWithGroupWritableUmask(t *testing.T) {
	previous := syscall.Umask(0o002)
	t.Cleanup(func() { syscall.Umask(previous) })
	home := t.TempDir()
	root := filepath.Join(home, ".acm")
	runtime := ClientRuntime{Probe: fixtureVersionProbe, Fetch: func(id, version, dest string) error {
		nested := filepath.Join(dest, "bin")
		if err := os.Mkdir(nested, 0o777); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(nested, id), []byte("#!/bin/sh\n"), 0o755); err != nil {
			return err
		}
		return os.Symlink(filepath.Join("bin", id), filepath.Join(dest, id))
	}}
	for _, write := range []func() error{
		func() error { _, err := InstallManagedClient(home, "gemini", "1.2.3", runtime); return err },
		func() error { return PinManagedClient(home, "gemini", "1.2.3") },
		func() error { return WriteUpdateChannel(home, "pre") },
		func() error { return SchemaSetSource(home, "gemini", "url", "https://relay.example/schema") },
		func() error {
			_, err := SwitchCreate(home, "gemini", "work", "", "", "fixture", "fixture-key")
			return err
		},
		func() error {
			live := filepath.Join(home, ".gemini", ".env")
			mustWrite(t, live, "GEMINI_API_KEY=old\n")
			_, err := ApplySwitch(home, "gemini", "work")
			return err
		},
	} {
		if err := write(); err != nil {
			t.Fatal(err)
		}
	}
	if err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err == nil && entry.IsDir() {
			assertManagedDirMode(t, path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}

	// Legacy directories may be group or other writable. Exercise an install,
	// saved-config edit, switch, backup, schema write and channel write again.
	legacy := []string{".", "bin", "libexec", "clients", "clients/gemini", "clients/gemini/1.2.3", "clients/gemini/1.2.3/bin",
		"configs", "configs/gemini", "configs/gemini/work", "applied", "applied/gemini", "backups", "backups/switch", "backups/switch/gemini", "schema", "schema/gemini"}
	for i, path := range legacy {
		mode := os.FileMode(0o775)
		if i%2 != 0 {
			mode = 0o757
		}
		if err := os.Chmod(filepath.Join(root, path), mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(home, 0o775); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallManagedClient(home, "gemini", "", runtime); err != nil {
		t.Fatal(err)
	}
	description := "Fixture"
	if _, err := ApplySwitchEdit(home, "gemini", "work", SwitchEdit{Description: &description}); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(home, ".gemini", ".env"), "GEMINI_API_KEY=edited\n")
	if _, err := RestoreSwitch(home, "gemini", ""); err != nil {
		t.Fatal(err)
	}
	if err := SchemaSetSource(home, "gemini", "url", "https://relay.example/schema"); err != nil {
		t.Fatal(err)
	}
	if err := WriteUpdateChannel(home, "stable"); err != nil {
		t.Fatal(err)
	}
	for _, path := range legacy {
		assertManagedDirMode(t, filepath.Join(root, path))
	}
	if info, err := os.Stat(home); err != nil || info.Mode().Perm() != 0o775 {
		t.Fatalf("home mode changed: %v, %v", info, err)
	}
}

func assertManagedDirMode(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o022 != 0 {
		t.Errorf("%s has group or other write permission: %04o", path, info.Mode().Perm())
	}
}
