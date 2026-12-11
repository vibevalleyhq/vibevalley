package platform

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"image/color/palette"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"math"
	"os"
)

func encodeAnimatedGIF(
	ctx context.Context,
	outPath string,
	fps float64,
	totalFrames int,
	renderFrame func(int) (*image.RGBA, error),
	onFrame func(int),
) error {
	delay := max(2, int(math.Round(100.0/fps)))
	anim := &gif.GIF{
		Image: make([]*image.Paletted, 0, totalFrames),
		Delay: make([]int, 0, totalFrames),
	}
	for f := range totalFrames {
		if err := ctx.Err(); err != nil {
			return err
		}
		img, err := renderFrame(f)
		if err != nil {
			return err
		}
		pal := image.NewPaletted(img.Bounds(), palette.Plan9)
		draw.FloydSteinberg.Draw(pal, img.Bounds(), img, image.Point{})
		anim.Image = append(anim.Image, pal)
		anim.Delay = append(anim.Delay, delay)
		onFrame(f + 1)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, anim); err != nil {
		return fmt.Errorf("video_export: gif encode: %w", err)
	}
	return os.WriteFile(outPath, buf.Bytes(), 0o644)
}

func encodeMJPEGAVI(
	ctx context.Context,
	outPath string,
	width, height int,
	fps float64,
	totalFrames int,
	renderFrame func(int) (*image.RGBA, error),
	onFrame func(int),
) error {
	frames := make([][]byte, 0, totalFrames)
	for f := range totalFrames {
		if err := ctx.Err(); err != nil {
			return err
		}
		img, err := renderFrame(f)
		if err != nil {
			return err
		}
		var jb bytes.Buffer
		if err := jpeg.Encode(&jb, img, &jpeg.Options{Quality: 85}); err != nil {
			return fmt.Errorf("video_export: jpeg frame %d: %w", f, err)
		}
		frames = append(frames, jb.Bytes())
		onFrame(f + 1)
	}

	// Build RIFF AVI MJPEG stream.
	var movi bytes.Buffer
	movi.WriteString("movi")
	var idx1 bytes.Buffer
	offset := uint32(4)
	maxChunk := uint32(0)
	for _, jf := range frames {
		sz := uint32(len(jf))
		if sz > maxChunk {
			maxChunk = sz
		}
		movi.WriteString("00dc")
		_ = binary.Write(&movi, binary.LittleEndian, sz)
		movi.Write(jf)
		if sz%2 == 1 {
			movi.WriteByte(0)
		}
		idx1.WriteString("00dc")
		_ = binary.Write(&idx1, binary.LittleEndian, uint32(0x10)) // AVIIF_KEYFRAME
		_ = binary.Write(&idx1, binary.LittleEndian, offset)
		_ = binary.Write(&idx1, binary.LittleEndian, sz)
		padded := sz + (sz % 2)
		offset += 8 + padded
	}

	usPerFrame := uint32(math.Round(1_000_000.0 / fps))
	var avih bytes.Buffer
	_ = binary.Write(&avih, binary.LittleEndian, [14]uint32{
		usPerFrame,
		maxChunk * uint32(fps),
		0,
		0x10, // AVIF_HASINDEX
		uint32(len(frames)),
		0,
		1,
		maxChunk,
		uint32(width),
		uint32(height),
		0, 0, 0, 0,
	})

	var strh bytes.Buffer
	strh.WriteString("vids")
	strh.WriteString("MJPG")
	_ = binary.Write(&strh, binary.LittleEndian, [12]uint32{
		0, 0, 0, 1, uint32(math.Round(fps)), 0, uint32(len(frames)), maxChunk, 0, 0,
		uint32(width) | (uint32(height) << 16), 0,
	})

	var strf bytes.Buffer
	_ = binary.Write(&strf, binary.LittleEndian, uint32(40))
	_ = binary.Write(&strf, binary.LittleEndian, int32(width))
	_ = binary.Write(&strf, binary.LittleEndian, int32(height))
	_ = binary.Write(&strf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&strf, binary.LittleEndian, uint16(24))
	strf.WriteString("MJPG")
	_ = binary.Write(&strf, binary.LittleEndian, uint32(width*height*3))
	_ = binary.Write(&strf, binary.LittleEndian, [4]uint32{0, 0, 0, 0})

	var strl bytes.Buffer
	strl.WriteString("strl")
	writeRIFFChunk(&strl, "strh", strh.Bytes())
	writeRIFFChunk(&strl, "strf", strf.Bytes())

	var hdrl bytes.Buffer
	hdrl.WriteString("hdrl")
	writeRIFFChunk(&hdrl, "avih", avih.Bytes())
	writeRIFFChunk(&hdrl, "LIST", strl.Bytes())

	var body bytes.Buffer
	body.WriteString("AVI ")
	writeRIFFChunk(&body, "LIST", hdrl.Bytes())
	writeRIFFChunk(&body, "LIST", movi.Bytes())
	writeRIFFChunk(&body, "idx1", idx1.Bytes())

	var out bytes.Buffer
	writeRIFFChunk(&out, "RIFF", body.Bytes())
	return os.WriteFile(outPath, out.Bytes(), 0o644)
}

func writeRIFFChunk(dst *bytes.Buffer, fourCC string, payload []byte) {
	dst.WriteString(fourCC)
	_ = binary.Write(dst, binary.LittleEndian, uint32(len(payload)))
	dst.Write(payload)
	if len(payload)%2 == 1 {
		dst.WriteByte(0)
	}
}

// encodePureGoMJPEGMP4 writes a valid ISO BMFF (.mp4 / .mov) container carrying MJPEG video samples
// with ftyp, mdat, and moov/trak/stbl boxes when no external ffmpeg binary is present.
func encodePureGoMJPEGMP4(
	ctx context.Context,
	outPath string,
	format VideoExportFormat,
	width, height int,
	fps float64,
	totalFrames int,
	renderFrame func(int) (*image.RGBA, error),
	onFrame func(int),
) error {
	jpegs := make([][]byte, 0, totalFrames)
	for f := range totalFrames {
		if err := ctx.Err(); err != nil {
			return err
		}
		img, err := renderFrame(f)
		if err != nil {
			return err
		}
		var jb bytes.Buffer
		if err := jpeg.Encode(&jb, img, &jpeg.Options{Quality: 85}); err != nil {
			return fmt.Errorf("video_export: mp4 jpeg frame %d: %w", f, err)
		}
		jpegs = append(jpegs, jb.Bytes())
		onFrame(f + 1)
	}

	brand := "isom"
	if format == VideoFormatMOV {
		brand = "qt  "
	}
	var ftypBody bytes.Buffer
	ftypBody.WriteString(brand)
	_ = binary.Write(&ftypBody, binary.BigEndian, uint32(512))
	ftypBody.WriteString("isomiso2mp41")
	ftypBox := makeMP4Box("ftyp", ftypBody.Bytes())

	mdatHeaderSize := uint32(8)
	baseOffset := uint32(len(ftypBox)) + mdatHeaderSize
	var mdatBody bytes.Buffer
	offsets := make([]uint32, len(jpegs))
	sizes := make([]uint32, len(jpegs))
	cur := baseOffset
	for i, jf := range jpegs {
		offsets[i] = cur
		sizes[i] = uint32(len(jf))
		mdatBody.Write(jf)
		cur += uint32(len(jf))
	}
	mdatBox := makeMP4Box("mdat", mdatBody.Bytes())

	timescale := uint32(math.Round(fps)) * 100
	sampleDelta := uint32(100)
	duration := uint32(len(jpegs)) * sampleDelta

	moovBox := buildMP4Moov(width, height, timescale, duration, sampleDelta, sizes, offsets)

	var out bytes.Buffer
	out.Write(ftypBox)
	out.Write(mdatBox)
	out.Write(moovBox)
	return os.WriteFile(outPath, out.Bytes(), 0o644)
}

func makeMP4Box(kind string, body []byte) []byte {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.BigEndian, uint32(8+len(body)))
	b.WriteString(kind)
	b.Write(body)
	return b.Bytes()
}

func makeMP4FullBox(kind string, version byte, flags uint32, body []byte) []byte {
	var full bytes.Buffer
	_ = binary.Write(&full, binary.BigEndian, (uint32(version)<<24)|(flags&0xFFFFFF))
	full.Write(body)
	return makeMP4Box(kind, full.Bytes())
}

func buildMP4Moov(width, height int, timescale, duration, sampleDelta uint32, sizes, offsets []uint32) []byte {
	identityMatrix := [9]uint32{0x00010000, 0, 0, 0, 0x00010000, 0, 0, 0, 0x40000000}

	var mvhd bytes.Buffer
	_ = binary.Write(&mvhd, binary.BigEndian, uint32(0)) // creation
	_ = binary.Write(&mvhd, binary.BigEndian, uint32(0)) // mod
	_ = binary.Write(&mvhd, binary.BigEndian, timescale)
	_ = binary.Write(&mvhd, binary.BigEndian, duration)
	_ = binary.Write(&mvhd, binary.BigEndian, uint32(0x00010000)) // rate 1.0
	_ = binary.Write(&mvhd, binary.BigEndian, uint16(0x0100))     // volume 1.0
	mvhd.Write(make([]byte, 10))
	_ = binary.Write(&mvhd, binary.BigEndian, identityMatrix)
	mvhd.Write(make([]byte, 24))
	_ = binary.Write(&mvhd, binary.BigEndian, uint32(2)) // next_track_ID
	mvhdBox := makeMP4FullBox("mvhd", 0, 0, mvhd.Bytes())

	var tkhd bytes.Buffer
	_ = binary.Write(&tkhd, binary.BigEndian, uint32(0)) // creation
	_ = binary.Write(&tkhd, binary.BigEndian, uint32(0)) // mod
	_ = binary.Write(&tkhd, binary.BigEndian, uint32(1)) // track_ID
	_ = binary.Write(&tkhd, binary.BigEndian, uint32(0))
	_ = binary.Write(&tkhd, binary.BigEndian, duration)
	tkhd.Write(make([]byte, 16))
	_ = binary.Write(&tkhd, binary.BigEndian, identityMatrix)
	_ = binary.Write(&tkhd, binary.BigEndian, uint32(width)<<16)
	_ = binary.Write(&tkhd, binary.BigEndian, uint32(height)<<16)
	tkhdBox := makeMP4FullBox("tkhd", 0, 3, tkhd.Bytes())

	var mdhd bytes.Buffer
	_ = binary.Write(&mdhd, binary.BigEndian, uint32(0))
	_ = binary.Write(&mdhd, binary.BigEndian, uint32(0))
	_ = binary.Write(&mdhd, binary.BigEndian, timescale)
	_ = binary.Write(&mdhd, binary.BigEndian, duration)
	_ = binary.Write(&mdhd, binary.BigEndian, uint16(0x55C4))
	_ = binary.Write(&mdhd, binary.BigEndian, uint16(0))
	mdhdBox := makeMP4FullBox("mdhd", 0, 0, mdhd.Bytes())

	var hdlr bytes.Buffer
	_ = binary.Write(&hdlr, binary.BigEndian, uint32(0))
	hdlr.WriteString("vide")
	hdlr.Write(make([]byte, 12))
	hdlr.WriteString("Motion Video\x00")
	hdlrBox := makeMP4FullBox("hdlr", 0, 0, hdlr.Bytes())

	vmhdBox := makeMP4FullBox("vmhd", 0, 1, make([]byte, 8))
	urlBox := makeMP4FullBox("url ", 0, 1, nil)
	var dref bytes.Buffer
	_ = binary.Write(&dref, binary.BigEndian, uint32(1))
	dref.Write(urlBox)
	dinfBox := makeMP4Box("dinf", makeMP4FullBox("dref", 0, 0, dref.Bytes()))

	// VisualSampleEntry for Photo-JPEG ("jpeg")
	var jpegEntry bytes.Buffer
	jpegEntry.Write(make([]byte, 6))
	_ = binary.Write(&jpegEntry, binary.BigEndian, uint16(1)) // data_reference_index
	jpegEntry.Write(make([]byte, 16))
	_ = binary.Write(&jpegEntry, binary.BigEndian, uint16(width))
	_ = binary.Write(&jpegEntry, binary.BigEndian, uint16(height))
	_ = binary.Write(&jpegEntry, binary.BigEndian, uint32(0x00480000)) // 72dpi
	_ = binary.Write(&jpegEntry, binary.BigEndian, uint32(0x00480000))
	_ = binary.Write(&jpegEntry, binary.BigEndian, uint32(0))
	_ = binary.Write(&jpegEntry, binary.BigEndian, uint16(1))
	jpegEntry.Write(make([]byte, 32))
	_ = binary.Write(&jpegEntry, binary.BigEndian, uint16(0x0018))
	_ = binary.Write(&jpegEntry, binary.BigEndian, int16(-1))
	var stsd bytes.Buffer
	_ = binary.Write(&stsd, binary.BigEndian, uint32(1))
	stsd.Write(makeMP4Box("jpeg", jpegEntry.Bytes()))
	stsdBox := makeMP4FullBox("stsd", 0, 0, stsd.Bytes())

	var stts bytes.Buffer
	_ = binary.Write(&stts, binary.BigEndian, uint32(1))
	_ = binary.Write(&stts, binary.BigEndian, uint32(len(sizes)))
	_ = binary.Write(&stts, binary.BigEndian, sampleDelta)
	sttsBox := makeMP4FullBox("stts", 0, 0, stts.Bytes())

	var stsc bytes.Buffer
	_ = binary.Write(&stsc, binary.BigEndian, uint32(1))
	_ = binary.Write(&stsc, binary.BigEndian, uint32(1))
	_ = binary.Write(&stsc, binary.BigEndian, uint32(1))
	_ = binary.Write(&stsc, binary.BigEndian, uint32(1))
	stscBox := makeMP4FullBox("stsc", 0, 0, stsc.Bytes())

	var stsz bytes.Buffer
	_ = binary.Write(&stsz, binary.BigEndian, uint32(0))
	_ = binary.Write(&stsz, binary.BigEndian, uint32(len(sizes)))
	for _, s := range sizes {
		_ = binary.Write(&stsz, binary.BigEndian, s)
	}
	stszBox := makeMP4FullBox("stsz", 0, 0, stsz.Bytes())

	var stco bytes.Buffer
	_ = binary.Write(&stco, binary.BigEndian, uint32(len(offsets)))
	for _, o := range offsets {
		_ = binary.Write(&stco, binary.BigEndian, o)
	}
	stcoBox := makeMP4FullBox("stco", 0, 0, stco.Bytes())

	var stbl bytes.Buffer
	stbl.Write(stsdBox)
	stbl.Write(sttsBox)
	stbl.Write(stscBox)
	stbl.Write(stszBox)
	stbl.Write(stcoBox)
	stblBox := makeMP4Box("stbl", stbl.Bytes())

	var minf bytes.Buffer
	minf.Write(vmhdBox)
	minf.Write(dinfBox)
	minf.Write(stblBox)
	minfBox := makeMP4Box("minf", minf.Bytes())

	var mdia bytes.Buffer
	mdia.Write(mdhdBox)
	mdia.Write(hdlrBox)
	mdia.Write(minfBox)
	mdiaBox := makeMP4Box("mdia", mdia.Bytes())

	var trak bytes.Buffer
	trak.Write(tkhdBox)
	trak.Write(mdiaBox)
	trakBox := makeMP4Box("trak", trak.Bytes())

	var moov bytes.Buffer
	moov.Write(mvhdBox)
	moov.Write(trakBox)
	return makeMP4Box("moov", moov.Bytes())
}
