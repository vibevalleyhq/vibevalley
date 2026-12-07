package protocol

import (
	"encoding/binary"
	"strings"

	"github.com/google/uuid"
)

const crockfordAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// NewTraceID generates a 26-character Crockford Base32 ULID string backed by UUIDv7.
func NewTraceID() string {
	u, err := uuid.NewV7()
	if err != nil {
		u = uuid.New()
	}
	hi := binary.BigEndian.Uint64(u[0:8])
	lo := binary.BigEndian.Uint64(u[8:16])
	return encodeULID(hi, lo)
}

// NormalizeTraceID trims an optional trace identifier, discarding blank strings or legacy "0".
func NormalizeTraceID(traceID *string) *string {
	if traceID == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*traceID)
	if trimmed == "" || trimmed == "0" {
		return nil
	}
	return &trimmed
}

// IsValidTraceID reports whether traceID is a valid 26-character Crockford Base32 ULID.
func IsValidTraceID(traceID string) bool {
	if len(traceID) != 26 {
		return false
	}
	for i := 0; i < 26; i++ {
		if strings.IndexByte(crockfordAlphabet, traceID[i]) < 0 {
			return false
		}
	}
	return true
}

func encodeULID(hi, lo uint64) string {
	var buf [26]byte
	for i := 25; i >= 0; i-- {
		buf[i] = crockfordAlphabet[lo&0x1f]
		lo = (lo >> 5) | (hi << 59)
		hi >>= 5
	}
	return string(buf[:])
}
