package theme

import (
	"strconv"
	"strings"
)

// parseReply extracts the terminal colors from the OSC replies collected by
// Detect. It understands OSC 10 (foreground), OSC 11 (background), and OSC 4
// (palette) replies with rgb: or rgba: color values.
func parseReply(data string) Terminal {
	var term Terminal
	rest := data
	for {
		start := strings.Index(rest, "\x1b]")
		if start < 0 {
			return term
		}
		rest = rest[start+2:]
		end, terminator := oscEnd(rest)
		if end < 0 {
			return term
		}
		body := rest[:end]
		rest = rest[end+terminator:]
		parseBody(body, &term)
	}
}

// oscEnd finds the end of an OSC body: BEL or ST (ESC \). It returns the index
// of the terminator and its length, or -1 when no terminator is present.
func oscEnd(body string) (int, int) {
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case '\a':
			return i, 1
		case '\x1b':
			if i+1 < len(body) && body[i+1] == '\\' {
				return i, 2
			}
		}
	}
	return -1, 0
}

func parseBody(body string, term *Terminal) {
	parts := strings.Split(body, ";")
	if len(parts) < 2 {
		return
	}
	switch parts[0] {
	case "10":
		if c, ok := parseColor(parts[1]); ok {
			term.Foreground = c
			term.HasFG = true
		}
	case "11":
		if c, ok := parseColor(parts[1]); ok {
			term.Background = c
			term.HasBG = true
		}
	case "4":
		if len(parts) < 3 {
			return
		}
		index, err := strconv.Atoi(parts[1])
		if err != nil || index < 0 || index > 15 {
			return
		}
		if c, ok := parseColor(parts[2]); ok {
			term.Palette[index] = c
		}
	}
}

// parseColor parses an X11 color specification such as "rgb:1a1a/2b2b/3c3c"
// or "rgba:...". Each channel is one to four hex digits and scales to 8 bits.
func parseColor(value string) (RGB, bool) {
	value = strings.TrimPrefix(value, "rgb")
	if strings.HasPrefix(value, "a") {
		value = value[1:]
	}
	if !strings.HasPrefix(value, ":") {
		return RGB{}, false
	}
	channels := strings.Split(value[1:], "/")
	if len(channels) < 3 {
		return RGB{}, false
	}
	var out RGB
	dst := []*uint8{&out.R, &out.G, &out.B}
	for i := 0; i < 3; i++ {
		bits, err := strconv.ParseUint(channels[i], 16, 32)
		if err != nil {
			return RGB{}, false
		}
		switch len(channels[i]) {
		case 1:
			bits = bits * 0x11
		case 2:
		case 3:
			bits >>= 4
		case 4:
			bits >>= 8
		default:
			return RGB{}, false
		}
		*dst[i] = uint8(bits)
	}
	return out, true
}
