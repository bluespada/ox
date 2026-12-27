package config

// VisualStyle selects the TUI look. Empty is default.
type VisualStyle string

const (
	// VisualStyleDefault is the full TUI with status line and row gaps.
	VisualStyleDefault VisualStyle = "default"
	// VisualStyleMinimalist is the compact TUI without row gaps.
	VisualStyleMinimalist VisualStyle = "minimalist"
	// VisualStyleZen is the bare transcript and composer.
	VisualStyleZen VisualStyle = "zen"
)

// Valid reports whether the style is one of the accepted styles. Empty is valid
// and selects default.
func (v VisualStyle) Valid() bool {
	switch v {
	case "", VisualStyleDefault, VisualStyleMinimalist, VisualStyleZen:
		return true
	}
	return false
}

// Name returns the configured style, or default when omitted.
func (v VisualStyle) Name() string {
	if v == "" {
		return string(VisualStyleDefault)
	}
	return string(v)
}

// FullScreen reports whether the TUI draws on the alternate screen. It is
// false when fullScreenMode is omitted, which draws inline.
func (s *Settings) FullScreen() bool {
	return s != nil && s.FullScreenMode
}

// Style returns the configured visual style, defaulting to default.
func (s *Settings) Style() VisualStyle {
	if s == nil || s.VisualStyle == "" {
		return VisualStyleDefault
	}
	return s.VisualStyle
}

// Theme returns the configured default theme name, or "" for the kit default.
func (s *Settings) Theme() string {
	if s == nil {
		return ""
	}
	return s.Themes
}
