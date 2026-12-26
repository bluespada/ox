//go:build windows

package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
)

type daemonLock struct {
	file *os.File
}

func acquireDaemonLock(path string) (*daemonLock, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, ErrDaemonRunning
		}
		return nil, fmt.Errorf("app: open daemon lock: %w", err)
	}
	return &daemonLock{file: file}, nil
}

func (l *daemonLock) release() {
	if l == nil || l.file == nil {
		return
	}
	name := l.file.Name()
	_ = l.file.Close()
	_ = os.Remove(name)
	l.file = nil
}

func detachDaemon(*exec.Cmd) {}

func daemonSignals() []os.Signal { return []os.Signal{os.Interrupt} }

func stopDaemonProcess(p *os.Process) error { return p.Kill() }
