//go:build unix

package core

import (
	"bytes"
	"regexp"
	"strconv"
	"syscall"
	"time"
	"unsafe"
)

const terminalQueryBudget = 80 * time.Millisecond
const primaryDeviceAttributesQuery = "\x1b[c"

// The scanner removes the CSI introducer before matching these reply bodies.
var (
	kittyFlagsReply         = regexp.MustCompile(`^\?([0-9]+)u$`)
	alternateScreenReply    = regexp.MustCompile(`^\?1049;([0-4])\$y$`)
	primaryDeviceAttributes = regexp.MustCompile(`^\?[0-9]+(;[0-9]+)*c$`)
)

func observeKittyFlags(fd int) *int {
	value := queryTerminal(fd, "\x1b[?u", kittyFlagsReply)
	flags, err := strconv.Atoi(value)
	if err != nil {
		return nil
	}
	return &flags
}

// DA1 follows the mode request so unsupported modes need only wait for DA1.
// Both replies share the input queue with keystrokes.
func queryTerminal(fd int, request string, mode *regexp.Regexp) string {
	return queryTerminalWithReinsert(fd, request, mode, reinsertTerminalInput)
}

func queryTerminalWithReinsert(fd int, request string, mode *regexp.Regexp, reinsert func(int, []byte)) string {
	deadline := time.Now().Add(terminalQueryBudget)
	if !claimTerminal(fd) {
		return ""
	}
	saved, err := getTermios(fd)
	if err != nil || !terminalInputEmpty(fd) {
		return ""
	}
	flags, err := fileStatusFlags(fd)
	if err != nil || setFileStatusFlags(fd, flags|syscall.O_NONBLOCK) != nil {
		return ""
	}
	// Darwin can share the shell's file description through /dev/fd.
	// Bound reads through termios as well as O_NONBLOCK.
	temp := *saved
	temp.Lflag &^= syscall.ICANON | syscall.ECHO | syscall.ECHONL
	temp.Cc[syscall.VMIN], temp.Cc[syscall.VTIME] = 0, 0
	if err := setTermios(fd, &temp); err != nil {
		_ = setFileStatusFlags(fd, flags)
		return ""
	}
	input := terminalQueryInput{mode: mode}
	defer func() {
		_ = setTermios(fd, saved)
		_ = setFileStatusFlags(fd, flags)
		if len(input.other) != 0 || len(input.pending) != 0 {
			reinsert(fd, append(input.other, input.pending...))
		}
	}()
	// Disabling canonical mode can reveal an already typed partial line.
	if !terminalInputEmpty(fd) || !time.Now().Before(deadline) {
		return ""
	}
	query := request + primaryDeviceAttributesQuery
	if !writeTerminalQuery(fd, []byte(query), deadline) {
		return ""
	}

	var buf [256]byte
	for {
		n, err := syscall.Read(fd, buf[:])
		if n > 0 {
			input.consume(buf[:n])
		}
		// Drain queued bytes while inside the deadline. DA1 ends the wait
		// as soon as nothing more is available to read.
		if !time.Now().Before(deadline) || n <= 0 && input.done {
			break
		}
		if n > 0 || err == syscall.EINTR {
			continue
		}
		if err != nil && err != syscall.EAGAIN && err != syscall.EWOULDBLOCK {
			break
		}
		time.Sleep(min(time.Until(deadline), 2*time.Millisecond))
	}
	return input.value
}

type terminalQueryInput struct {
	mode    *regexp.Regexp
	pending []byte
	other   []byte
	value   string
	done    bool
}

func (input *terminalQueryInput) consume(chunk []byte) {
	input.pending = append(input.pending, chunk...)
	for len(input.pending) > 0 {
		data := input.pending
		start := bytes.IndexByte(data, '\x1b')
		if start < 0 {
			input.other = append(input.other, data...)
			input.pending = input.pending[:0]
			return
		}
		input.other = append(input.other, data[:start]...)
		data = data[start:]
		input.pending = data
		if len(data) == 1 {
			return
		}
		if data[1] != '[' {
			input.other = append(input.other, data[0])
			input.pending = data[1:]
			continue
		}
		const body = 2
		end := body
		for end < len(data) && data[end] >= 0x20 && data[end] <= 0x3f {
			end++
		}
		if end == len(data) {
			return
		}
		if data[end] < 0x40 || data[end] > 0x7e {
			input.other = append(input.other, data[:end]...)
			input.pending = data[end:]
			continue
		}
		reply := data[body : end+1]
		switch {
		case primaryDeviceAttributes.Match(reply):
			input.done = true
		default:
			if match := input.mode.FindSubmatch(reply); match != nil {
				input.value = string(match[1])
			} else {
				input.other = append(input.other, data[:end+1]...)
			}
		}
		input.pending = data[end+1:]
	}
}

func terminalInputEmpty(fd int) bool {
	var count int32
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), terminalInputRequest, uintptr(unsafe.Pointer(&count)))
	return errno == 0 && count == 0
}

func reinsertTerminalInput(fd int, data []byte) {
	for i := range data {
		_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), terminalReinsertRequest, uintptr(unsafe.Pointer(&data[i])))
		if errno != 0 {
			return
		}
	}
}

// writeTerminalQuery writes the whole query before the deadline. The
// descriptor is non-blocking, so a short write is retried, not dropped.
func writeTerminalQuery(fd int, query []byte, deadline time.Time) bool {
	for len(query) > 0 {
		n, err := syscall.Write(fd, query)
		if n > 0 {
			query = query[n:]
			continue
		}
		if err != nil && err != syscall.EINTR && err != syscall.EAGAIN && err != syscall.EWOULDBLOCK {
			return false
		}
		if err == nil || !time.Now().Before(deadline) {
			return false
		}
		if err != syscall.EINTR {
			time.Sleep(min(time.Until(deadline), time.Millisecond))
		}
	}
	return true
}
