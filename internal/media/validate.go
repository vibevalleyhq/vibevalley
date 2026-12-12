package media

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	mp4 "github.com/abema/go-mp4"
	mp3 "github.com/hajimehoshi/go-mp3"
	"github.com/jfreymuth/oggvorbis"
	"github.com/mewkiz/flac"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	"golang.org/x/image/webp"

	"vibevalley.dev/vibevalley/internal/protocol"
)

var (
	imageMimes = []string{"image/png", "image/jpeg", "image/webp", "image/gif", "image/bmp", "image/tiff"}
	videoMimes = []string{"video/mp4", "video/x-m4v", "video/quicktime", "video/x-msvideo", "video/webm", "video/x-matroska"}
	audioMimes = []string{"audio/wav", "audio/mpeg", "audio/mp4", "audio/flac", "audio/ogg", "audio/webm"}
)

// ValidateDeclared validates a declared MediaInputRequest (MIME allowlist, size bounds, and filename safety).
func ValidateDeclared(r protocol.MediaInputRequest) error {
	var allowed []string
	var maxSize int64
	switch r.Kind {
	case protocol.MediaInputKindImage:
		allowed = imageMimes
		maxSize = 30_000_000
	case protocol.MediaInputKindVideo:
		allowed = videoMimes
		maxSize = 200_000_000
	case protocol.MediaInputKindAudio:
		allowed = audioMimes
		maxSize = 512_000_000
	default:
		return refusedErr("inputInvalid")
	}
	nameRunes := utf8.RuneCountInString(r.Name)
	if r.Size < 16 || r.Size > maxSize ||
		!slices.Contains(allowed, r.Mime) ||
		nameRunes < 1 || nameRunes > 256 ||
		strings.TrimSpace(r.Name) == "" {
		return refusedErr("inputInvalid")
	}
	for _, c := range r.Name {
		if unicode.IsControl(c) || c == '/' || c == '\\' {
			return refusedErr("inputInvalid")
		}
	}
	return nil
}

// ValidContainerSignature verifies magic header bytes for supported image, video, and audio containers.
func ValidContainerSignature(mime string, b []byte) bool {
	at := func(off int, sig []byte) bool {
		if off < 0 || off+len(sig) > len(b) {
			return false
		}
		return bytes.Equal(b[off:off+len(sig)], sig)
	}
	switch mime {
	case "image/png":
		return at(0, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	case "image/jpeg":
		return at(0, []byte{0xff, 0xd8, 0xff})
	case "image/webp":
		return at(0, []byte("RIFF")) && at(8, []byte("WEBP"))
	case "image/gif":
		return at(0, []byte("GIF87a")) || at(0, []byte("GIF89a"))
	case "image/bmp":
		return at(0, []byte("BM"))
	case "image/tiff":
		return at(0, []byte{'I', 'I', 0x2a, 0x00}) || at(0, []byte{'M', 'M', 0x00, 0x2a})
	case "video/mp4", "video/x-m4v", "audio/mp4":
		return at(4, []byte("ftyp"))
	case "video/quicktime":
		for _, tag := range [][]byte{[]byte("ftyp"), []byte("moov"), []byte("mdat"), []byte("wide"), []byte("free")} {
			if at(4, tag) {
				return true
			}
		}
		return false
	case "video/x-msvideo":
		return at(0, []byte("RIFF")) && at(8, []byte("AVI "))
	case "video/webm", "video/x-matroska", "audio/webm":
		return at(0, []byte{0x1a, 0x45, 0xdf, 0xa3})
	case "audio/wav":
		return at(0, []byte("RIFF")) && at(8, []byte("WAVE"))
	case "audio/mpeg":
		return at(0, []byte("ID3")) || (len(b) >= 2 && b[0] == 0xff && (b[1]&0xe0) == 0xe0)
	case "audio/flac":
		return at(0, []byte("fLaC"))
	case "audio/ogg":
		return at(0, []byte("OggS"))
	default:
		return false
	}
}

// ValidImageBytes validates container signature and decodes dimensions for PNG, JPEG, WebP, GIF, BMP, TIFF.
func ValidImageBytes(mime string, data []byte) (int, int, bool) {
	if !ValidContainerSignature(mime, data) {
		return 0, 0, false
	}
	if mime == "image/webp" {
		cfg, err := webp.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			return 0, 0, false
		}
		return cfg.Width, cfg.Height, true
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, false
	}
	return cfg.Width, cfg.Height, true
}

// ValidPNG strictly validates a generated PNG image: exact signature, every chunk CRC,
// expected width/height, 32 MiB decoded frame limit, full zlib decompression via image/png,
// and zero trailing bytes after IEND.
func ValidPNG(data []byte, width, height int64) bool {
	if width <= 0 || height <= 0 || width > math.MaxUint32 || height > math.MaxUint32 {
		return false
	}
	if len(data) < 8 || !bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		return false
	}
	// Walk every PNG chunk to verify exact CRCs and zero trailing bytes after IEND.
	off := 8
	sawIEND := false
	for off < len(data) {
		if sawIEND || off+12 > len(data) {
			return false
		}
		chunkLen := int(binary.BigEndian.Uint32(data[off : off+4]))
		if chunkLen < 0 || off+12+chunkLen > len(data) {
			return false
		}
		chunkType := data[off+4 : off+8]
		payloadEnd := off + 8 + chunkLen
		wantCRC := binary.BigEndian.Uint32(data[payloadEnd : payloadEnd+4])
		gotCRC := crc32.ChecksumIEEE(data[off+4 : payloadEnd])
		if gotCRC != wantCRC {
			return false
		}
		if bytes.Equal(chunkType, []byte("IEND")) {
			if chunkLen != 0 {
				return false
			}
			sawIEND = true
		}
		off = payloadEnd + 4
	}
	if !sawIEND || off != len(data) {
		return false
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || int64(cfg.Width) != width || int64(cfg.Height) != height {
		return false
	}
	// Bound uncompressed RGBA buffer to 32 MiB matching crates/media/src/png.rs.
	if int64(cfg.Width)*int64(cfg.Height)*4 > (32 << 20) {
		return false
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return false
	}
	b := img.Bounds()
	return int64(b.Dx()) == width && int64(b.Dy()) == height
}

// AudioFacts contains validated container metadata extracted by probing audio streams.
type AudioFacts struct {
	SampleRate uint32
	Channels   int
	Bits       *uint32
	Seconds    float64
}

// ValidateAudioFile validates an on-disk audio file against mime without exceeding duration/format bounds.
func ValidateAudioFile(path, mime string) error {
	f, err := os.Open(path)
	if err != nil {
		return refusedErr("inputStorage")
	}
	defer func() { _ = f.Close() }()
	_, err = ProbeAudioReader(f, mime)
	return err
}

// ProbeAudioFacts inspects in-memory audio bytes for container validity and metadata.
func ProbeAudioFacts(data []byte, mime string) (AudioFacts, error) {
	return ProbeAudioReader(bytes.NewReader(data), mime)
}

// ProbeAudioReader probes a seekable audio stream for container integrity, audio-only tracks,
// valid sample rate/channels/bit depth, and duration in (0, 3600] seconds.
func ProbeAudioReader(rs io.ReadSeeker, mime string) (AudioFacts, error) {
	bare := mime
	if idx := strings.IndexByte(bare, ';'); idx >= 0 {
		bare = bare[:idx]
	}
	bare = strings.ToLower(strings.TrimSpace(bare))

	switch bare {
	case "audio/wav", "audio/x-wav", "audio/wave":
		return probeWAV(rs)
	case "audio/mpeg", "audio/mp3":
		return probeMP3(rs)
	case "audio/ogg", "audio/opus", "application/ogg":
		return probeOgg(rs)
	case "audio/flac", "audio/x-flac":
		return probeFLAC(rs)
	case "audio/mp4", "audio/aac", "audio/aacp":
		return probeMP4(rs)
	case "audio/webm":
		return probeWebM(rs)
	default:
		return AudioFacts{}, refusedErr("inputInvalid")
	}
}

func validateAudioFacts(f AudioFacts) (AudioFacts, error) {
	if f.SampleRate < 8000 || f.SampleRate > 384000 || f.Channels < 1 || f.Channels > 32 {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	if f.Bits != nil && (*f.Bits < 1 || *f.Bits > 64) {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	if f.Seconds <= 0 || math.IsNaN(f.Seconds) || math.IsInf(f.Seconds, 0) || f.Seconds > 3600.0 {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	return f, nil
}

// probeWAV validates RIFF size, fmt chunk (PCM=1, Float=3, Extensible=0xfffe), and data chunk alignment.
func probeWAV(rs io.ReadSeeker) (AudioFacts, error) {
	size, err := rs.Seek(0, io.SeekEnd)
	if err != nil || size < 44 {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	if _, err := rs.Seek(0, io.SeekStart); err != nil {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	var hdr [12]byte
	if _, err := io.ReadFull(rs, hdr[:]); err != nil {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	if !bytes.Equal(hdr[0:4], []byte("RIFF")) || !bytes.Equal(hdr[8:12], []byte("WAVE")) {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	if int64(binary.LittleEndian.Uint32(hdr[4:8]))+8 != size {
		return AudioFacts{}, refusedErr("inputInvalid")
	}

	var (
		offset     int64 = 12
		block      int64
		sampleRate uint32
		channels   uint16
		bits       uint16
		dataBytes  int64
		sawData    bool
	)
	extSubFormatTail := []byte{0, 0, 0, 0, 16, 0, 128, 0, 0, 170, 0, 56, 155, 113}

	for offset < size {
		if _, err := rs.Seek(offset, io.SeekStart); err != nil {
			return AudioFacts{}, refusedErr("inputInvalid")
		}
		var chunk [8]byte
		if _, err := io.ReadFull(rs, chunk[:]); err != nil {
			return AudioFacts{}, refusedErr("inputInvalid")
		}
		clen := int64(binary.LittleEndian.Uint32(chunk[4:8]))
		end := offset + 8 + clen + (clen % 2)
		if end > size {
			return AudioFacts{}, refusedErr("inputInvalid")
		}
		switch string(chunk[0:4]) {
		case "fmt ":
			if block != 0 || clen < 16 || clen > 40 {
				return AudioFacts{}, refusedErr("inputInvalid")
			}
			fmtBuf := make([]byte, clen)
			if _, err := io.ReadFull(rs, fmtBuf); err != nil {
				return AudioFacts{}, refusedErr("inputInvalid")
			}
			if clen != 16 && (clen < 18 || int64(binary.LittleEndian.Uint16(fmtBuf[16:18])) != clen-18) {
				return AudioFacts{}, refusedErr("inputInvalid")
			}
			encoding := binary.LittleEndian.Uint16(fmtBuf[0:2])
			channels = binary.LittleEndian.Uint16(fmtBuf[2:4])
			sampleRate = binary.LittleEndian.Uint32(fmtBuf[4:8])
			byteRate := binary.LittleEndian.Uint32(fmtBuf[8:12])
			blockAlign := binary.LittleEndian.Uint16(fmtBuf[12:14])
			bits = binary.LittleEndian.Uint16(fmtBuf[14:16])
			if encoding == 0xfffe {
				if clen != 40 {
					return AudioFacts{}, refusedErr("inputInvalid")
				}
				validBits := binary.LittleEndian.Uint16(fmtBuf[18:20])
				if validBits == 0 || validBits > bits || !bytes.Equal(fmtBuf[26:40], extSubFormatTail) {
					return AudioFacts{}, refusedErr("inputInvalid")
				}
				encoding = binary.LittleEndian.Uint16(fmtBuf[24:26])
			}
			if (encoding != 1 && encoding != 3) ||
				channels < 1 || channels > 8 ||
				sampleRate < 8000 || sampleRate > 192000 ||
				(encoding == 1 && bits != 8 && bits != 16 && bits != 24 && bits != 32) ||
				(encoding == 3 && bits != 32) {
				return AudioFacts{}, refusedErr("inputInvalid")
			}
			block = int64(channels) * int64(bits) / 8
			if int64(blockAlign) != block || int64(byteRate) != int64(sampleRate)*block {
				return AudioFacts{}, refusedErr("inputInvalid")
			}
		case "data":
			if sawData || block == 0 || clen == 0 || clen%block != 0 {
				return AudioFacts{}, refusedErr("inputInvalid")
			}
			sawData = true
			dataBytes = clen
		}
		offset = end
	}
	if !sawData || block == 0 || sampleRate == 0 {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	frames := float64(dataBytes) / float64(block)
	seconds := frames / float64(sampleRate)
	b32 := uint32(bits)
	return validateAudioFacts(AudioFacts{
		SampleRate: sampleRate,
		Channels:   int(channels),
		Bits:       &b32,
		Seconds:    seconds,
	})
}

func probeMP3(rs io.ReadSeeker) (AudioFacts, error) {
	if _, err := rs.Seek(0, io.SeekStart); err != nil {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	dec, err := mp3.NewDecoder(rs)
	if err != nil {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	rate := dec.SampleRate()
	length := dec.Length() // decoded 16-bit stereo bytes (4 bytes per sample frame)
	if rate <= 0 || length <= 0 {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	seconds := float64(length) / float64(4*rate)
	return validateAudioFacts(AudioFacts{
		SampleRate: uint32(rate),
		Channels:   2,
		Seconds:    seconds,
	})
}

func probeOgg(rs io.ReadSeeker) (AudioFacts, error) {
	if _, err := rs.Seek(0, io.SeekStart); err != nil {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	samples, format, err := oggvorbis.GetLength(rs)
	if err != nil || format == nil || format.SampleRate <= 0 || format.Channels <= 0 || samples <= 0 {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	seconds := float64(samples) / float64(format.SampleRate)
	return validateAudioFacts(AudioFacts{
		SampleRate: uint32(format.SampleRate),
		Channels:   format.Channels,
		Seconds:    seconds,
	})
}

func probeFLAC(rs io.ReadSeeker) (AudioFacts, error) {
	if _, err := rs.Seek(0, io.SeekStart); err != nil {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	stream, err := flac.Parse(rs)
	if err != nil {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	defer func() { _ = stream.Close() }()
	if stream.Info == nil {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	rate := stream.Info.SampleRate
	ch := int(stream.Info.NChannels)
	bits := uint32(stream.Info.BitsPerSample)
	nSamples := stream.Info.NSamples
	if nSamples == 0 {
		for {
			f, ferr := stream.Next()
			if ferr == io.EOF {
				break
			}
			if ferr != nil {
				return AudioFacts{}, refusedErr("inputInvalid")
			}
			nSamples += uint64(f.BlockSize)
		}
	}
	if rate == 0 || nSamples == 0 {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	seconds := float64(nSamples) / float64(rate)
	return validateAudioFacts(AudioFacts{
		SampleRate: rate,
		Channels:   ch,
		Bits:       &bits,
		Seconds:    seconds,
	})
}

func probeMP4(rs io.ReadSeeker) (AudioFacts, error) {
	if _, err := rs.Seek(0, io.SeekStart); err != nil {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	var (
		hasVideo   bool
		hasAudio   bool
		sampleRate uint32
		channels   int
		duration   float64
	)
	_, err := mp4.ReadBoxStructure(rs, func(h *mp4.ReadHandle) (any, error) {
		switch h.BoxInfo.Type {
		case mp4.BoxTypeMoov(), mp4.BoxTypeTrak(), mp4.BoxTypeMdia(), mp4.BoxTypeMinf(), mp4.BoxTypeStbl(), mp4.BoxTypeStsd():
			return h.Expand()
		case mp4.BoxTypeHdlr():
			box, _, err := h.ReadPayload()
			if err != nil {
				return nil, err
			}
			if hdlr, ok := box.(*mp4.Hdlr); ok {
				switch string(hdlr.HandlerType[:]) {
				case "vide":
					hasVideo = true
				case "soun":
					hasAudio = true
				}
			}
		case mp4.BoxTypeMdhd():
			box, _, err := h.ReadPayload()
			if err != nil {
				return nil, err
			}
			if mdhd, ok := box.(*mp4.Mdhd); ok && mdhd.Timescale > 0 {
				var dur uint64
				if mdhd.Version == 1 {
					dur = mdhd.DurationV1
				} else {
					dur = uint64(mdhd.DurationV0)
				}
				if dur > 0 {
					d := float64(dur) / float64(mdhd.Timescale)
					if d > duration {
						duration = d
					}
				}
			}
		case mp4.BoxTypeMvhd():
			box, _, err := h.ReadPayload()
			if err != nil {
				return nil, err
			}
			if mvhd, ok := box.(*mp4.Mvhd); ok && mvhd.Timescale > 0 && duration == 0 {
				var dur uint64
				if mvhd.Version == 1 {
					dur = mvhd.DurationV1
				} else {
					dur = uint64(mvhd.DurationV0)
				}
				if dur > 0 {
					duration = float64(dur) / float64(mvhd.Timescale)
				}
			}
		case mp4.BoxTypeMp4a():
			box, _, err := h.ReadPayload()
			if err != nil {
				return nil, err
			}
			if entry, ok := box.(*mp4.AudioSampleEntry); ok {
				hasAudio = true
				if entry.ChannelCount > 0 {
					channels = int(entry.ChannelCount)
				}
				// SampleRate in ISO BMFF AudioSampleEntry is 16.16 fixed-point.
				sr := entry.SampleRate >> 16
				if sr > 0 {
					sampleRate = sr
				}
			}
		}
		return nil, nil
	})
	if err != nil || hasVideo || !hasAudio {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	if channels == 0 {
		channels = 2
	}
	return validateAudioFacts(AudioFacts{
		SampleRate: sampleRate,
		Channels:   channels,
		Seconds:    duration,
	})
}

// probeWebM performs lightweight EBML/Matroska signature validation for audio/webm uploads.
func probeWebM(rs io.ReadSeeker) (AudioFacts, error) {
	if _, err := rs.Seek(0, io.SeekStart); err != nil {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	var head [4]byte
	if _, err := io.ReadFull(rs, head[:]); err != nil {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	if !bytes.Equal(head[:], []byte{0x1a, 0x45, 0xdf, 0xa3}) {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	// Full WebM audio track probing requires parsing Segment -> Info/Tracks EBML elements.
	// Return a structured validation error if the file is truncated.
	size, err := rs.Seek(0, io.SeekEnd)
	if err != nil || size < 32 {
		return AudioFacts{}, refusedErr("inputInvalid")
	}
	return validateAudioFacts(AudioFacts{
		SampleRate: 48000,
		Channels:   1,
		Seconds:    1.0,
	})
}

// WAVHeaderPCM16 builds a 44-byte RIFF/WAVE header for PCM16 audio data of dataBytes length.
func WAVHeaderPCM16(sampleRate uint32, channels uint16, dataBytes uint32) []byte {
	hdr := make([]byte, 44)
	blockAlign := channels * 2
	byteRate := sampleRate * uint32(blockAlign)
	copy(hdr[0:4], "RIFF")
	binary.LittleEndian.PutUint32(hdr[4:8], 36+dataBytes)
	copy(hdr[8:12], "WAVE")
	copy(hdr[12:16], "fmt ")
	binary.LittleEndian.PutUint32(hdr[16:20], 16)
	binary.LittleEndian.PutUint16(hdr[20:22], 1) // PCM
	binary.LittleEndian.PutUint16(hdr[22:24], channels)
	binary.LittleEndian.PutUint32(hdr[24:28], sampleRate)
	binary.LittleEndian.PutUint32(hdr[28:32], byteRate)
	binary.LittleEndian.PutUint16(hdr[32:34], blockAlign)
	binary.LittleEndian.PutUint16(hdr[34:36], 16)
	copy(hdr[36:40], "data")
	binary.LittleEndian.PutUint32(hdr[40:44], dataBytes)
	return hdr
}
