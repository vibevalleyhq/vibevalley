package termvt

import (
	"bytes"
	"strconv"
)

const maxOscPayload = 8192

// PromptMarkKind identifies an OSC 133 semantic prompt mark.
type PromptMarkKind uint8

const (
	PromptMarkStart PromptMarkKind = iota
	PromptMarkInputStart
	PromptMarkOutputStart
	PromptMarkCommandEnd
)

// PromptMark represents one OSC 133 shell-integration event.
type PromptMark struct {
	Kind     PromptMarkKind
	Command  string
	ExitCode *int
}

// OscEventKind classifies events produced by OscScanner.
type OscEventKind uint8

const (
	OscEventPwd OscEventKind = iota
	OscEventPrompt
)

// OscEvent is an OSC 7 CWD or OSC 133 prompt mark extracted from a byte stream.
type OscEvent struct {
	Kind   OscEventKind
	Pwd    string
	Prompt PromptMark
}

type oscScanState uint8

const (
	oscStateGround oscScanState = iota
	oscStateEscape
	oscStateOsc
)

// OscScanner splits incoming PTY byte chunks at the exact boundary of OSC 7 and
// OSC 133 sequences so the engine can capture cursor coordinates right at each mark.
type OscScanner struct {
	state      oscScanState
	buf        []byte
	overflowed bool
}

// NewOscScanner creates a stateful OscScanner.
func NewOscScanner() *OscScanner {
	return &OscScanner{
		state: oscStateGround,
		buf:   make([]byte, 0, 128),
	}
}

// NextChunk scans data until the end of the next OSC 7 / OSC 133 sequence (or end of slice).
// Returns (consumedLen, *OscEvent).
func (s *OscScanner) NextChunk(data []byte) (int, *OscEvent) {
	i := 0
	for i < len(data) {
		switch s.state {
		case oscStateGround:
			off := bytes.IndexByte(data[i:], 0x1b)
			if off >= 0 {
				i += off + 1
				s.state = oscStateEscape
			} else {
				return len(data), nil
			}
		case oscStateEscape:
			b := data[i]
			i++
			switch b {
			case ']':
				s.buf = s.buf[:0]
				s.overflowed = false
				s.state = oscStateOsc
			case 0x1b:
				// remain in Escape
			default:
				s.state = oscStateGround
			}
		case oscStateOsc:
			b := data[i]
			i++
			switch {
			case b == 0x07 || b == 0x18 || b == 0x1a:
				s.state = oscStateGround
				if ev := s.finishOsc(); ev != nil {
					return i, ev
				}
			case b == 0x1b:
				s.state = oscStateEscape
				if ev := s.finishOsc(); ev != nil {
					return i, ev
				}
			case b <= 0x06 || (b >= 0x08 && b <= 0x17) || b == 0x19 || (b >= 0x1c && b <= 0x1f):
				// C0 controls ignored inside OSC string
			default:
				if len(s.buf) < maxOscPayload {
					s.buf = append(s.buf, b)
				} else {
					s.overflowed = true
				}
			}
		}
	}
	return len(data), nil
}

func (s *OscScanner) finishOsc() *OscEvent {
	if s.overflowed {
		s.buf = s.buf[:0]
		s.overflowed = false
		return nil
	}
	ev := parseOscPayload(s.buf)
	s.buf = s.buf[:0]
	return ev
}

func parseOscPayload(payload []byte) *OscEvent {
	semi := bytes.IndexByte(payload, ';')
	if semi < 0 {
		return nil
	}
	code := payload[:semi]
	body := payload[semi+1:]
	switch string(code) {
	case "7":
		if pwd, ok := ParsePwd(body); ok {
			return &OscEvent{Kind: OscEventPwd, Pwd: pwd}
		}
	case "133":
		if mark, ok := parseOsc133(body); ok {
			return &OscEvent{Kind: OscEventPrompt, Prompt: mark}
		}
	}
	return nil
}

func parseOsc133(body []byte) (PromptMark, bool) {
	parts := bytes.Split(body, []byte{';'})
	if len(parts) == 0 {
		return PromptMark{}, false
	}
	switch string(parts[0]) {
	case "A":
		return PromptMark{Kind: PromptMarkStart}, true
	case "B":
		return PromptMark{Kind: PromptMarkInputStart}, true
	case "C":
		command := ""
		for _, param := range parts[1:] {
			if val, ok := bytes.CutPrefix(param, []byte("cmdline_url=")); ok {
				command = string(percentDecodeBytes(val))
			} else if val, ok := bytes.CutPrefix(param, []byte("cmdline=")); ok {
				command = unescapeCmdline(val)
			}
		}
		return PromptMark{Kind: PromptMarkOutputStart, Command: command}, true
	case "D":
		var exitCode *int
		if len(parts) > 1 && len(parts[1]) > 0 && bytes.IndexByte(parts[1], '=') < 0 {
			if n, err := strconv.Atoi(string(parts[1])); err == nil {
				exitCode = &n
			}
		}
		return PromptMark{Kind: PromptMarkCommandEnd, ExitCode: exitCode}, true
	default:
		return PromptMark{}, false
	}
}

func unescapeCmdline(raw []byte) string {
	out := make([]byte, 0, len(raw))
	for i := 0; i < len(raw); {
		if raw[i] == '\\' && i+1 < len(raw) {
			switch raw[i+1] {
			case '\\':
				out = append(out, '\\')
				i += 2
				continue
			case 'x':
				if i+3 < len(raw) {
					if v, err := strconv.ParseUint(string(raw[i+2:i+4]), 16, 8); err == nil {
						out = append(out, byte(v))
						i += 4
						continue
					}
				}
			}
		}
		out = append(out, raw[i])
		i++
	}
	return string(out)
}

// ParsePwd parses OSC 7 payloads: file://host/path (percent-encoded),
// kitty-shell-cwd://host/path (unencoded), or a bare path.
func ParsePwd(raw []byte) (string, bool) {
	rest := raw
	encoded := false
	if stripped, ok := bytes.CutPrefix(raw, []byte("file://")); ok {
		rest = stripped
		encoded = true
	} else if stripped, ok := bytes.CutPrefix(raw, []byte("kitty-shell-cwd://")); ok {
		rest = stripped
	}
	start := bytes.IndexByte(rest, '/')
	if start < 0 {
		return "", false
	}
	pathPart := rest[start:]
	if encoded {
		pathPart = percentDecodeBytes(pathPart)
	}
	return string(pathPart), true
}

func percentDecodeBytes(in []byte) []byte {
	out := make([]byte, 0, len(in))
	for i := 0; i < len(in); {
		if in[i] == '%' && i+2 < len(in) {
			hi, ok1 := hexDigit(in[i+1])
			lo, ok2 := hexDigit(in[i+2])
			if ok1 && ok2 {
				out = append(out, (hi<<4)|lo)
				i += 3
				continue
			}
		}
		out = append(out, in[i])
		i++
	}
	return out
}

func hexDigit(b byte) (byte, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	default:
		return 0, false
	}
}
