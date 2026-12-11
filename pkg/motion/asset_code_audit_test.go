package motion_test

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"vibevalley.dev/vibevalley/pkg/motion"
)

type auditFrameResult struct {
	Label   string
	Scene   string
	LocalT  float64
	GlobalT float64
	SSIM    float64
	PSNR    float64
	MeanL1  float64
	RefImg  *image.NRGBA
	GotImg  *image.NRGBA
}

func TestAuditAssetCodeDenseFrames(t *testing.T) {
	if os.Getenv("VIBEVALLEY_AUDIT_ASSET_CODE") == "" {
		t.Skip("set VIBEVALLEY_AUDIT_ASSET_CODE=1 to run 105+ frame visual audit")
	}

	home, _ := os.UserHomeDir()
	tsxDir := os.Getenv("VIBEVALLEY_ASSET_CODE_DIR")
	if tsxDir == "" {
		tsxDir = filepath.Join(home, "Movies", "VibeValley", "P932-asset-code")
	}
	goldenDir := os.Getenv("VIBEVALLEY_ASSET_CODE_GOLDEN_DIR")
	if goldenDir == "" {
		t.Skip("set VIBEVALLEY_ASSET_CODE_GOLDEN_DIR to run golden frame comparison")
	}
	const (
		outDir = "/tmp/vv-asset-code-audit"
		auditW = 960
		auditH = 540
	)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", outDir, err)
	}

	proj, err := motion.OpenProject(tsxDir)
	if err != nil {
		t.Fatalf("OpenProject(%s): %v", tsxDir, err)
	}
	defer proj.Close()

	// Log quantized scene start alignment.
	t.Logf("Loaded %s: %d scenes, duration=%.4fs", proj.Title, len(proj.Scenes), proj.Stage.Duration)
	for i, sc := range proj.Scenes {
		t.Logf("  scene[%02d] %-20s start=%10.6f dur=%8.4f", i, sc.Name, sc.Start, sc.Duration)
	}

	// ---- Suite A: All 16 official 60fps golden reference PNGs ----
	goldenFrames := []int{300, 1200, 2093, 2793, 3391, 3776, 5160, 5494, 6594, 7005, 7365, 8205, 9049, 10349, 10608, 10988}
	suiteA := make([]auditFrameResult, 0, len(goldenFrames))
	for _, fr := range goldenFrames {
		ts := float64(fr) / 60.0
		refPath := filepath.Join(goldenDir, fmt.Sprintf("native-%05d.png", fr))
		refImg, err := loadPNGNRGBA(refPath)
		if err != nil {
			t.Fatalf("load golden %s: %v", refPath, err)
		}
		if refImg.Bounds().Dx() != auditW || refImg.Bounds().Dy() != auditH {
			refImg = downsampleBoxNRGBA(refImg, auditW, auditH)
		}
		gotRaw, err := proj.RenderStill(ts, auditW, auditH)
		if err != nil {
			t.Fatalf("RenderStill(%.3f): %v", ts, err)
		}
		gotImg := rgbaToNRGBA(gotRaw)
		ssim, psnr, l1 := compareNRGBA(refImg, gotImg)
		suiteA = append(suiteA, auditFrameResult{
			Label:   fmt.Sprintf("f%05d (%.2fs)", fr, ts),
			Scene:   "golden",
			GlobalT: ts,
			SSIM:    ssim,
			PSNR:    psnr,
			MeanL1:  l1,
			RefImg:  refImg,
			GotImg:  gotImg,
		})
	}
	writeContactSheets(t, filepath.Join(outDir, "suite_a_golden"), suiteA, 8)

	var sumA float64
	t.Log("=== Suite A: 16 Official 60fps Golden Frames ===")
	for _, r := range suiteA {
		sumA += r.SSIM
		t.Logf("  %-18s SSIM=%.4f  PSNR=%5.2f dB  L1=%5.1f", r.Label, r.SSIM, r.PSNR, r.MeanL1)
	}
	t.Logf("Suite A mean SSIM = %.4f (%d frames) | sheets in %s", sumA/float64(len(suiteA)), len(suiteA), outDir)
}

func loadPNGNRGBA(path string) (*image.NRGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	im, err := png.Decode(f)
	if err != nil {
		return nil, err
	}
	b := im.Bounds()
	w, h := b.Dx(), b.Dy()
	if nrgba, ok := im.(*image.NRGBA); ok && nrgba.Stride == w*4 && b.Min.X == 0 && b.Min.Y == 0 {
		return nrgba, nil
	}
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			out.Set(x, y, im.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return out, nil
}

func downsampleBoxNRGBA(src *image.NRGBA, dstW, dstH int) *image.NRGBA {
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	if sw == dstW && sh == dstH {
		return src
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dstW, dstH))
	sx := float64(sw) / float64(dstW)
	sy := float64(sh) / float64(dstH)
	for y := range dstH {
		y0 := int(math.Floor(float64(y) * sy))
		y1 := int(math.Ceil(float64(y+1) * sy))
		if y1 <= y0 {
			y1 = y0 + 1
		}
		if y1 > sh {
			y1 = sh
		}
		for x := range dstW {
			x0 := int(math.Floor(float64(x) * sx))
			x1 := int(math.Ceil(float64(x+1) * sx))
			if x1 <= x0 {
				x1 = x0 + 1
			}
			if x1 > sw {
				x1 = sw
			}
			var sr, sg, sb, sa, cnt int
			for py := y0; py < y1; py++ {
				row := py * src.Stride
				for px := x0; px < x1; px++ {
					o := row + px*4
					sr += int(src.Pix[o])
					sg += int(src.Pix[o+1])
					sb += int(src.Pix[o+2])
					sa += int(src.Pix[o+3])
					cnt++
				}
			}
			do := y*dst.Stride + x*4
			dst.Pix[do] = uint8(sr / cnt)
			dst.Pix[do+1] = uint8(sg / cnt)
			dst.Pix[do+2] = uint8(sb / cnt)
			dst.Pix[do+3] = uint8(sa / cnt)
		}
	}
	return dst
}

func compareNRGBA(a, b *image.NRGBA) (ssim, psnr, meanL1 float64) {
	w, h := a.Bounds().Dx(), a.Bounds().Dy()
	var mseSum, l1Sum float64
	n := w * h
	for y := range h {
		ra := y * a.Stride
		rb := y * b.Stride
		for x := range w {
			oa := ra + x*4
			ob := rb + x*4
			dr := float64(a.Pix[oa]) - float64(b.Pix[ob])
			dg := float64(a.Pix[oa+1]) - float64(b.Pix[ob+1])
			db := float64(a.Pix[oa+2]) - float64(b.Pix[ob+2])
			mseSum += (dr*dr + dg*dg + db*db) / 3.0
			l1Sum += (math.Abs(dr) + math.Abs(dg) + math.Abs(db)) / 3.0
		}
	}
	mse := mseSum / float64(max(1, n))
	if mse < 1e-9 {
		psnr = 99.0
	} else {
		psnr = 10.0 * math.Log10((255.0*255.0)/mse)
	}
	meanL1 = l1Sum / float64(max(1, n))

	const block = 8
	const c1 = (0.01 * 255) * (0.01 * 255)
	const c2 = (0.03 * 255) * (0.03 * 255)
	var sSum float64
	var blocks int
	for by := 0; by+block <= h; by += block {
		for bx := 0; bx+block <= w; bx += block {
			var ma, mb float64
			for dy := range block {
				ra := (by+dy)*a.Stride + bx*4
				rb := (by+dy)*b.Stride + bx*4
				for dx := range block {
					oa := ra + dx*4
					ob := rb + dx*4
					ma += 0.2126*float64(a.Pix[oa]) + 0.7152*float64(a.Pix[oa+1]) + 0.0722*float64(a.Pix[oa+2])
					mb += 0.2126*float64(b.Pix[ob]) + 0.7152*float64(b.Pix[ob+1]) + 0.0722*float64(b.Pix[ob+2])
				}
			}
			inv := 1.0 / float64(block*block)
			ma *= inv
			mb *= inv
			var va, vb, cov float64
			for dy := range block {
				ra := (by+dy)*a.Stride + bx*4
				rb := (by+dy)*b.Stride + bx*4
				for dx := range block {
					oa := ra + dx*4
					ob := rb + dx*4
					la := 0.2126*float64(a.Pix[oa]) + 0.7152*float64(a.Pix[oa+1]) + 0.0722*float64(a.Pix[oa+2]) - ma
					lb := 0.2126*float64(b.Pix[ob]) + 0.7152*float64(b.Pix[ob+1]) + 0.0722*float64(b.Pix[ob+2]) - mb
					va += la * la
					vb += lb * lb
					cov += la * lb
				}
			}
			va *= inv
			vb *= inv
			cov *= inv
			num := (2*ma*mb + c1) * (2*cov + c2)
			den := (ma*ma + mb*mb + c1) * (va + vb + c2)
			sSum += num / den
			blocks++
		}
	}
	ssim = sSum / float64(max(1, blocks))
	return ssim, psnr, meanL1
}

func writeContactSheets(t *testing.T, basePrefix string, rows []auditFrameResult, maxPerSheet int) {
	t.Helper()
	if len(rows) == 0 {
		return
	}
	const (
		thumbW = 480
		thumbH = 270
		pad    = 6
	)
	for start := 0; start < len(rows); start += maxPerSheet {
		end := min(len(rows), start+maxPerSheet)
		chunk := rows[start:end]
		sheetW := thumbW*3 + pad*4
		sheetH := len(chunk)*(thumbH+pad) + pad
		sheet := image.NewNRGBA(image.Rect(0, 0, sheetW, sheetH))
		for i := 0; i < len(sheet.Pix); i += 4 {
			sheet.Pix[i], sheet.Pix[i+1], sheet.Pix[i+2], sheet.Pix[i+3] = 20, 20, 24, 255
		}
		for rowIdx, r := range chunk {
			refThumb := downsampleBoxNRGBA(r.RefImg, thumbW, thumbH)
			gotThumb := downsampleBoxNRGBA(r.GotImg, thumbW, thumbH)
			diffThumb := makeDiffThumb(refThumb, gotThumb)
			yOff := pad + rowIdx*(thumbH+pad)
			blitNRGBA(sheet, refThumb, pad, yOff)
			blitNRGBA(sheet, gotThumb, pad*2+thumbW, yOff)
			blitNRGBA(sheet, diffThumb, pad*3+thumbW*2, yOff)
		}
		path := basePrefix + ".png"
		if len(rows) > maxPerSheet {
			path = fmt.Sprintf("%s_part%d.png", basePrefix, start/maxPerSheet+1)
		}
		f, err := os.Create(path)
		if err != nil {
			t.Fatalf("create %s: %v", path, err)
		}
		enc := png.Encoder{CompressionLevel: png.BestSpeed}
		if err := enc.Encode(f, sheet); err != nil {
			_ = f.Close()
			t.Fatalf("encode %s: %v", path, err)
		}
		_ = f.Close()
	}
}

func makeDiffThumb(a, b *image.NRGBA) *image.NRGBA {
	w, h := a.Bounds().Dx(), a.Bounds().Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			oa := y*a.Stride + x*4
			ob := y*b.Stride + x*4
			dr := absInt(int(a.Pix[oa])-int(b.Pix[ob])) * 4
			dg := absInt(int(a.Pix[oa+1])-int(b.Pix[ob+1])) * 4
			db := absInt(int(a.Pix[oa+2])-int(b.Pix[ob+2])) * 4
			out.SetNRGBA(x, y, color.NRGBA{
				R: uint8(min(255, dr)),
				G: uint8(min(255, dg)),
				B: uint8(min(255, db)),
				A: 255,
			})
		}
	}
	return out
}

func blitNRGBA(dst, src *image.NRGBA, dx, dy int) {
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	for y := range h {
		copy(dst.Pix[(dy+y)*dst.Stride+dx*4:(dy+y)*dst.Stride+(dx+w)*4], src.Pix[y*src.Stride:y*src.Stride+w*4])
	}
}

func rgbaToNRGBA(src *image.RGBA) *image.NRGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		sr := y * src.Stride
		dr := y * out.Stride
		for x := range w {
			so := sr + x*4
			do := dr + x*4
			a := src.Pix[so+3]
			if a == 255 || a == 0 {
				out.Pix[do] = src.Pix[so]
				out.Pix[do+1] = src.Pix[so+1]
				out.Pix[do+2] = src.Pix[so+2]
				out.Pix[do+3] = a
			} else {
				out.Pix[do] = uint8(min(255, int(src.Pix[so])*255/int(a)))
				out.Pix[do+1] = uint8(min(255, int(src.Pix[so+1])*255/int(a)))
				out.Pix[do+2] = uint8(min(255, int(src.Pix[so+2])*255/int(a)))
				out.Pix[do+3] = a
			}
		}
	}
	return out
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
