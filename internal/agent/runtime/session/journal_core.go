package session

import (
	"fmt"
	"strings"
	"time"
)

const (
	KeepEvents      = 240
	MaxStartedCalls = 512
	TextMax         = 6000
	AskedMax        = 2000
	InputMax        = 4000
	OutputHead      = 2000
	OutputTail      = 4000
	PushAfter       = 300 * time.Millisecond
	SaveAfter       = 1500 * time.Millisecond
)

// ClipOutput preserves head + tail of long tool outputs with an ellipsis note in between.
func ClipOutput(text string) string {
	runes := []rune(text)
	n := len(runes)
	if n <= OutputHead+OutputTail+40 {
		return text
	}
	omitted := n - OutputHead - OutputTail
	return fmt.Sprintf("%s\n…（中间省略 %d 字）\n%s", string(runes[:OutputHead]), omitted, string(runes[n-OutputTail:]))
}

// AppendCapped appends delta onto dst up to maxUnits UTF-16 code units.
// Returns true if dst changed.
func AppendCapped(dst *string, units *int, truncated *bool, delta string, maxUnits int) bool {
	if *truncated || delta == "" {
		return false
	}
	isASCII := true
	for i := 0; i < len(delta); i++ {
		if delta[i] >= 0x80 {
			isASCII = false
			break
		}
	}
	if isASCII && *units+len(delta) <= maxUnits {
		*dst += delta
		*units += len(delta)
		return true
	}
	before := len(*dst)
	var b strings.Builder
	b.Grow(len(delta))
	for _, r := range delta {
		rl := 1
		if r >= 0x10000 {
			rl = 2
		}
		if *units+rl > maxUnits {
			b.WriteRune('…')
			*truncated = true
			break
		}
		b.WriteRune(r)
		*units += rl
	}
	if b.Len() > 0 {
		*dst += b.String()
	}
	return len(*dst) != before
}
