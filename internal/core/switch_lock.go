package core

import (
	"errors"
	"io"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

const switchLockFile = "lock"

// switchLockWait is how long a command waits for another acm process to
// finish with the same client before giving up.
var switchLockWait = 10 * time.Second

type heldSwitchLock struct {
	handle io.Closer
	count  int
}

// switchLocks counts the locks this process holds, so a command that calls
// another locked entry point does not wait on itself.
var switchLocks = struct {
	sync.Mutex
	held map[string]*heldSwitchLock
}{held: map[string]*heldSwitchLock{}}

// lockSwitchClient takes the exclusive lock ~/.acm/applied/<client>/lock
// before a command reads or writes the client directory or its acm record.
// Another process holding it is waited for up to switchLockWait; then the
// command stops before changing anything. The lock is released when the
// process exits, even if it is killed.
func lockSwitchClient(home, client string) (func(), error) {
	return lockSwitchClientWait(home, client, switchLockWait)
}

// lockSwitchClientNow is the lock for read commands: it does not wait. When
// another acm process holds the lock, it returns a busy failure (IsBusy).
func lockSwitchClientNow(home, client string) (func(), error) {
	return lockSwitchClientWait(home, client, 0)
}

// errSwitchBusy marks the failure a read command gets for a held lock.
var errSwitchBusy = errors.New("busy")

type busyFailure struct{ SwitchFailure }

func (e *busyFailure) Unwrap() []error { return []error{&e.SwitchFailure, errSwitchBusy} }

func switchBusy(client string) error {
	return &busyFailure{*fail(1, client+" is busy: another acm command is using it", nothingChanged, "Retry shortly")}
}

// IsBusy reports the failure of a read that found the client locked.
func IsBusy(err error) bool {
	return errors.Is(err, errSwitchBusy)
}

func tryLockFile(path string) (io.Closer, bool, error) {
	return openLockFile(path, true)
}

func lockSwitchClientWait(home, client string, wait time.Duration) (func(), error) {
	if _, ok := switchSpec(client); !ok {
		return func() {}, nil
	}
	dir := switchAppliedDir(home, client)
	path := filepath.Join(dir, switchLockFile)
	switchLocks.Lock()
	defer switchLocks.Unlock()
	if held := switchLocks.held[path]; held != nil {
		held.count++
		return func() { releaseSwitchLock(path) }, nil
	}
	if err := makeAcmDir(home, dir); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	for {
		handle, acquired, err := tryLockFile(path)
		if err != nil {
			return nil, err
		}
		if acquired {
			switchLocks.held[path] = &heldSwitchLock{handle: handle, count: 1}
			return func() { releaseSwitchLock(path) }, nil
		}
		if wait <= 0 {
			return nil, switchBusy(client)
		}
		if time.Now().After(deadline) {
			return nil, fail(1, "another acm command is using "+client+" and was still running after "+strconv.Itoa(int(switchLockWait/time.Second))+" seconds", nothingChanged, "Retry shortly")
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func releaseSwitchLock(path string) {
	switchLocks.Lock()
	defer switchLocks.Unlock()
	held := switchLocks.held[path]
	if held == nil {
		return
	}
	held.count--
	if held.count > 0 {
		return
	}
	delete(switchLocks.held, path)
	_ = held.handle.Close()
}

// lockSwitchTarget locks the client a review command names. An unknown or
// empty client is left for the command to report.
func lockSwitchTarget(home, client string) (func(), error) {
	return lockSwitchClient(home, client)
}
