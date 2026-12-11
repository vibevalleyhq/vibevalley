package motion_test

import (
	"encoding/binary"
	"fmt"
)

// MIRBlobLZ4Flag is set in the high bit of a MIR1 blob length field when the blob payload
// is stored as [rawLen uint32 LE][LZ4 raw block bytes].
const MIRBlobLZ4Flag uint32 = 0x8000_0000

// LZ4DecompressBlock decodes a standard raw LZ4 block (Yann Collet spec / Apple COMPRESSION_LZ4_RAW)
// into dst and returns the number of bytes written.
func LZ4DecompressBlock(src, dst []byte) (int, error) {
	s, sl := 0, len(src)
	d, dl := 0, len(dst)
	for s < sl {
		token := int(src[s])
		s++

		litLen := token >> 4
		if litLen == 15 {
			for {
				if s >= sl {
					return d, fmt.Errorf("lz4: truncated literal length")
				}
				b := int(src[s])
				s++
				litLen += b
				if b != 255 {
					break
				}
			}
		}
		if s+litLen > sl || d+litLen > dl {
			return d, fmt.Errorf("lz4: literal out of bounds (lit=%d s=%d/%d d=%d/%d)", litLen, s, sl, d, dl)
		}
		copy(dst[d:d+litLen], src[s:s+litLen])
		s += litLen
		d += litLen

		if s >= sl {
			break
		}
		if s+2 > sl {
			return d, fmt.Errorf("lz4: truncated match offset")
		}
		offset := int(src[s]) | int(src[s+1])<<8
		s += 2
		if offset == 0 || offset > d {
			return d, fmt.Errorf("lz4: invalid match offset %d at dst=%d", offset, d)
		}

		matchLen := (token & 0x0F) + 4
		if matchLen == 19 {
			for {
				if s >= sl {
					return d, fmt.Errorf("lz4: truncated match length")
				}
				b := int(src[s])
				s++
				matchLen += b
				if b != 255 {
					break
				}
			}
		}
		if d+matchLen > dl {
			return d, fmt.Errorf("lz4: match overflow (match=%d d=%d/%d)", matchLen, d, dl)
		}
		mStart := d - offset
		if offset >= matchLen {
			copy(dst[d:d+matchLen], dst[mStart:mStart+matchLen])
			d += matchLen
		} else {
			// Overlapping copy (RLE / short period): copy byte-by-byte.
			for range matchLen {
				dst[d] = dst[mStart]
				d++
				mStart++
			}
		}
	}
	return d, nil
}

// LZ4CompressBlock encodes src into a standard raw LZ4 block using a fast 16K hash table.
func LZ4CompressBlock(src []byte) []byte {
	n := len(src)
	if n == 0 {
		return nil
	}
	dst := make([]byte, 0, n+n/255+16)
	const (
		minMatch    = 4
		hashLog     = 14
		hashSize    = 1 << hashLog
		maxDistance = 65535
		mfLimit     = 12
	)
	var table [hashSize]int
	for i := range table {
		table[i] = -1
	}

	writeExtLen := func(v int) {
		for v >= 255 {
			dst = append(dst, 255)
			v -= 255
		}
		dst = append(dst, byte(v))
	}

	anchor := 0
	s := 0
	mflimitPos := n - mfLimit
	matchLimit := n - 5

	for s <= mflimitPos {
		seq := binary.LittleEndian.Uint32(src[s : s+4])
		h := (seq * 2654435761) >> (32 - hashLog)
		ref := table[h]
		table[h] = s

		if ref < 0 || s-ref > maxDistance || binary.LittleEndian.Uint32(src[ref:ref+4]) != seq {
			s++
			continue
		}

		// Extend match forward.
		mLen := minMatch
		for s+mLen < matchLimit && src[ref+mLen] == src[s+mLen] {
			mLen++
		}

		litLen := s - anchor
		tokPos := len(dst)
		dst = append(dst, 0)
		var tok byte
		if litLen >= 15 {
			tok = 0xF0
			writeExtLen(litLen - 15)
		} else {
			tok = byte(litLen << 4)
		}
		dst = append(dst, src[anchor:s]...)

		dist := uint16(s - ref)
		dst = append(dst, byte(dist), byte(dist>>8))

		mlCode := mLen - minMatch
		if mlCode >= 15 {
			tok |= 0x0F
			writeExtLen(mlCode - 15)
		} else {
			tok |= byte(mlCode)
		}
		dst[tokPos] = tok

		s += mLen
		anchor = s
	}

	// Emit trailing literals.
	litLen := n - anchor
	if litLen >= 15 {
		dst = append(dst, 0xF0)
		writeExtLen(litLen - 15)
	} else {
		dst = append(dst, byte(litLen<<4))
	}
	dst = append(dst, src[anchor:n]...)
	return dst
}
