package config

import (
	"os"
	"runtime"
)

// DefaultShell returns the shell used when settings omit defaultShell.
// Windows uses COMSPEC when set, otherwise cmd.exe. Unix uses the first
// existing /bin/sh or /usr/bin/sh. Plan 9 uses /bin/rc.
func DefaultShell() string {
	if runtime.GOOS == "windows" {
		if comspec := os.Getenv("COMSPEC"); comspec != "" {
			return comspec
		}
		return `C:\Windows\System32\cmd.exe`
	}
	if runtime.GOOS == "plan9" {
		return "/bin/rc"
	}
	for _, path := range []string{"/bin/sh", "/usr/bin/sh"} {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
	}
	return "/bin/sh"
}

// Shell returns the configured defaultShell or the platform default.
func (s *Settings) Shell() string {
	if s != nil && s.DefaultShell != "" {
		return s.DefaultShell
	}
	return DefaultShell()
}
