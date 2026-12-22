//go:build unix

package theme

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"time"

	"golang.org/x/sys/unix"
	"golang.org/x/term"
)

// oscTimeout bounds the terminal color probe so a terminal that ignores the
// queries costs at most this long at startup.
const oscTimeout = 200 * time.Millisecond

// Detect queries the terminal for its resolved default foreground and
// background and the 16-color palette. It always returns a theme: when the
// terminal does not answer, the standard ANSI palette is used.
func Detect(in, out *os.File) System {
	if in == nil || out == nil {
		return New(Terminal{})
	}
	fd := int(in.Fd())
	state, err := term.MakeRaw(fd)
	if err != nil {
		return New(Terminal{})
	}
	defer func() { _ = term.Restore(fd, state) }()

	query := "\x1b]10;?\x1b\\\x1b]11;?\x1b\\" + paletteQuery() + "\x1b[0c"
	if _, err := out.WriteString(query); err != nil {
		return New(Terminal{})
	}
	return New(parseReply(readReply(fd)))
}

func paletteQuery() string {
	var b strings.Builder
	for i := 0; i < 16; i++ {
		fmt.Fprintf(&b, "\x1b]4;%d;?\x1b\\", i)
	}
	return b.String()
}

// readReply drains the replies until the device attributes fence arrives or
// the deadline passes.
func readReply(fd int) string {
	deadline := time.Now().Add(oscTimeout)
	var data []byte
	buf := make([]byte, 512)
	for time.Now().Before(deadline) {
		remaining := time.Until(deadline)
		poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		n, err := unix.Poll(poll, int(remaining/time.Millisecond))
		if err != nil {
			if err == unix.EINTR {
				continue
			}
			break
		}
		if n == 0 {
			continue
		}
		if poll[0].Revents&(unix.POLLIN|unix.POLLHUP) == 0 {
			break
		}
		count, err := unix.Read(fd, buf)
		if count > 0 {
			data = append(data, buf[:count]...)
		}
		if err != nil || count <= 0 {
			break
		}
		// The fence reply starts with ESC[? after every OSC reply.
		if bytes.Contains(data, []byte("\x1b[?")) {
			break
		}
	}
	return string(data)
}
