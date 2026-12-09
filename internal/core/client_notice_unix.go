//go:build unix

package core

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func openNoticeFile(path string) *os.File {
	file, _ := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0)
	return file
}

func lockNoticeRefresh(path string) *os.File {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0o600)
	if err != nil {
		return nil
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		file.Close()
		return nil
	}
	// Keep the lock file in place. Closing it releases the lock even on exit.
	return file
}

func StartClientNoticeRefresh(home, id string) {
	executable, err := os.Executable()
	if err != nil {
		return
	}
	command := exec.Command(executable, "__refresh-notice", id)
	if startClientNoticeRefresh(home, id, command) {
		go func() { _ = command.Wait() }()
	}
}

func startClientNoticeRefresh(home, id string, command *exec.Cmd) bool {
	current, err := unpinnedClientVersion(home, id)
	if err != nil || current == "" {
		return false
	}
	path := updateNoticePath(home, id)
	if err := makeAcmDir(home, filepath.Dir(path)); err != nil {
		return false
	}
	lock := lockNoticeRefresh(path + ".lock")
	if lock == nil {
		return false
	}
	defer lock.Close()
	if _, fresh := readUpdateNotice(home, id, current); fresh {
		return false
	}

	command.Env = noticeRefreshEnv(home)
	// The parent and child share the locked file description until the child
	// exits. Close the parent's copy even when the fork fails.
	command.Stdin = lock
	command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return command.Start() == nil
}

// RefreshClientNotice receives the lock as stdin from the launch subprocess.
func RefreshClientNotice(home, id string) {
	inheritedClientNotice(home, id, http.DefaultClient)
}

func inheritedClientNotice(home, id string, client *http.Client) {
	if _, ok := knownManagedClient(id); !ok {
		return
	}
	lock := os.Stdin
	info, err := lock.Stat()
	expected, pathErr := os.Lstat(updateNoticePath(home, id) + ".lock")
	if err == nil && pathErr == nil && info.Mode().IsRegular() && os.SameFile(info, expected) &&
		syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
		refreshLockedClientNotice(home, id, client, updateNoticeTimeout)
	}
}

func noticeRefreshEnv(home string) []string {
	env := []string{"HOME=" + home}
	for _, name := range []string{
		"PATH", "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy",
		"SSL_CERT_FILE", "SSL_CERT_DIR",
	} {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return env
}
