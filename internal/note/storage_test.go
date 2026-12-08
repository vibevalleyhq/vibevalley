package note

import "testing"

func makeVP8XHeader(w, h int) []byte {
	b := make([]byte, 30)
	copy(b[0:4], "RIFF")
	copy(b[8:12], "WEBP")
	copy(b[12:16], "VP8X")
	wm1 := w - 1
	hm1 := h - 1
	b[24] = byte(wm1)
	b[25] = byte(wm1 >> 8)
	b[26] = byte(wm1 >> 16)
	b[27] = byte(hm1)
	b[28] = byte(hm1 >> 8)
	b[29] = byte(hm1 >> 16)
	return b
}

func TestDecodeWebPDimensionsVP8X(t *testing.T) {
	cases := []struct {
		name string
		w, h int
	}{
		{name: "256x256_low_byte_ff", w: 256, h: 256},
		{name: "1024x768_multiples_of_256", w: 1024, h: 768},
		{name: "1600x900", w: 1600, h: 900},
		{name: "65536x512_two_low_bytes_ff", w: 65536, h: 512},
		{name: "1x1_min", w: 1, h: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, h, err := decodeWebPDimensions(makeVP8XHeader(tc.w, tc.h))
			if err != nil {
				t.Fatalf("decodeWebPDimensions(%dx%d): %v", tc.w, tc.h, err)
			}
			if w != tc.w || h != tc.h {
				t.Fatalf("decodeWebPDimensions = (%d, %d), want (%d, %d)", w, h, tc.w, tc.h)
			}
		})
	}
}
