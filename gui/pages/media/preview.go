package media

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func (r jobViewRow) isLibraryFile() bool { return strings.HasPrefix(r.ID, "library:") }
func (r jobViewRow) metadata() string {
	a := r.Attachment
	if a == nil {
		return r.Model
	}
	size := design.FormatHumanBytes(a.Size)
	if a.Width != nil && a.Height != nil {
		return fmt.Sprintf("%d × %d · %s", *a.Width, *a.Height, size)
	}
	return a.Type + " · " + size
}
func (pg *Page) preview(s *shell.Shell, r jobViewRow, p design.Palette, w, h float32) bool {
	a := r.Attachment
	if a == nil || a.Id == "" || !strings.HasPrefix(a.Type, "image/") || s.Disconnected() {
		return false
	}
	if pg.previewPaths == nil {
		pg.previewPaths = make(map[string]*myui.Signal[string])
	}
	path := pg.previewPaths[a.Id]
	if path == nil {
		path = myui.NewSignal("")
		pg.previewPaths[a.Id] = path
		shell.CallRPCAsync(s, "media-preview-"+a.Id, 15*time.Second, protocol.NativeEndpointAttachmentFile, protocol.AttachmentFileInput{Id: a.Id}, func(file protocol.AttachmentFile, err error) {
			if err == nil && file.Path != "" {
				path.Set(file.Path)
			} else {
				delete(pg.previewPaths, a.Id)
			}
		})
	}
	myui.Box().Label("media-preview-"+a.Id).Style(style.Width(w), style.Height(h), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
		fallback := func() { design.Icon("image", 18, p.Muted) }
		myui.Dynamic(func() {
			if v := path.Get(); v != "" {
				rich.LocalThumbnail(v, w, h, fallback)
			} else {
				fallback()
			}
		})
	})
	return true
}
