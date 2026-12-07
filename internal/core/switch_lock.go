package core

import (
	"io"
	"os"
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
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(switchLockWait)
	for {
		handle, acquired, err := tryLockFile(path)
		if err != nil {
			return nil, err
		}
		if acquired {
			switchLocks.held[path] = &heldSwitchLock{handle: handle, count: 1}
			return func() { releaseSwitchLock(path) }, nil
		}
		if time.Now().After(deadline) {
			return nil, &SwitchFailure{Code: 1, Text: "error: another acm command is using " + client + " and was still running after " + strconv.Itoa(int(switchLockWait/time.Second)) + " seconds. Nothing was changed. Retry shortly."}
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

// lockSwitchTarget locks the client a review command names, or the only
// client with a current config when it names none. An unknown client is left
// for the command to report.
func lockSwitchTarget(home, client string) (func(), error) {
	if client == "" {
		active := readActiveMap(home)
		if len(active) != 1 {
			return func() {}, nil
		}
		for id := range active {
			client = id
		}
	}
	return lockSwitchClient(home, client)
}
