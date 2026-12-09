package notes

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizblock "vibevalley.dev/vibevalley/gui/components/biz/blockeditor"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func renderNotesMorePopover(p components.Palette, s *shell.Shell, st *Page, activeEntry noteEntry) {
	blkGroup, histGroup, expGroup := "块操作", "历史与协同", "导出与视图"
	if notesIsEn(s) {
		blkGroup, histGroup, expGroup = "Blocks", "History & CRDT", "Export & Views"
	}
	myui.Column().Label("notes-more-popover").Style(style.Padding(8, 16, 10, 16), style.Gap(8), style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line), style.NoShrink(true)).Children(func() {
		myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
			myui.Text(blkGroup).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Faint))
			components.ActionButton(locales.NotesCover(), components.ButtonSecondary, p).Label("notes-menu-cover").OnClick(func() {
				st.mu.Lock()
				st.CoverPickerOpen, st.MoreMenuOpen = !st.CoverPickerOpen, false
				st.mu.Unlock()
				st.bump(s)
			})
			components.ActionButton(locales.NotesSlashBlock(), components.ButtonSecondary, p).Label("notes-menu-slash").OnClick(func() {
				st.mu.Lock()
				st.SlashMenuOpen, st.MoreMenuOpen = !st.SlashMenuOpen, false
				st.mu.Unlock()
				st.bump(s)
			})
			components.ActionButton(locales.NotesUnfurlUrl(), components.ButtonSecondary, p).Label("notes-menu-unfurl").OnClick(func() {
				st.mu.Lock()
				st.UnfurlOpen, st.MoreMenuOpen = !st.UnfurlOpen, false
				st.mu.Unlock()
				st.bump(s)
			})
			components.ActionButton(locales.NotesImportAsset(), components.ButtonSecondary, p).Label("notes-menu-asset").OnClick(func() {
				st.mu.Lock()
				st.AssetPanelOpen, st.MoreMenuOpen = !st.AssetPanelOpen, false
				st.mu.Unlock()
				st.bump(s)
			})
		})
		myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
			myui.Text(histGroup).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Faint))
			components.ActionButton(locales.NotesHistory(), components.ButtonSecondary, p).Label("notes-menu-history").OnClick(func() { st.loadHistoryRPC(s, activeEntry.ID) })
			components.ActionButton(locales.NotesHistoryUndoAiOrigin(), components.ButtonSecondary, p).Label("notes-menu-undo-origin").OnClick(func() {
				st.mu.Lock()
				st.MoreMenuOpen = false
				st.mu.Unlock()
				st.undoOriginRPC(s, activeEntry.ID)
			})
			components.ActionButton(locales.NotesMarkdownComments(), components.ButtonSecondary, p).Label("notes-menu-markdown").OnClick(func() {
				st.mu.Lock()
				st.ActiveTab, st.MoreMenuOpen = notesTabMarkdown, false
				st.mu.Unlock()
				st.bump(s)
			})
			myui.Text(expGroup).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Faint), style.PaddingLeft(6))
			components.ActionButton(locales.NotesExportHtml(), components.ButtonSecondary, p).Label("notes-menu-export-html").OnClick(func() { st.exportHTMLRPC(s, activeEntry.ID) })
			components.ActionButton(locales.NotesDirectoryFiles(), components.ButtonSecondary, p).Label("notes-menu-files").OnClick(func() { st.listNoteFilesRPC(s, activeEntry.ID) })
			components.ActionButton(locales.NotesChart(), components.ButtonGhost, p).Label("notes-tab-chart").OnClick(func() {
				st.mu.Lock()
				st.ActiveTab, st.MoreMenuOpen = notesTabChart, false
				st.mu.Unlock()
				st.bump(s)
			})
			components.ActionButton("Dolly", components.ButtonGhost, p).Label("notes-tab-dolly").OnClick(func() {
				st.mu.Lock()
				st.ActiveTab, st.MoreMenuOpen = notesTabDolly, false
				st.mu.Unlock()
				st.bump(s)
			})
			components.ActionButton("Present", components.ButtonGhost, p).Label("notes-menu-present").OnClick(func() {
				st.mu.Lock()
				ux := st.uxLocked()
				ux.PresentMode = !ux.PresentMode
				ux.PresentSlideIdx = 0
				st.MoreMenuOpen = false
				st.mu.Unlock()
				st.bump(s)
			})
		})
	})
}

func renderNotesCoverPicker(p components.Palette, s *shell.Shell, st *Page, activeEntry noteEntry) {
	st.mu.Lock()
	curPreset := st.CoverPreset
	st.mu.Unlock()

	myui.Row().
		Label("notes-cover-picker").
		Style(
			style.PaddingX(16),
			style.PaddingY(8),
			style.Gap(8),
			style.Wrap(true),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Text(locales.NotesCover2()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
			presets := []struct {
				key   string
				id    string
				label string
			}{
				{"preset:morning", "morning", locales.NotesMorning()},
				{"preset:day", "day", locales.NotesDay()},
				{"preset:evening", "evening", locales.NotesEvening()},
				{"preset:night", "night", locales.NotesNight()},
				{"preset:paper", "paper", locales.NotesPaper()},
			}
			for _, pr := range presets {
				cur := pr
				kind := components.ButtonSecondary
				if curPreset == cur.key {
					kind = components.ButtonPrimary
				}
				components.ActionButton(cur.label, kind, p).
					Label("notes-cover-preset-" + cur.id).
					OnClick(func() {
						st.setCoverRPC(s, activeEntry.ID, cur.key, false)
					})
			}
			inp := myui.TextInput(st.CoverCustomInput)
			inp.Placeholder(locales.NotesAssetCustomPng())
			inp.Style(style.Width(150), style.Height(26), style.PaddingX(8), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(11), style.TextColor(p.Ink))
			inp.Label("notes-cover-custom-input")
			components.ActionButton(locales.NotesApplyAsset(), components.ButtonSecondary, p).
				Label("notes-cover-apply-custom").
				OnClick(func() {
					val := strings.TrimSpace(st.CoverCustomInput.Get())
					if val == "" {
						val = "asset/cover.png"
					}
					st.setCoverRPC(s, activeEntry.ID, val, false)
				})
			components.ActionButton(locales.NotesClear(), components.ButtonGhost, p).
				Label("notes-cover-clear").
				OnClick(func() {
					st.setCoverRPC(s, activeEntry.ID, "", true)
				})
			adjustFocal := func(delta float32, reset bool) {
				st.mu.Lock()
				ux := st.uxLocked()
				if ux.CoverFocalY == 0 {
					ux.CoverFocalY = 0.5
				}
				if reset {
					ux.CoverFocalY = 0.5
				} else {
					ux.CoverFocalY = min(1.0, max(0.0, ux.CoverFocalY+delta))
				}
				st.mu.Unlock()
				st.bumpDoc(s)
			}
			components.ActionButton("Focal Up", components.ButtonGhost, p).
				Label("notes-cover-focal-up").
				OnClick(func() { adjustFocal(-0.15, false) })
			components.ActionButton("Center", components.ButtonGhost, p).
				Label("notes-cover-focal-center").
				OnClick(func() { adjustFocal(0, true) })
			components.ActionButton("Focal Down", components.ButtonGhost, p).
				Label("notes-cover-focal-down").
				OnClick(func() { adjustFocal(0.15, false) })
		})
}

func renderNotesSlashMenu(p components.Palette, s *shell.Shell, st *Page, activeEntry noteEntry) {
	items := append(bizblock.DefaultSlashCommands(), bizblock.SlashCommand{
		ID:       "present",
		Label:    "Present (/present)",
		Subtitle: "Slide presentation split by pageBreak",
		Group:    bizblock.SlashGroupStructure,
		Kind:     protocol.BlockKindTypePageBreak,
		Keywords: []string{"present", "slides", "deck", "yanshi", "演示"},
	})
	st.mu.Lock()
	q := st.uxLocked().SlashQuery
	st.mu.Unlock()
	bizblock.SlashMenu(p, bizblock.SlashMenuProps{
		Items: items,
		Query: q,
		OnSelectCommand: func(cmd bizblock.SlashCommand) {
			if cmd.ID == "present" {
				st.mu.Lock()
				st.SlashMenuOpen = false
				ux := st.uxLocked()
				ux.PresentMode = true
				ux.PresentSlideIdx = 0
				st.mu.Unlock()
				st.bump(s)
				return
			}
			if cmd.IsAI || cmd.ID == "ai-image" {
				blk := bizblock.DefaultBlockForKind(protocol.BlockKindTypeMedia)
				st.insertDocBlockAtRPC(s, activeEntry.ID, st.SlashAfterBlockID, blk, true)
				st.mu.Lock()
				st.SlashMenuOpen = false
				st.mu.Unlock()
				st.bumpChrome(s)
				return
			}
			blk := st.insertSlashBlockRPC(s, activeEntry.ID, cmd.Kind)
			if cmd.Kind == protocol.BlockKindTypeHeading && cmd.HeadingLevel > 0 && blk.Kind.Heading != nil {
				blk.Kind.Heading.Level = cmd.HeadingLevel
				st.updateDocBlockRPC(s, activeEntry.ID, blk)
			}
		},
		OnClose: func() {
			st.mu.Lock()
			st.SlashMenuOpen = false
			st.mu.Unlock()
			st.bumpChrome(s)
		},
	})
}

func renderNotesUnfurlBar(p components.Palette, s *shell.Shell, st *Page, activeEntry noteEntry) {
	myui.Row().
		Label("notes-unfurl-bar").
		Style(
			style.PaddingX(16),
			style.PaddingY(8),
			style.Gap(8),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Text(locales.NotesUnfurlUrl2()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
			inp := myui.TextInput(st.UnfurlURL)
			inp.Placeholder("https://github.com/...")
			inp.Style(style.Grow(1), style.Height(28), style.PaddingX(8), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(12), style.TextColor(p.Ink))
			inp.Label("notes-unfurl-input")
			components.ActionButton(locales.NotesUnfurl(), components.ButtonPrimary, p).Label("notes-unfurl-submit").OnClick(func() {
				u := strings.TrimSpace(st.UnfurlURL.Get())
				if u == "" {
					u = "https://vibevalley.dev/docs"
				}
				st.unfurlURLRPC(s, activeEntry.ID, u)
			})
			components.ActionButton(locales.CommonClose(), components.ButtonGhost, p).
				Label("notes-unfurl-close").
				OnClick(func() {
					st.mu.Lock()
					st.UnfurlOpen = false
					st.mu.Unlock()
					st.bump(s)
				})
		})
}

func renderNotesAssetDrawer(p components.Palette, s *shell.Shell, st *Page, activeEntry noteEntry) {
	st.mu.Lock()
	atts := append([]noteAttachmentItem(nil), st.Attachments...)
	setAsCover := st.AssetSetAsCover
	st.mu.Unlock()

	myui.Column().
		Label("notes-asset-panel").
		Style(
			style.PaddingX(16),
			style.PaddingY(10),
			style.Gap(8),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				myui.Text(locales.NotesImportImageAttachment()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
				inp := myui.TextInput(st.AssetPathInput)
				inp.Placeholder(locales.NotesLocalFilePathOptional())
				inp.Style(style.Grow(1), style.Height(28), style.PaddingX(8), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(12), style.TextColor(p.Ink))
				inp.Label("notes-asset-path-input")
				components.ActionButton(locales.NotesPickFile(), components.ButtonSecondary, p).
					Label("notes-asset-pick").
					OnClick(func() {
						if s != nil {
							if res, err := s.DispatchHostOp(context.Background(), hostproto.HostOp{Op: hostproto.HostOpPickFile}); err == nil && len(res.Payload) > 0 {
								var paths []string
								if json.Unmarshal(res.Payload, &paths) == nil && len(paths) > 0 {
									st.AssetPathInput.Set(paths[0])
									st.bump(s)
								}
							}
						}
					})
				components.ActionButton(locales.NotesUploadImport(), components.ButtonPrimary, p).Label("notes-asset-import-submit").OnClick(func() {
					st.uploadAndImportAttachmentRPC(s, activeEntry.ID, st.AssetPathInput.Get(), setAsCover)
				})
				components.ActionButton(locales.CommonClose(), components.ButtonGhost, p).
					Label("notes-asset-close").
					OnClick(func() {
						st.mu.Lock()
						st.AssetPanelOpen = false
						st.mu.Unlock()
						st.bump(s)
					})
			})
			if len(atts) > 0 {
				myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
					for i, att := range atts {
						cur := att
						myui.Row().Style(style.PaddingX(8), style.PaddingY(4), style.Gap(6), style.Align(style.Center), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
							myui.Text(cur.Name+" -> "+cur.AssetPath).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Ink))
							components.ActionButton(locales.NotesSetCover(), components.ButtonGhost, p).
								Label(fmt.Sprintf("notes-asset-cover-%d", i)).
								OnClick(func() {
									st.setCoverRPC(s, activeEntry.ID, cur.AssetPath, false)
								})
							if cur.LocalPath != "" {
								components.ActionButton(locales.NotesOpen(), components.ButtonGhost, p).
									Label(fmt.Sprintf("notes-asset-open-%d", i)).
									OnClick(func() {
										if st.OnOpenImageLightbox != nil && strings.HasPrefix(cur.Mime, "image/") {
											st.OnOpenImageLightbox(s, cur.LocalPath, cur.Name)
											return
										}
										if s != nil {
											_, _ = s.DispatchHostOp(context.Background(), hostproto.HostOp{
												Op:       hostproto.HostOpOpenFile,
												OpenFile: &hostproto.HostOpenFilePayload{Path: cur.LocalPath},
											})
										}
									})
							}
						})
					}
				})
			}
		})
}

func renderNotesHistoryDrawer(p components.Palette, s *shell.Shell, st *Page, activeEntry noteEntry) {
	st.mu.Lock()
	entries := append([]protocol.NoteHistoryEntry(nil), st.HistoryEntries...)
	selected := st.HistorySelected
	preview := st.HistoryPreview
	st.mu.Unlock()

	myui.Column().
		Label("notes-history-drawer").
		Style(
			style.Width(300),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Padding(12),
			style.Gap(10),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 0, 1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
				myui.Text(locales.NotesRevisionsHistory()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
				components.ActionButton(locales.CommonClose(), components.ButtonGhost, p).
					Label("notes-history-close").
					OnClick(func() {
						st.mu.Lock()
						st.HistoryOpen = false
						st.mu.Unlock()
						st.bump(s)
					})
			})
			myui.Column().Style(style.Grow(1), style.Overflow(style.Scroll), style.Gap(6)).Children(func() {
				for i, entry := range entries {
					cur := entry
					bg := p.Page
					if cur.Frontiers == selected {
						bg = p.Selected
					}
					summary := cur.Origin
					if cur.Summary != nil && *cur.Summary != "" {
						summary = *cur.Summary
					}
					myui.ButtonBase().
						Label(fmt.Sprintf("notes-history-item-%d", i)).
						Style(
							style.Direction(style.Vertical),
							style.Width(style.Percent(100)),
							style.Padding(8),
							style.Gap(3),
							style.Align(style.Start),
							style.Radius(components.DefaultRadii.LG),
							style.Background(bg),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							st.previewHistoryRPC(s, activeEntry.ID, cur.Frontiers)
						}).
						Children(func() {
							myui.Text(cur.Author+" · "+nfTruncateRunes(cur.Frontiers, 18)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Ink))
							myui.Text(summary).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
						})
				}
			})
			if preview != nil {
				myui.Column().
					Label("notes-history-preview").
					Style(style.Padding(8), style.Gap(6), style.Radius(components.DefaultRadii.LG), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).
					Children(func() {
						myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
							myui.Text(locales.NotesSnapshotPreview()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
							components.ActionButton(locales.NotesRestore(), components.ButtonPrimary, p).Label("notes-history-restore").OnClick(func() {
								st.restoreHistoryRPC(s, activeEntry.ID, preview.Frontiers)
							})
						})
						if len(preview.Files) > 0 {
							myui.Text(preview.Files[0].Path).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Accent))
							myui.Text(nfTruncateRunes(preview.Files[0].Content, 160)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
						}
					})
			}
		})
}

func renderNotesFilesDrawer(p components.Palette, s *shell.Shell, st *Page, activeEntry noteEntry) {
	st.mu.Lock()
	files := append([]protocol.NoteFileMeta(nil), st.NoteFiles...)
	selectedPath := st.SelectedFilePath
	confirmDelPath := st.ConfirmDeleteFilePath
	fileOpErr := st.FileOpError
	st.mu.Unlock()

	myui.Column().
		Label("notes-files-drawer").
		Style(
			style.Width(320),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Padding(12),
			style.Gap(8),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 0, 1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
				myui.Text(locales.NotesNoteFiles()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
				myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					components.ActionButton(locales.CommonRefresh(), components.ButtonGhost, p).
						Label("notes-files-refresh").
						OnClick(func() {
							st.listNoteFilesRPC(s, activeEntry.ID)
						})
					components.ActionButton(locales.CommonClose(), components.ButtonGhost, p).
						Label("notes-files-close").
						OnClick(func() {
							st.mu.Lock()
							st.FilesDrawerOpen = false
							st.ConfirmDeleteFilePath = ""
							st.FileOpError = ""
							st.mu.Unlock()
							st.bump(s)
						})
				})
			})
			if fileOpErr != "" {
				myui.Row().
					Label("notes-file-error").
					Style(
						style.Width(style.Percent(100)),
						style.Padding(6, 8, 6, 8),
						style.Radius(components.DefaultRadii.MD),
						style.Background(p.BadSoft),
						style.BorderWidth(1),
						style.BorderColor(p.Berry),
					).
					Children(func() {
						myui.Text(fileOpErr).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Berry))
					})
			}
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				inp := myui.TextInput(st.NewFilePathInput)
				inp.Placeholder("structure/notes.md")
				inp.Style(style.Grow(1), style.Height(26), style.PaddingX(8), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(11), style.TextColor(p.Ink))
				inp.Label("notes-file-new-path")
				components.ActionButton(locales.NotesCreate(), components.ButtonSecondary, p).
					Label("notes-file-create").
					OnClick(func() {
						path := strings.TrimSpace(st.NewFilePathInput.Get())
						if path == "" {
							path = "structure/extra.md"
						}
						st.writeNoteFileRPC(s, activeEntry.ID, path, "# "+path+"\n", "create "+path)
					})
			})
			myui.Column().Style(style.MaxHeight(180), style.Overflow(style.Scroll), style.Gap(4)).Children(func() {
				for i, f := range files {
					cur := f
					bg := p.Page
					if cur.Path == selectedPath {
						bg = p.Selected
					}
					myui.Row().Style(style.Width(style.Percent(100)), style.Padding(6), style.Gap(6), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(components.DefaultRadii.MD), style.Background(bg), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
						myui.ButtonBase().
							Label(fmt.Sprintf("notes-file-row-%d", i)).
							Style(style.Grow(1), style.Justify(style.Start), style.Cursor(style.CursorPointer)).
							OnClick(func() {
								st.getNoteFileRPC(s, activeEntry.ID, cur.Path)
							}).
							Children(func() {
								myui.Text(cur.Path).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Ink))
							})
						if confirmDelPath == cur.Path {
							myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
								components.ActionButton(locales.CommonConfirmDelete(), components.ButtonDanger, p).
									Label(fmt.Sprintf("notes-file-delete-confirm-%d", i)).
									OnClick(func() {
										st.deleteNoteFileRPC(s, activeEntry.ID, cur.Path)
									})
								components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).
									Label(fmt.Sprintf("notes-file-delete-cancel-%d", i)).
									OnClick(func() {
										st.mu.Lock()
										st.ConfirmDeleteFilePath = ""
										st.mu.Unlock()
										st.bump(s)
									})
							})
						} else {
							components.ActionButton(locales.NotesDel(), components.ButtonGhost, p).
								Label(fmt.Sprintf("notes-file-delete-%d", i)).
								OnClick(func() {
									hasOpenDraft := cur.Path == selectedPath && strings.TrimSpace(st.FileEditorDraft.Peek()) != ""
									if isIrreversibleNoteFile(cur.Path) || hasOpenDraft {
										st.mu.Lock()
										st.ConfirmDeleteFilePath = cur.Path
										st.FileOpError = ""
										st.mu.Unlock()
										st.bump(s)
										return
									}
									st.softDeleteNoteFileRPC(s, activeEntry.ID, cur)
								})
						}
					})
				}
			})
			if selectedPath != "" {
				myui.Column().Style(style.Grow(1), style.Gap(6)).Children(func() {
					myui.Text(selectedPath).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Accent))
					ed := myui.TextInput(st.FileEditorDraft).Label("notes-file-editor-input")
					ed.Style(style.Grow(1), style.Height(140), style.Padding(8), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Ink))
					components.ActionButton(locales.NotesSaveFile(), components.ButtonPrimary, p).Label("notes-file-save").OnClick(func() {
						st.writeNoteFileRPC(s, activeEntry.ID, selectedPath, st.FileEditorDraft.Get(), "update "+selectedPath)
					})
				})
			}
		})
}
