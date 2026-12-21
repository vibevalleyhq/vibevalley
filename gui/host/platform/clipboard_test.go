package platform

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestClipboardPastedFilesCompanionTextAndTempStaging(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 88, G: 114, B: 85, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	pngBytes := buf.Bytes()

	t.Cleanup(func() { ClipboardWrite("") })

	if err := ClipboardWriteImage(pngBytes); err != nil {
		t.Fatalf("ClipboardWriteImage: %v", err)
	}

	// Browser / IM "Copy Image" with companion URL, data URI, or filename still resolves raw clipboard image.
	for _, companion := range []string{
		"https://cdn.example.com/shot.png",
		"data:image/png;base64,iVBORw0KGgo=",
		"screenshot.png",
	} {
		imgs := ClipboardReadPastedImages(companion)
		if len(imgs) != 1 || !bytes.Equal(imgs[0].Data, pngBytes) {
			t.Fatalf("expected companion text %q to resolve raw clipboard image, got %+v", companion, imgs)
		}
	}
	// Ordinary text or multi-line text is never hijacked as an image paste.
	for _, prose := range []string{"hello world", "https://cdn.example.com/a.png extra", "shot.png\nline2"} {
		if imgs := ClipboardReadPastedImages(prose); len(imgs) != 0 {
			t.Fatalf("expected prose %q not to resolve as image, got %+v", prose, imgs)
		}
	}

	// SaveClipboardTempImage writes pure-clipboard bytes to a local staging file.
	savedPath, err := SaveClipboardTempImage("shot.png", pngBytes)
	if err != nil {
		t.Fatalf("SaveClipboardTempImage: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(savedPath) })
	if got, err := os.ReadFile(savedPath); err != nil || !bytes.Equal(got, pngBytes) {
		t.Fatalf("expected saved temp clipboard image to match bytes, err=%v len=%d", err, len(got))
	}

	// Finder-copied video / folder paths resolve via ClipboardReadPastedFiles without duplicating bytes.
	tmpDir := t.TempDir()
	tmpVid := filepath.Join(tmpDir, "demo.mp4")
	if err := os.WriteFile(tmpVid, []byte("fake-mp4"), 0o600); err != nil {
		t.Fatalf("write temp video: %v", err)
	}
	SetHeadlessClipboardFiles([]string{tmpVid})
	if files := ClipboardReadPastedFiles("demo.mp4"); len(files) != 1 || files[0] != tmpVid {
		t.Fatalf("expected Finder-copied video path, got %+v", files)
	}
	if files := ClipboardReadPastedFiles("unrelated text"); len(files) != 0 {
		t.Fatalf("expected unrelated text not to resolve Finder files, got %+v", files)
	}
}
