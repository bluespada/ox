//go:build !windows

package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

type daemonLock struct {
	file *os.File
}

func acquireDaemonLock(path string) (*daemonLock, error) {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("app: open daemon lock: %w", err)
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, ErrDaemonRunning
		}
		return nil, fmt.Errorf("app: lock daemon: %w", err)
	}
	return &daemonLock{file: file}, nil
}

func (l *daemonLock) release() {
	if l == nil || l.file == nil {
		return
	}
	_ = syscall.Flock(int(l.file.Fd()), syscall.LOCK_UN)
	_ = l.file.Close()
	l.file = nil
}

func detachDaemon(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}

func daemonSignals() []os.Signal { return []os.Signal{os.Interrupt, syscall.SIGTERM} }

func stopDaemonProcess(p *os.Process) error { return p.Signal(syscall.SIGTERM) }
