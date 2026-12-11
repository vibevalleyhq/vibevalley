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
	"strconv"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/pkg/motion"
)

const (
	defaultDollyMotionTSXRoot = "/Users/lucasay/Workspace/Projects/project-hai-ai-studio/dolly/motion-tsx"
	defaultDollyDistRoot      = "/Users/lucasay/Workspace/Projects/project-hai-ai-studio/dolly/dist"
	defaultParityOutDir       = "/tmp/vv-parity-5s"
)

func TestEvery5sFilmParity(t *testing.T) {
	spec := strings.TrimSpace(os.Getenv("VIBEVALLEY_PARITY_PROJECTS"))
	if spec == "" {
		t.Skip("set VIBEVALLEY_PARITY_PROJECTS=<comma-separated names or ALL> to run every-5s film parity")
	}
	outDir := strings.TrimSpace(os.Getenv("VIBEVALLEY_PARITY_OUT"))
	if outDir == "" {
		outDir = defaultParityOutDir
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", outDir, err)
	}

	projects, err := resolveParityProjects(spec)
	if err != nil {
		t.Fatalf("resolve projects: %v", err)
	}
	if len(projects) == 0 {
		t.Fatalf("no parity projects matched %q", spec)
	}

	minSSIMGate := 0.0
	if rawMin := strings.TrimSpace(os.Getenv("VIBEVALLEY_PARITY_MIN_SSIM")); rawMin != "" {
		if v, err := strconv.ParseFloat(rawMin, 64); err == nil && v > 0 {
			minSSIMGate = v
		}
	}

	for _, name := range projects {
		t.Run(name, func(t *testing.T) {
			runEvery5sProjectParity(t, name, outDir, minSSIMGate)
		})
	}
}

func resolveParityProjects(spec string) ([]string, error) {
	if strings.EqualFold(spec, "ALL") {
		entries, err := os.ReadDir(defaultDollyMotionTSXRoot)
		if err != nil {
			return nil, err
		}
		var names []string
		for _, e := range entries {
			if !e.IsDir() || !strings.HasSuffix(e.Name(), "-tsx") {
				continue
			}
			base := strings.TrimSuffix(e.Name(), "-tsx")
			filmPath := filepath.Join(defaultDollyDistRoot, base+".film")
			if st, err := os.Stat(filmPath); err == nil && st.IsDir() {
				names = append(names, base)
			}
		}
		sort.Strings(names)
		return names, nil
	}
	var out []string
	for _, raw := range strings.Split(spec, ",") {
		name := strings.TrimSpace(raw)
		name = strings.TrimSuffix(name, "-tsx")
		name = strings.TrimSuffix(name, ".film")
		if name != "" {
			out = append(out, name)
		}
	}
	return out, nil
}

func parityPreviewSize(filmW, filmH int) (int, int) {
	if filmW <= 0 || filmH <= 0 {
		return 960, 540
	}
	const longEdge = 960.0
	if filmW >= filmH {
		h := max(2, int(math.Round(longEdge*float64(filmH)/float64(filmW))))
		return int(longEdge), h
	}
	w := max(2, int(math.Round(longEdge*float64(filmW)/float64(filmH))))
	return w, int(longEdge)
}

func paritySampleTimestamps(duration float64) []float64 {
	if duration <= 0 {
		return []float64{0}
	}
	var ts []float64
	for t := 0.0; t <= duration-0.05; t += 5.0 {
		ts = append(ts, t)
	}
	if len(ts) == 0 {
		ts = append(ts, 0)
	}
	if duration < 5.0 {
		mid := math.Round(duration*0.5*100) / 100
		if mid > 0.01 && mid <= duration-0.02 {
			ts = append(ts, mid)
		}
	}
	return ts
}

func runEvery5sProjectParity(t *testing.T, name, outDir string, minSSIMGate float64) {
	t.Helper()
	tsxDir := filepath.Join(defaultDollyMotionTSXRoot, name+"-tsx")
	filmDir := filepath.Join(defaultDollyDistRoot, name+".film")

	proj, err := motion.OpenProject(tsxDir)
	if err != nil {
		t.Fatalf("OpenProject(%s): %v", tsxDir, err)
	}
	defer proj.Close()

	bundle, err := loadFilmRefBundle(filmDir)
	if err != nil {
		t.Fatalf("loadFilmRefBundle(%s): %v", filmDir, err)
	}
	defer bundle.Close()

	st, _, err := bundle.EnsureGPU()
	if err != nil {
		t.Fatalf("bundle.EnsureGPU(%s): %v", filmDir, err)
	}

	fps := bundle.IR.Stage.FPS
	if fps <= 0 {
		fps = 30
	}
	filmDur := bundle.IR.Stage.Duration
	if filmDur <= 0 && st.TotalFrames > 0 {
		filmDur = float64(st.TotalFrames) / fps
	}
	dur := filmDur
	if proj.Stage.Duration > 0 && (dur <= 0 || proj.Stage.Duration < dur) {
		dur = proj.Stage.Duration
	}

	prevW, prevH := parityPreviewSize(bundle.IR.Stage.Width, bundle.IR.Stage.Height)
	sampleTs := paritySampleTimestamps(dur)

	t.Logf("=== %s: film=%dx%d@%.0ffps dur=%.2fs | tsx=%dx%d dur=%.2fs | preview=%dx%d | %d samples ===",
		name, bundle.IR.Stage.Width, bundle.IR.Stage.Height, fps, filmDur,
		proj.Stage.Width, proj.Stage.Height, proj.Stage.Duration, prevW, prevH, len(sampleTs))

	rows := make([]auditFrameResult, 0, len(sampleTs))
	var ssimSum, psnrSum, l1Sum float64
	minSSIM := 1.0
	worstT := 0.0

	sparseRecorded := len(st.RecordedFrames) > 0 && len(st.RecordedFrames) < st.TotalFrames
	for _, ts := range sampleTs {
		rf := int(math.Round(ts * fps))
		if rf < 0 {
			rf = 0
		}
		if int(st.TotalFrames) > 0 && rf >= int(st.TotalFrames) {
			rf = int(st.TotalFrames) - 1
		}
		actualRF := rf
		if sparseRecorded {
			pos := sort.SearchInts(st.RecordedFrames, rf)
			if pos < len(st.RecordedFrames) && st.RecordedFrames[pos] == rf {
				actualRF = rf
			} else if pos > 0 {
				actualRF = st.RecordedFrames[pos-1]
			} else {
				actualRF = st.RecordedFrames[0]
			}
		}
		refRaw, err := renderFilmRefFrameNRGBA(bundle, actualRF)
		if err != nil {
			t.Fatalf("renderFilmRefFrameNRGBA(%s f=%d t=%.2fs): %v", name, actualRF, ts, err)
		}
		refImg := downsampleBoxNRGBA(refRaw, prevW, prevH)

		evalT := float64(actualRF) / fps
		gotRaw, err := proj.RenderStill(evalT, prevW, prevH)
		if err != nil {
			t.Fatalf("RenderStill(%s t=%.2fs): %v", name, ts, err)
		}
		gotImg := rgbaToNRGBA(gotRaw)
		ssim, psnr, l1 := compareNRGBA(refImg, gotImg)

		ssimSum += ssim
		psnrSum += psnr
		l1Sum += l1
		if ssim < minSSIM {
			minSSIM = ssim
			worstT = ts
		}
		t.Logf("  t=%6.2fs (f%05d): SSIM=%.4f  PSNR=%5.2f dB  L1=%5.1f", ts, rf, ssim, psnr, l1)
		rows = append(rows, auditFrameResult{
			Label:   fmt.Sprintf("T=%6.2FS  SSIM=%.4F  PSNR=%4.1FDB  L1=%4.1F", ts, ssim, psnr, l1),
			Scene:   name,
			GlobalT: ts,
			SSIM:    ssim,
			PSNR:    psnr,
			MeanL1:  l1,
			RefImg:  refImg,
			GotImg:  gotImg,
		})
	}

	sheetPath := filepath.Join(outDir, name+".png")
	writeLabeledParitySheet(t, sheetPath, rows, prevW, prevH)
	n := float64(max(1, len(rows)))
	meanSSIM := ssimSum / n
	status := "OK"
	if minSSIMGate > 0 {
		if meanSSIM >= minSSIMGate {
			status = "PASS"
		} else {
			status = "FAIL"
		}
	}
	t.Logf("SUMMARY %s [%s]: n=%d  meanSSIM=%.4f  minSSIM=%.4f (t=%.2fs)  meanPSNR=%.2f dB  meanL1=%.1f  sheet=%s",
		name, status, len(rows), meanSSIM, minSSIM, worstT, psnrSum/n, l1Sum/n, sheetPath)
	if minSSIMGate > 0 && meanSSIM < minSSIMGate {
		t.Errorf("%s meanSSIM=%.4f < minSSIM=%.4f (worst t=%.2fs SSIM=%.4f)", name, meanSSIM, minSSIMGate, worstT, minSSIM)
	}
}

func writeLabeledParitySheet(t *testing.T, path string, rows []auditFrameResult, prevW, prevH int) {
	t.Helper()
	if len(rows) == 0 {
		return
	}
	thumbW := prevW / 2
	thumbH := prevH / 2
	if thumbW < 180 {
		thumbW = prevW
		thumbH = prevH
	}
	const (
		pad      = 6
		labelH   = 20
		headerBG = uint8(28)
	)
	sheetW := thumbW*3 + pad*4
	rowH := labelH + thumbH + pad
	sheetH := pad + len(rows)*rowH
	sheet := image.NewNRGBA(image.Rect(0, 0, sheetW, sheetH))
	for i := 0; i < len(sheet.Pix); i += 4 {
		sheet.Pix[i], sheet.Pix[i+1], sheet.Pix[i+2], sheet.Pix[i+3] = 18, 18, 22, 255
	}

	for idx, r := range rows {
		yTop := pad + idx*rowH
		// Label strip background
		for y := yTop; y < yTop+labelH && y < sheetH; y++ {
			for x := pad; x < sheetW-pad; x++ {
				o := y*sheet.Stride + x*4
				sheet.Pix[o], sheet.Pix[o+1], sheet.Pix[o+2], sheet.Pix[o+3] = headerBG, headerBG, headerBG+6, 255
			}
		}
		drawTinyText(sheet, pad+6, yTop+6, r.Label, color.NRGBA{R: 230, G: 235, B: 245, A: 255})
		drawTinyText(sheet, pad*2+thumbW+6, yTop+6, "DIRECT-TSX", color.NRGBA{R: 150, G: 210, B: 255, A: 255})
		drawTinyText(sheet, pad*3+thumbW*2+6, yTop+6, "4X DIFF", color.NRGBA{R: 255, G: 180, B: 140, A: 255})

		refThumb := downsampleBoxNRGBA(r.RefImg, thumbW, thumbH)
		gotThumb := downsampleBoxNRGBA(r.GotImg, thumbW, thumbH)
		diffThumb := makeDiffThumb(refThumb, gotThumb)
		yImg := yTop + labelH
		blitNRGBA(sheet, refThumb, pad, yImg)
		blitNRGBA(sheet, gotThumb, pad*2+thumbW, yImg)
		blitNRGBA(sheet, diffThumb, pad*3+thumbW*2, yImg)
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
	if err := f.Close(); err != nil {
		t.Fatalf("close %s: %v", path, err)
	}
}

// 5x7 minimal bitmap font for contact-sheet labels.
var tinyGlyphs = map[rune][7]uint8{
	'0': {0x0E, 0x11, 0x13, 0x15, 0x19, 0x11, 0x0E},
	'1': {0x04, 0x0C, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'2': {0x0E, 0x11, 0x01, 0x02, 0x04, 0x08, 0x1F},
	'3': {0x1F, 0x02, 0x04, 0x02, 0x01, 0x11, 0x0E},
	'4': {0x02, 0x06, 0x0A, 0x12, 0x1F, 0x02, 0x02},
	'5': {0x1F, 0x10, 0x1E, 0x01, 0x01, 0x11, 0x0E},
	'6': {0x06, 0x08, 0x10, 0x1E, 0x11, 0x11, 0x0E},
	'7': {0x1F, 0x01, 0x02, 0x04, 0x08, 0x08, 0x08},
	'8': {0x0E, 0x11, 0x11, 0x0E, 0x11, 0x11, 0x0E},
	'9': {0x0E, 0x11, 0x11, 0x0F, 0x01, 0x02, 0x0C},
	'A': {0x0E, 0x11, 0x11, 0x1F, 0x11, 0x11, 0x11},
	'B': {0x1E, 0x11, 0x11, 0x1E, 0x11, 0x11, 0x1E},
	'C': {0x0E, 0x11, 0x10, 0x10, 0x10, 0x11, 0x0E},
	'D': {0x1C, 0x12, 0x11, 0x11, 0x11, 0x12, 0x1C},
	'E': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x1F},
	'F': {0x1F, 0x10, 0x10, 0x1E, 0x10, 0x10, 0x10},
	'I': {0x0E, 0x04, 0x04, 0x04, 0x04, 0x04, 0x0E},
	'L': {0x10, 0x10, 0x10, 0x10, 0x10, 0x10, 0x1F},
	'M': {0x11, 0x1B, 0x15, 0x15, 0x11, 0x11, 0x11},
	'N': {0x11, 0x11, 0x19, 0x15, 0x13, 0x11, 0x11},
	'P': {0x1E, 0x11, 0x11, 0x1E, 0x10, 0x10, 0x10},
	'R': {0x1E, 0x11, 0x11, 0x1E, 0x14, 0x12, 0x11},
	'S': {0x0F, 0x10, 0x10, 0x0E, 0x01, 0x01, 0x1E},
	'T': {0x1F, 0x04, 0x04, 0x04, 0x04, 0x04, 0x04},
	'X': {0x11, 0x11, 0x0A, 0x04, 0x0A, 0x11, 0x11},
	'.': {0x00, 0x00, 0x00, 0x00, 0x00, 0x0C, 0x0C},
	'=': {0x00, 0x00, 0x1F, 0x00, 0x1F, 0x00, 0x00},
	'-': {0x00, 0x00, 0x00, 0x1F, 0x00, 0x00, 0x00},
	' ': {0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00},
}

func drawTinyText(dst *image.NRGBA, x0, y0 int, text string, col color.NRGBA) {
	x := x0
	b := dst.Bounds()
	for _, r := range strings.ToUpper(text) {
		g, ok := tinyGlyphs[r]
		if !ok {
			x += 6
			continue
		}
		for row := range 7 {
			bits := g[row]
			py := y0 + row
			if py < b.Min.Y || py >= b.Max.Y {
				continue
			}
			for colIdx := range 5 {
				if (bits & (1 << (4 - colIdx))) != 0 {
					px := x + colIdx
					if px >= b.Min.X && px < b.Max.X {
						dst.SetNRGBA(px, py, col)
					}
				}
			}
		}
		x += 6
	}
}
