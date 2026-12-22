package config

// FullScreen reports whether the TUI draws on the alternate screen. It is
// false when fullScreenMode is omitted, which draws inline.
func (s *Settings) FullScreen() bool {
	return s != nil && s.FullScreenMode
}
