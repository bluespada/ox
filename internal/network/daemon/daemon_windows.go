//go:build windows

package daemon

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
)

type daemonLock struct {
	file *os.File
}

func acquireLock(path string) (*daemonLock, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, ErrRunning
		}
		return nil, fmt.Errorf("daemon: open lock: %w", err)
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

func detach(*exec.Cmd) {}

func signals() []os.Signal { return []os.Signal{os.Interrupt} }

func stopProcess(p *os.Process) error { return p.Kill() }
