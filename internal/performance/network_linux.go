package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"unsafe"
)

type networkGuard struct {
	starts chan childStart
	done   chan struct{}
	fd     int
}

type childStart struct {
	command *exec.Cmd
	result  chan error
}

// Start children from one OS thread so they inherit the filter without
// restricting the fixture servers or adding an executable to each sample.
func guardNetwork(port int, reject func(string)) *networkGuard {
	guard := &networkGuard{starts: make(chan childStart), done: make(chan struct{})}
	ready := make(chan error)
	go func() {
		runtime.LockOSThread()
		var err error
		guard.fd, err = installNetworkFilter()
		ready <- err
		if err != nil {
			return
		}
		for start := range guard.starts {
			start.result <- start.command.Start()
		}
	}()
	if err := <-ready; err != nil {
		panic(fmt.Errorf("could not confine measured child networking: %w", err))
	}
	go guard.supervise(port, reject)
	return guard
}

func (guard *networkGuard) start(command *exec.Cmd) error {
	result := make(chan error)
	guard.starts <- childStart{command: command, result: result}
	return <-result
}

func (guard *networkGuard) close() {
	close(guard.starts)
	close(guard.done)
	_ = syscall.Close(guard.fd)
}

func installNetworkFilter() (int, error) {
	const (
		prSetNoNewPrivs      = 38
		seccompSetModeFilter = 1
		seccompNewListener   = 1 << 3
		seccompAllow         = 0x7fff0000
		seccompNotify        = 0x7fc00000
		seccompKill          = 0x80000000
		filterLoad           = 0x20 // BPF_LD | BPF_W | BPF_ABS
		filterJumpEqual      = 0x15 // BPF_JMP | BPF_JEQ | BPF_K
		filterJumpBitsSet    = 0x45 // BPF_JMP | BPF_JSET | BPF_K
		filterMask           = 0x54 // BPF_ALU | BPF_AND | BPF_K
		filterReturn         = 0x06 // BPF_RET | BPF_K
		auditX8664           = 0xc000003e
		auditAArch64         = 0xc00000b7
		ioUringSetup         = 425
		x32SyscallBit        = 1 << 30
		socketTypeMask       = 0xf
	)
	var seccomp, arch uint32
	switch runtime.GOARCH {
	case "amd64":
		seccomp, arch = 317, auditX8664
	case "arm64":
		seccomp, arch = 277, auditAArch64
	default:
		return -1, errors.New("--binary network confinement requires Linux amd64 or arm64")
	}
	if _, _, err := syscall.Syscall6(syscall.SYS_PRCTL, prSetNoNewPrivs, 1, 0, 0, 0, 0); err != 0 {
		return -1, err
	}
	rules := []syscall.SockFilter{
		{Code: filterLoad, K: 4}, // seccomp_data.arch
		{Code: filterJumpEqual, K: arch, Jt: 1},
		{Code: filterReturn, K: seccompKill},
		{Code: filterLoad, K: 0}, // seccomp_data.nr
		{Code: filterJumpBitsSet, K: x32SyscallBit, Jf: 1},
		{Code: filterReturn, K: seccompKill},
		{Code: filterJumpEqual, K: syscall.SYS_CONNECT, Jf: 1},
		{Code: filterReturn, K: seccompNotify},
		{Code: filterJumpEqual, K: ioUringSetup, Jf: 1},
		{Code: filterReturn, K: seccompNotify},
		{Code: filterJumpEqual, K: syscall.SYS_SOCKET, Jf: 9},
		{Code: filterLoad, K: 16}, // socket domain
		{Code: filterJumpEqual, K: syscall.AF_INET, Jt: 3},
		{Code: filterJumpEqual, K: syscall.AF_INET6, Jt: 2},
		{Code: filterJumpEqual, K: syscall.AF_UNIX, Jt: 1},
		{Code: filterReturn, K: seccompNotify},
		{Code: filterLoad, K: 24}, // socket type
		{Code: filterMask, K: socketTypeMask},
		{Code: filterJumpEqual, K: syscall.SOCK_STREAM, Jt: 1},
		{Code: filterReturn, K: seccompNotify},
		{Code: filterReturn, K: seccompAllow},
	}
	program := syscall.SockFprog{Len: uint16(len(rules)), Filter: &rules[0]}
	fd, _, err := syscall.Syscall(uintptr(seccomp), seccompSetModeFilter, seccompNewListener, uintptr(unsafe.Pointer(&program)))
	runtime.KeepAlive(rules)
	if err != 0 {
		return -1, err
	}
	syscall.CloseOnExec(int(fd))
	return int(fd), nil
}

type seccompRequest struct {
	id   uint64
	pid  uint32
	_    uint32
	call int32
	_    uint32
	_    uint64
	args [6]uint64
}

type seccompReply struct {
	id    uint64
	value int64
	errno int32
	flags uint32
}

func (guard *networkGuard) supervise(port int, reject func(string)) {
	const (
		notifRecv     = 0xc0502100 // SECCOMP_IOCTL_NOTIF_RECV
		notifSend     = 0xc0182101 // SECCOMP_IOCTL_NOTIF_SEND
		notifIDValid  = 0x40082102 // SECCOMP_IOCTL_NOTIF_ID_VALID
		notifContinue = 1
	)
	for {
		var req seccompRequest
		_, _, err := syscall.Syscall(syscall.SYS_IOCTL, uintptr(guard.fd), notifRecv, uintptr(unsafe.Pointer(&req)))
		select {
		case <-guard.done:
			return
		default:
		}
		if err == syscall.EINTR || err == syscall.ENOENT {
			continue
		}
		if err != 0 {
			reject("reading network notification: " + err.Error())
			return
		}
		reply := seccompReply{id: req.id, errno: -int32(syscall.EACCES)}
		reason := ""
		switch req.call {
		case syscall.SYS_CONNECT:
			allowed, problem := fixtureConnection(req, port)
			reason = problem
			if allowed {
				reply.errno, reply.flags = 0, notifContinue
			}
		case syscall.SYS_SOCKET:
			reason = fmt.Sprintf("blocked socket (family %d, type %d, protocol %d)", req.args[0], req.args[1], req.args[2])
		default:
			reason = fmt.Sprintf("blocked network syscall %d", req.call)
		}
		// A timeout or an interrupted syscall can withdraw its notification
		// while the child's address is being read.
		_, _, err = syscall.Syscall(syscall.SYS_IOCTL, uintptr(guard.fd), notifIDValid, uintptr(unsafe.Pointer(&req.id)))
		if err == syscall.ENOENT {
			continue
		}
		if err != 0 {
			reject("checking network notification: " + err.Error())
			return
		}
		if reason != "" {
			reject(reason)
		}
		_, _, err = syscall.Syscall(syscall.SYS_IOCTL, uintptr(guard.fd), notifSend, uintptr(unsafe.Pointer(&reply)))
		if err != 0 && err != syscall.ENOENT {
			reject("answering network notification: " + err.Error())
			return
		}
	}
}

func fixtureConnection(req seccompRequest, port int) (allowed bool, problem string) {
	size := req.args[2]
	if size < 2 {
		return false, fmt.Sprintf("blocked connect with unexpected socket address length %d", size)
	}
	memory, err := os.Open(fmt.Sprintf("/proc/%d/mem", req.pid))
	if err != nil {
		return false, "could not open the measured child's socket address"
	}
	defer memory.Close()
	var address [syscall.SizeofSockaddrInet6]byte
	if _, err := memory.ReadAt(address[:min(size, uint64(len(address)))], int64(req.args[1])); err != nil {
		return false, "could not read the measured child's socket address"
	}
	family := binary.NativeEndian.Uint16(address[:2])
	if family == syscall.AF_UNIX {
		// libc may probe a local service such as the name service cache.
		// Block the local IPC without treating it as an IP network request.
		return false, ""
	}
	if size != syscall.SizeofSockaddrInet4 && size != syscall.SizeofSockaddrInet6 {
		return false, fmt.Sprintf("blocked connect with unexpected socket address length %d", size)
	}
	if int(binary.BigEndian.Uint16(address[2:4])) != port {
		return false, "blocked connect to a port other than the loopback proxy"
	}
	switch family {
	case syscall.AF_INET:
		if size == syscall.SizeofSockaddrInet4 && bytes.Equal(address[4:8], net.IPv4(127, 0, 0, 1).To4()) {
			return true, ""
		}
	case syscall.AF_INET6:
		if size == syscall.SizeofSockaddrInet6 && bytes.Equal(address[8:24], net.IPv4(127, 0, 0, 1).To16()) {
			return true, ""
		}
	}
	return false, "blocked connect to an address other than the loopback proxy"
}
