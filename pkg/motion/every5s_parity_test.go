package motion_test

import (
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/pkg/motion"
)

const (
	defaultParityOutDir = "/tmp/vv-parity-5s"
)

func defaultMotionTSXRoot() string {
	if env := strings.TrimSpace(os.Getenv("VIBEVALLEY_MOTION_DIRS")); env != "" {
		return filepath.SplitList(env)[0]
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Movies", "VibeValley")
}

// TestEvery5sFilmParity renders every 5-second frame of selected TSX motion projects,
// optionally comparing against external reference PNGs in VIBEVALLEY_PARITY_REF_DIR
// (layout: <refDir>/<name>/f<05d>.png) with zero binary .film engine dependency.
func TestEvery5sFilmParity(t *testing.T) {
	spec := strings.TrimSpace(os.Getenv("VIBEVALLEY_PARITY_PROJECTS"))
	if spec == "" {
		t.Skip("set VIBEVALLEY_PARITY_PROJECTS=<comma-separated names or ALL> to run every-5s parity")
	}
	outDir := strings.TrimSpace(os.Getenv("VIBEVALLEY_PARITY_OUT"))
	if outDir == "" {
		outDir = defaultParityOutDir
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", outDir, err)
	}
	refDir := strings.TrimSpace(os.Getenv("VIBEVALLEY_PARITY_REF_DIR"))
	var minSSIMGate float64
	if raw := strings.TrimSpace(os.Getenv("VIBEVALLEY_PARITY_MIN_SSIM")); raw != "" {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			t.Fatalf("parse VIBEVALLEY_PARITY_MIN_SSIM=%q: %v", raw, err)
		}
		minSSIMGate = v
	}

	projects, err := resolveParityProjects(spec)
	if err != nil {
		t.Fatalf("resolve projects: %v", err)
	}
	for _, name := range projects {
		t.Run(name, func(t *testing.T) {
			runEvery5sProjectParity(t, name, refDir, outDir, minSSIMGate)
		})
	}
}

func resolveParityProjects(spec string) ([]string, error) {
	if strings.EqualFold(spec, "ALL") {
		root := defaultMotionTSXRoot()
		entries, err := os.ReadDir(root)
		if err != nil {
			return nil, err
		}
		var names []string
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			dir := filepath.Join(root, e.Name())
			if motion.FindEntryFile(dir) != "" {
				names = append(names, strings.TrimSuffix(e.Name(), "-tsx"))
			}
		}
		slices.Sort(names)
		return names, nil
	}
	var out []string
	for raw := range strings.SplitSeq(spec, ",") {
		name := strings.TrimSuffix(strings.TrimSpace(raw), "-tsx")
		if name != "" {
			out = append(out, name)
		}
	}
	return out, nil
}

func parityPreviewSize(stageW, stageH int) (int, int) {
	if stageW <= 0 || stageH <= 0 {
		return 960, 540
	}
	const longEdge = 960.0
	if stageW >= stageH {
		return int(longEdge), max(2, int(math.Round(longEdge*float64(stageH)/float64(stageW))))
	}
	return max(2, int(math.Round(longEdge*float64(stageW)/float64(stageH)))), int(longEdge)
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

func runEvery5sProjectParity(t *testing.T, name, refDir, outDir string, minSSIMGate float64) {
	t.Helper()
	root := defaultMotionTSXRoot()
	tsxDir := filepath.Join(root, name)
	if motion.FindEntryFile(tsxDir) == "" {
		tsxDir = filepath.Join(root, name+"-tsx")
	}
	proj, err := motion.OpenProject(tsxDir)
	if err != nil {
		t.Fatalf("OpenProject(%s): %v", tsxDir, err)
	}
	defer proj.Close()

	fps := proj.Stage.FPS
	if fps <= 0 {
		fps = 30
	}
	prevW, prevH := parityPreviewSize(proj.Stage.Width, proj.Stage.Height)
	sampleTs := paritySampleTimestamps(proj.Stage.Duration)

	var ssimSum float64
	var compared int
	for _, ts := range sampleTs {
		rf := int(math.Round(ts * fps))
		gotRaw, err := proj.RenderStill(float64(rf)/fps, prevW, prevH)
		if err != nil {
			t.Fatalf("RenderStill(%s t=%.2fs): %v", name, ts, err)
		}
		gotImg := rgbaToNRGBA(gotRaw)
		if refDir != "" {
			refPath := filepath.Join(refDir, name, fmt.Sprintf("f%05d.png", rf))
			if refRaw, err := loadPNGNRGBA(refPath); err == nil {
				refImg := downsampleBoxNRGBA(refRaw, prevW, prevH)
				ssim, psnr, l1 := compareNRGBA(refImg, gotImg)
				ssimSum += ssim
				compared++
				t.Logf("  t=%6.2fs (f%05d): SSIM=%.4f  PSNR=%5.2f dB  L1=%5.1f", ts, rf, ssim, psnr, l1)
			}
		}
		if rf == 0 {
			outPath := filepath.Join(outDir, name+"-t0.png")
			if f, err := os.Create(outPath); err == nil {
				_ = png.Encode(f, gotImg)
				_ = f.Close()
			}
		}
	}
	if compared > 0 && minSSIMGate > 0 {
		mean := ssimSum / float64(compared)
		if mean < minSSIMGate {
			t.Errorf("%s meanSSIM %.4f < %.4f", name, mean, minSSIMGate)
		}
	}
}
