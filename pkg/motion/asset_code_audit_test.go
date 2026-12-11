package motion_test

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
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

	const (
		tsxDir    = "/Users/lucasay/Workspace/Projects/project-hai-ai-studio/dolly/motion-tsx/P932-asset-code-tsx"
		goldenDir = "/Users/lucasay/Workspace/Projects/project-hai-ai-studio/dolly/out/q/P932-asset-code/frames"
		distFilm  = "/Users/lucasay/Workspace/Projects/project-hai-ai-studio/dolly/dist/P932-asset-code.film"
		outDir    = "/Users/lucasay/.gemini/antigravity-cli/brain/a131a1d0-fbd0-40ee-96f5-137466f3c556/scratch/asset-code-audit"
		auditW    = 960
		auditH    = 540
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
	t.Logf("Suite A mean SSIM = %.4f (%d frames)", sumA/float64(len(suiteA)), len(suiteA))

	// ---- Suite B: 95+ Dense Scene-Aligned Frames Across All 13 Scenes ----
	bundle, err := loadFilmRefBundle(distFilm)
	if err != nil {
		t.Fatalf("loadFilmRefBundle(%s): %v", distFilm, err)
	}
	defer bundle.Close()

	type sceneSamplePlan struct {
		sceneIdx int
		localTs  []float64
	}
	plans := []sceneSamplePlan{
		{0, []float64{1.0, 5.0, 9.0, 13.5, 16.5, 19.5, 21.0, 25.5}},
		{1, []float64{1.0, 3.8, 7.5, 11.2, 15.0, 19.2, 22.0, 24.5}},
		{2, []float64{1.5, 3.6, 7.0, 10.0, 15.5, 21.0, 27.0}},
		{3, []float64{1.5, 5.0, 8.2, 10.5, 15.0, 20.0, 24.0}},
		{4, []float64{1.2, 4.0, 6.8, 9.2, 10.8}},
		{5, []float64{1.0, 6.0, 12.0, 20.5, 28.0, 35.0, 45.0, 57.0, 61.5, 66.5, 74.0, 83.0, 91.0, 98.0}},
		{6, []float64{1.5, 5.5, 10.0, 14.5, 18.5, 22.0, 24.0}},
		{7, []float64{1.5, 5.5, 10.5, 15.5, 20.5, 25.0, 27.8}},
		{8, []float64{1.5, 5.0, 9.5, 14.0, 18.0, 20.8}},
		{9, []float64{1.5, 6.5, 14.0, 24.0, 33.0, 42.0, 50.0, 58.0}},
		{10, []float64{2.0, 12.0, 25.0, 42.0, 60.0, 78.0, 96.0, 115.0, 132.0, 148.0}},
		{11, []float64{1.5, 6.0, 11.5, 17.5, 23.0, 26.5}},
		{12, []float64{0.8, 2.5, 5.0, 8.0, 10.2}},
	}

	// Build flat ascending-frame request list so the dolly bundle renders sequentially.
	type sampleReq struct {
		sceneIdx int
		scene    string
		localT   float64
		tsxT     float64
		refFrame int
	}
	st, _, err := bundle.EnsureGPU()
	if err != nil {
		t.Fatalf("bundle.EnsureGPU: %v", err)
	}
	var reqs []sampleReq
	totalFrames := int(st.TotalFrames)
	for _, pl := range plans {
		if pl.sceneIdx >= len(proj.Scenes) || pl.sceneIdx >= len(bundle.IR.Clips) {
			continue
		}
		sc := proj.Scenes[pl.sceneIdx]
		distStart := bundle.IR.Clips[pl.sceneIdx].Start
		for _, lt := range pl.localTs {
			if lt > sc.Duration-0.05 {
				lt = math.Max(0.1, sc.Duration-0.1)
			}
			rf := int(math.Round((distStart + lt) * 30.0))
			if rf < 0 {
				rf = 0
			}
			if rf >= totalFrames {
				rf = totalFrames - 1
			}
			reqs = append(reqs, sampleReq{
				sceneIdx: pl.sceneIdx,
				scene:    sc.Name,
				localT:   lt,
				tsxT:     sc.Start + lt,
				refFrame: rf,
			})
		}
	}
	sort.Slice(reqs, func(i, j int) bool { return reqs[i].refFrame < reqs[j].refFrame })

	perScene := make(map[int][]auditFrameResult)
	for _, req := range reqs {
		ref4K, err := renderFilmRefFrameNRGBA(bundle, req.refFrame)
		if err != nil {
			t.Fatalf("RenderBundleFrameNRGBA(scene=%s frame=%d): %v", req.scene, req.refFrame, err)
		}
		refImg := downsampleBoxNRGBA(ref4K, auditW, auditH)
		gotRaw, err := proj.RenderStill(req.tsxT, auditW, auditH)
		if err != nil {
			t.Fatalf("RenderStill(scene=%s t=%.2f): %v", req.scene, req.tsxT, err)
		}
		gotImg := rgbaToNRGBA(gotRaw)
		ssim, psnr, l1 := compareNRGBA(refImg, gotImg)
		perScene[req.sceneIdx] = append(perScene[req.sceneIdx], auditFrameResult{
			Label:   fmt.Sprintf("%s +%.1fs (f%05d)", req.scene, req.localT, req.refFrame),
			Scene:   req.scene,
			LocalT:  req.localT,
			GlobalT: req.tsxT,
			SSIM:    ssim,
			PSNR:    psnr,
			MeanL1:  l1,
			RefImg:  refImg,
			GotImg:  gotImg,
		})
	}

	t.Log("=== Suite B: Dense Multi-Scene Summary (All 13 Scenes) ===")
	var allB []auditFrameResult
	for idx := range proj.Scenes {
		list := perScene[idx]
		if len(list) == 0 {
			continue
		}
		sort.Slice(list, func(i, j int) bool { return list[i].LocalT < list[j].LocalT })
		safeName := strings.ReplaceAll(proj.Scenes[idx].Name, "/", "_")
		writeContactSheets(t, filepath.Join(outDir, fmt.Sprintf("scene_%02d_%s", idx, safeName)), list, 8)

		var sSum, l1Sum float64
		minS := 1.0
		worstLabel := ""
		for _, r := range list {
			sSum += r.SSIM
			l1Sum += r.MeanL1
			if r.SSIM < minS {
				minS = r.SSIM
				worstLabel = r.Label
			}
			allB = append(allB, r)
		}
		t.Logf("  [%02d] %-20s n=%2d  meanSSIM=%.4f  minSSIM=%.4f  meanL1=%5.1f  worst=%s",
			idx, proj.Scenes[idx].Name, len(list), sSum/float64(len(list)), minS, l1Sum/float64(len(list)), worstLabel)
	}

	var totalB float64
	for _, r := range allB {
		totalB += r.SSIM
	}
	t.Logf("TOTAL AUDITED: %d frames (Suite A: %d, Suite B: %d) | Suite B mean SSIM = %.4f | sheets in %s",
		len(suiteA)+len(allB), len(suiteA), len(allB), totalB/float64(max(1, len(allB))), outDir)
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

func TestAuditP067WorkbenchAndM03(t *testing.T) {
	if os.Getenv("VIBEVALLEY_AUDIT_P067") == "" {
		t.Skip("set VIBEVALLEY_AUDIT_P067=1 to run P067 visual audit")
	}
	const (
		tsxDir   = "/Users/lucasay/Workspace/Projects/project-hai-ai-studio/dolly/motion-tsx/P067-vibevalley-workbench-tsx"
		distFilm = "/Users/lucasay/Workspace/Projects/project-hai-ai-studio/dolly/dist/P067-vibevalley-workbench.film"
		m03Dir   = "/Users/lucasay/Workspace/Projects/project-hai-ai-studio/dolly/motion-tsx/M03-files-organize-tsx"
		outDir   = "/Users/lucasay/.gemini/antigravity-cli/brain/a131a1d0-fbd0-40ee-96f5-137466f3c556/scratch/p067-audit"
	)
	_ = os.MkdirAll(outDir, 0o755)

	proj, err := motion.OpenProject(tsxDir)
	if err != nil {
		t.Fatalf("OpenProject(%s): %v", tsxDir, err)
	}
	defer proj.Close()

	bundle, err := loadFilmRefBundle(distFilm)
	if err != nil {
		t.Fatalf("loadFilmRefBundle(%s): %v", distFilm, err)
	}
	defer bundle.Close()
	st, _, err := bundle.EnsureGPU()
	if err != nil {
		t.Fatalf("EnsureGPU: %v", err)
	}
	fps := bundle.IR.Stage.FPS
	if fps <= 0 {
		fps = 60
	}

	sampleTs := []float64{0.3, 4.1, 7.2, 10.6, 12.4, 14.5}
	var rows []auditFrameResult
	var sumSSIM float64
	for _, ts := range sampleTs {
		rf := min(int(st.TotalFrames)-1, max(0, int(math.Round(ts*fps))))
		ref4K, err := renderFilmRefFrameNRGBA(bundle, rf)
		if err != nil {
			t.Fatalf("RenderBundleFrameNRGBA(%d): %v", rf, err)
		}
		refImg := downsampleBoxNRGBA(ref4K, 960, 540)
		gotRaw, err := proj.RenderStill(ts, 960, 540)
		if err != nil {
			t.Fatalf("RenderStill(%.2f): %v", ts, err)
		}
		gotImg := rgbaToNRGBA(gotRaw)
		ssim, psnr, l1 := compareNRGBA(refImg, gotImg)
		sumSSIM += ssim
		t.Logf("  P067 t=%5.2fs (f%04d): SSIM=%.4f  PSNR=%5.2f dB  L1=%4.1f", ts, rf, ssim, psnr, l1)
		rows = append(rows, auditFrameResult{
			Label: fmt.Sprintf("t=%.2fs", ts), Scene: "P067", GlobalT: ts,
			SSIM: ssim, PSNR: psnr, MeanL1: l1, RefImg: refImg, GotImg: gotImg,
		})
	}
	t.Logf("P067 mean SSIM = %.4f (%d frames)", sumSSIM/float64(len(rows)), len(rows))
	writeContactSheets(t, filepath.Join(outDir, "p067_sheet"), rows, 8)

	if m03, err := motion.OpenProject(m03Dir); err == nil {
		defer m03.Close()
		if raw, rErr := m03.RenderStill(2.4, 960, 540); rErr == nil {
			f, _ := os.Create(filepath.Join(outDir, "m03_fixed.png"))
			if f != nil {
				_ = png.Encode(f, raw)
				_ = f.Close()
			}
		}
	}
}
