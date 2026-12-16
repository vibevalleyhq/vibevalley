package motion

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestP064FidelityFontsItalicAudioAndPoster(t *testing.T) {
	requireMotionHardwareTest(t)
	registerMotionBuiltinFonts()
	home, _ := os.UserHomeDir()
	fontsDir := filepath.Join(home, "Movies", "VibeValley", "_fonts")
	if info, err := os.Stat(fontsDir); err == nil && info.IsDir() {
		if !isFontFamilyRegistered("Inter") {
			t.Fatalf("expected built-in Inter font registered from %s", fontsDir)
		}
		if !isFontFamilyRegistered("Comic Neue") {
			t.Fatalf("expected built-in Comic Neue font registered from %s", fontsDir)
		}
	}

	// Verify italic CSS font parsing and distinct italic glyph metrics/rendering.
	fam, sz, wt, italic := parseCSSFont(`italic 400 42px "Times New Roman"`)
	if fam != "Times New Roman" || sz != 42 || wt != 400 || !italic {
		t.Fatalf("unexpected parseCSSFont italic result: fam=%q sz=%v wt=%d italic=%v", fam, sz, wt, italic)
	}
	wUp, okUp := coreTextMeasure("and it looks so simple... ", `400 42px "Times New Roman"`, 0)
	wIt, okIt := coreTextMeasure("and it looks so simple... ", `italic 400 42px "Times New Roman"`, 0)
	if okUp && okIt && wUp == wIt {
		t.Fatalf("expected italic Times New Roman measure to differ from upright, both=%v", wUp)
	}

	p064Dir := filepath.Join(home, "Movies", "VibeValley", "P064-designing-a-composer")
	if FindEntryFile(p064Dir) == "" {
		t.Skip("P064-designing-a-composer not present in ~/Movies/VibeValley")
	}
	proj, err := OpenProject(p064Dir)
	if err != nil {
		t.Fatalf("OpenProject(P064): %v", err)
	}
	defer proj.Close()

	if len(proj.Audio) == 0 || proj.Audio[0].Src != "assets/master.wav" {
		t.Fatalf("expected P064 master.wav audio track, got %+v", proj.Audio)
	}
	if proj.PosterTime < 47.0 || proj.PosterTime > 48.0 {
		t.Fatalf("expected P064 PosterTime=47.4 from project.meta, got %v", proj.PosterTime)
	}

	outDir := "/tmp/vv-p064-verify"
	_ = os.MkdirAll(outDir, 0o755)
	for _, ts := range []float64{5.0, 35.0, 47.4, 145.0, 770.0} {
		img, rerr := proj.RenderStill(ts, 960, 540)
		if rerr != nil || img == nil {
			t.Fatalf("RenderStill(P064 t=%.1fs): %v", ts, rerr)
		}
		if f, cerr := os.Create(filepath.Join(outDir, fmt.Sprintf("p064_t%05.1f.png", ts))); cerr == nil {
			_ = png.Encode(f, img)
			_ = f.Close()
		}
	}
}
