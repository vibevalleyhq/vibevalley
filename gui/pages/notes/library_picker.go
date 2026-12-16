package notes

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (st *Page) renderLibraryPicker(p design.Palette, s *shell.Shell, id string, cover bool) {
	open := myui.NewSignal(false)
	trigger := design.ActionButton(locales.NotesChooseAsset(), design.ButtonSecondary, p).Label("notes-library-picker").OnClick(func() { open.Set(!open.Peek()) })
	design.Popover(trigger, open, design.PopoverOptions{Width: 312}, func() {
		items := myui.NewSignal[*[]protocol.LibraryItem](nil)
		failed := myui.NewSignal(false)
		shell.CallRPCAsync(s, "notes-library-assets", 10*time.Second, protocol.EndpointLibraryItemList, protocol.LibraryListRequest{}, func(files []protocol.LibraryItem, err error) {
			if err != nil {
				failed.Set(true)
				return
			}
			if files == nil {
				files = []protocol.LibraryItem{}
			}
			images := files[:0]
			for _, file := range files {
				if strings.HasPrefix(file.Attachment.Type, "image/") {
					images = append(images, file)
				}
			}
			items.Set(&images)
		})
		myui.Column().Style(style.MaxHeight(248), style.Overflow(style.Scroll), style.Gap(4)).Children(func() {
			myui.Dynamic(func() {
				var files []protocol.LibraryItem
				if list := items.Get(); list != nil {
					files = *list
				}
				switch {
				case failed.Get():
					design.Text(locales.NotesAssetFailed(), design.RoleMuted, p)
				case files == nil:
					design.Spinner(14, p.Muted)
				case len(files) == 0:
					design.Text(locales.NotesNoAssets(), design.RoleMuted, p)
				}
				for _, item := range files {
					a := item.Attachment
					design.ActionButton(a.Name, design.ButtonGhost, p).Label("notes-pick-asset-" + a.Id).OnClick(func() {
						open.Set(false)
						if id == st.SelectedNoteID.Peek() {
							st.importAttachmentRPC(s, id, a, cover, nil)
						}
					})
				}
			})
		})
	}, p)
}
func renderRevisionChanges(p design.Palette, current, target string) {
	if current == target {
		design.Text(locales.NotesNoDifference(), design.RoleMuted, p)
		return
	}
	design.Text(locales.NotesHistoryChange(), design.RoleCaption, p)
	for _, line := range widgets.CollapseDiffContext(widgets.ComputeLineDiff(current, target), 1) {
		color := p.Muted
		prefix := ""
		switch line.Kind {
		case widgets.DiffAdded:
			color = p.OkInk
			prefix = "+ "
		case widgets.DiffRemoved:
			color = p.Berry
			prefix = "- "
		}
		design.Text(prefix+line.Text, design.RoleBody, p, style.TextColor(color))
	}
}

// Note assets and native attachments share a SHA-256 digest. Only resolve referenced images.
func (st *Page) resolveNoteImages(s *shell.Shell, id string) {
	st.mu.Lock()
	wanted := make(map[string]bool)
	if strings.HasPrefix(st.CoverCustom, "asset/") {
		wanted[st.CoverCustom] = true
	}
	for _, b := range st.DocBlocks {
		if m := b.Kind.Media; m != nil && m.MediaKind == protocol.MediaKindImage && strings.HasPrefix(m.Src, "asset/") {
			wanted[m.Src] = true
		}
	}
	st.mu.Unlock()
	if len(wanted) == 0 {
		return
	}
	ctx := context.Background()
	list, err := shell.CallRPC[protocol.NoteFileListResult](ctx, s, protocol.EndpointNoteFileList, protocol.NoteFileListRequest{ID: id, Prefix: new("asset/")})
	if err != nil {
		return
	}
	for _, f := range list.Files {
		if !wanted[f.Path] || f.Hash == "" {
			continue
		}
		af, err := shell.CallRPC[protocol.AttachmentFile](ctx, s, protocol.NativeEndpointAttachmentFile, protocol.AttachmentFileInput{Id: f.Hash})
		if err != nil || af.Path == "" {
			continue
		}
		st.mu.Lock()
		if st.noteLoadID != id {
			st.mu.Unlock()
			return
		}
		st.Attachments = append(st.Attachments, noteAttachmentItem{ID: f.Hash, Name: filepath.Base(f.Path), Mime: f.Mime, Size: f.Size, LocalPath: af.Path, AssetPath: f.Path})
		st.mu.Unlock()
	}
}
