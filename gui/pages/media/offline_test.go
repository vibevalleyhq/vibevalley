package media

import (
	"strings"
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func TestEmptyMediaConnectionChanges(t *testing.T) {
	b := bridge.NewBridge(nil)
	defer b.Close()
	b.SetStatus(bridge.ConnReady, "")
	sh := shell.NewShell(b, platform.NewHost(), false)
	defer sh.Close()
	pg := New()
	sh.ReactiveMainView = true
	sh.RenderMainView = pg.Render
	sh.Navigate("/media")
	tt := myui.NewTester(sh.View, 1100, 720)
	defer tt.Close()
	tt.Frame()
	check := func(offline bool) {
		t.Helper()
		if tt.HasText(locales.ContentMediaOffline()) != offline || tt.HasText(locales.ContentMediaEmpty()) == offline || tt.HasText(locales.MediaCreateMedia()) == offline {
			t.Fatalf("wrong empty media state offline=%t: %v", offline, tt.Texts())
		}
		for _, id := range []string{"media-inspector", "media-mode-list", "media-filter-image", "media-create-studio", locales.MediaVerifyMoss(), locales.ContentClear()} {
			if _, ok := tt.Find(id); ok {
				t.Fatalf("empty media showed %q", id)
			}
		}
	}
	check(false)
	sh.ConnSig.Set(bridge.ConnReconnecting)
	tt.Frame()
	check(true)
	b.SetStatus(bridge.ConnFailed, "offline")
	sh.MarkDirty()
	tt.Frame()
	check(true)
	b.SetStatus(bridge.ConnReady, "")
	sh.MarkDirty()
	tt.Frame()
	check(false)
	if err := tt.Click(locales.MediaCreateMedia()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if _, ok := tt.Find("media-create-studio"); !ok {
		t.Fatal("create action did not recover")
	}
	if len(tt.Untracked()) > 0 || len(tt.StaticEffects()) > 0 {
		t.Fatalf("untracked %v static %v", tt.Untracked(), tt.StaticEffects())
	}
}

func TestCachedMediaConnectionChanges(t *testing.T) {
	b := bridge.NewBridge(nil)
	defer b.Close()
	b.SetStatus(bridge.ConnReady, "")
	jobs := []protocol.MediaJob{protocol.NewMediaJobImage(protocol.MediaImageJob{
		Kind: protocol.MediaImageJobKindImage, Id: "image", Prompt: "Landscape", Attachment: &protocol.Attachment{Id: "image-file", Name: "landscape.png"}, Phase: protocol.MediaPhaseReady,
	})}
	b.ApplyBundle(protocol.SliceMaskOps, protocol.SliceBundle{Ops: protocol.OpsSlice{Seq: 1, Media: &jobs}})
	sh := shell.NewShell(b, platform.NewHost(), false)
	defer sh.Close()
	pg := New()
	tt := myui.NewTester(func() { pg.Render(sh) }, 1100, 720)
	defer tt.Close()
	tt.Frame()
	sh.ConnSig.Set(bridge.ConnReconnecting)
	tt.Frame()
	if !tt.HasText(locales.ContentMediaOffline()) || !tt.HasText("Landscape") || tt.HasText(locales.MediaLocalFile()) || tt.HasText(locales.MediaRemoveTitle()) {
		t.Fatalf("cached media should be read-only: %v", tt.Texts())
	}
	pg.Search.Set("no-match")
	tt.Frame()
	if _, ok := tt.Find("media-inspector"); ok || strings.Count(strings.Join(tt.Texts(), "\n"), locales.ContentMediaOffline()) != 1 {
		t.Fatalf("unexpected filtered offline state: %v", tt.Texts())
	}
	sh.ConnSig.Set(bridge.ConnReady)
	tt.Frame()
	if !tt.HasText(locales.MediaNoMediaJobsMatch()) || tt.HasText(locales.ContentMediaOffline()) {
		t.Fatalf("lost filter on reconnect: %v", tt.Texts())
	}
	if err := tt.Click(locales.ContentClear()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("Landscape") || !tt.HasText(locales.MediaLocalFile()) {
		t.Fatal("actions did not recover")
	}
}
