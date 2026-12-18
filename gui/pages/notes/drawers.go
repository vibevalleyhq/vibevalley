package notes

import (
	"fmt"
	"strings"
	"time"
	"vibevalley.dev/vibevalley/internal/note"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizblock "vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func renderNotesMorePopover(p design.Palette, s *shell.Shell, st *Page, activeEntry noteEntry) {
	blkGroup, histGroup, expGroup := "块操作", "历史与协同", "导出与视图"
	if notesIsEn(s) {
		blkGroup, histGroup, expGroup = "Blocks", "History & collaboration", "Export & Views"
	}
	myui.Column().Label("notes-more-popover").Style(style.Width(style.Percent(100)), style.MaxHeight(418), style.Overflow(style.Scroll), style.Gap(6)).Children(func() {
		myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
			if activeEntry.NoteType != protocol.NoteTypeDoc {
				return
			}
			design.Text(blkGroup, design.RoleCaption, p)
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
				design.MenuRow("image", locales.NotesCover(), "", false, p).Style(style.Width(style.Percent(100)), style.Height(28)).Label("notes-menu-cover").OnClick(func() {
					nextCover := !st.coverPickerSig.Peek()
					st.moreMenuSig.Set(false)
					st.coverPickerSig.Set(nextCover)
				})
				design.MenuRow("add", locales.NotesSlashBlock(), "", false, p).Style(style.Width(style.Percent(100)), style.Height(28)).Label("notes-menu-slash").OnClick(func() {
					st.mu.Lock()
					st.uxLocked().SlashQuery = ""
					st.SlashAfterBlockID = st.EditingBlockID
					st.SlashMenuIdx = 0
					st.SlashMenuOpen = !st.SlashMenuOpen
					st.mu.Unlock()
					st.moreMenuSig.Set(false)
					st.markViewDirty(s)
				})
				design.MenuRow("link", locales.NotesUnfurlUrl(), "", false, p).Style(style.Width(style.Percent(100)), style.Height(28)).Label("notes-menu-unfurl").OnClick(func() {
					st.mu.Lock()
					st.AssetPanelOpen = false
					st.UnfurlOpen = !st.UnfurlOpen
					st.mu.Unlock()
					st.moreMenuSig.Set(false)
					st.markViewDirty(s)
				})
				design.MenuRow("attach", locales.NotesImportAsset(), "", false, p).Style(style.Width(style.Percent(100)), style.Height(28)).Label("notes-menu-asset").OnClick(func() {
					st.mu.Lock()
					st.assetAnchor = ""
					st.UnfurlOpen = false
					st.AssetPanelOpen = !st.AssetPanelOpen
					st.mu.Unlock()
					st.moreMenuSig.Set(false)
					st.markViewDirty(s)
				})
			})
		})
		if activeEntry.NoteType == protocol.NoteTypeDoc {
			design.Divider(p)
		}
		myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
			design.Text(histGroup, design.RoleCaption, p)
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
				design.MenuRow("clock", locales.NotesHistory(), "", false, p).Style(style.Width(style.Percent(100)), style.Height(28)).Label("notes-menu-history").OnClick(func() { st.moreMenuSig.Set(false); st.loadHistory(s, activeEntry.ID) })
				if activeEntry.NoteType != protocol.NoteTypeDoc {
					return
				}
				design.MenuRow("notes", locales.NotesMarkdownView(), "", false, p).Style(style.Width(style.Percent(100)), style.Height(28)).Label("notes-menu-markdown").OnClick(func() {
					st.mu.Lock()
					st.ActiveTab = notesTabMarkdown
					st.mu.Unlock()
					st.moreMenuSig.Set(false)
					st.markViewDirty(s)
				})
			})
		})
		design.Divider(p)
		myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
			design.Text(expGroup, design.RoleCaption, p)
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
				design.MenuRow("download", locales.NotesExportHtml(), "", false, p).Style(style.Width(style.Percent(100)), style.Height(28)).Label("notes-menu-export-html").OnClick(func() { st.moreMenuSig.Set(false); st.exportHTML(s, activeEntry.ID) })
				design.MenuRow("folder", locales.NotesDirectoryFiles(), "", false, p).Style(style.Width(style.Percent(100)), style.Height(28)).Label("notes-menu-files").OnClick(func() { st.moreMenuSig.Set(false); st.listNoteFiles(s, activeEntry.ID) })
				st.mu.Lock()
				live := st.ServerSynced
				st.mu.Unlock()
				if !live {
					design.MenuRow("chart", locales.NotesChart(), "", false, p).Style(style.Width(style.Percent(100)), style.Height(28)).Label("notes-tab-chart").OnClick(func() {
						st.mu.Lock()
						st.ActiveTab = notesTabChart
						st.mu.Unlock()
						st.moreMenuSig.Set(false)
						st.markViewDirty(s)
					})
					design.MenuRow("play", "Motion", "", false, p).Style(style.Width(style.Percent(100)), style.Height(28)).Label("notes-tab-motion").OnClick(func() {
						st.mu.Lock()
						st.ActiveTab = notesTabMotion
						st.mu.Unlock()
						st.moreMenuSig.Set(false)
						st.markViewDirty(s)
					})
				}
				if activeEntry.NoteType != protocol.NoteTypeDoc {
					return
				}
				design.MenuRow("present", locales.NotesPresent(), "", false, p).Style(style.Width(style.Percent(100)), style.Height(28)).Label("notes-menu-present").OnClick(func() {
					st.mu.Lock()
					ux := st.uxLocked()
					ux.PresentMode = !ux.PresentMode
					ux.PresentSlideIdx = 0
					st.mu.Unlock()
					st.moreMenuSig.Set(false)
					st.markViewDirty(s)
				})
			})
		})
	})
}

func renderNotesCoverPicker(p design.Palette, s *shell.Shell, st *Page, activeEntry noteEntry) {
	st.mu.Lock()
	curPreset := st.CoverPreset
	st.mu.Unlock()

	myui.Column().
		Label("notes-cover-picker").
		Style(style.Width(style.Percent(100)), style.Padding(4), style.Gap(8)).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				design.Text(locales.NotesCover2(), design.RoleMuted, p, style.TextColor(p.Ink))
				design.ActionButton(locales.NotesClear(), design.ButtonGhost, p).
					Label("notes-cover-clear").
					OnClick(func() {
						st.setCover(s, activeEntry.ID, "", true)
					})
			})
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
			myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(5)).Children(func() {
				for _, pr := range presets {
					cur := pr
					kind := design.ButtonSecondary
					if curPreset == cur.key {
						kind = design.ButtonPrimary
					}
					design.ActionButton(cur.label, kind, p).
						Label("notes-cover-preset-" + cur.id).
						OnClick(func() {
							st.setCover(s, activeEntry.ID, cur.key, false)
						})
				}
			})
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6), style.Align(style.Center)).Children(func() {
				inp := design.BareInput(st.CoverCustomInput, p)
				inp.Placeholder(locales.NotesAssetCustomPng())
				inp.Style(style.Grow(1), style.MinWidth(0), style.Height(26), style.PaddingX(8), style.Radius(design.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(11), style.TextColor(p.Ink))
				inp.Label("notes-cover-custom-input")
				design.ActionButton(locales.NotesApplyAsset(), design.ButtonSecondary, p).
					Label("notes-cover-apply-custom").
					OnClick(func() {
						val := strings.TrimSpace(st.CoverCustomInput.Get())
						if val == "" {
							val = "asset/cover.png"
						}
						st.setCover(s, activeEntry.ID, val, false)
					})
			})
			adjustFocal := func(delta float32, reset bool) {
				st.mu.Lock()
				ux := st.uxLocked()
				if reset {
					ux.CoverFocalY = 0.5
				} else {
					ux.CoverFocalY = min(1.0, max(0.0, ux.CoverFocalY+delta))
				}
				st.mu.Unlock()
				bumpSignal(st.coverRev)
			}
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(5), style.Align(style.Center)).Children(func() {
				design.ActionButton(locales.NotesFocalUp(), design.ButtonGhost, p).
					Label("notes-cover-focal-up").
					OnClick(func() { adjustFocal(-0.15, false) })
				design.ActionButton(locales.NotesFocalCenter(), design.ButtonGhost, p).
					Label("notes-cover-focal-center").
					OnClick(func() { adjustFocal(0, true) })
				design.ActionButton(locales.NotesFocalDown(), design.ButtonGhost, p).
					Label("notes-cover-focal-down").
					OnClick(func() { adjustFocal(0.15, false) })
			})
		})
}

func renderNotesSlashMenu(p design.Palette, s *shell.Shell, st *Page, activeEntry noteEntry) {
	items := allNotesSlashCommands(s)
	st.mu.Lock()
	q := st.uxLocked().SlashQuery
	idx, anchor := st.SlashMenuIdx, st.SlashAfterBlockID
	auto := st.EditingBlockID == ""
	st.mu.Unlock()
	bizblock.SlashMenu(p, bizblock.SlashMenuProps{
		Items: items, AutoFocus: auto, ActiveIndex: idx,
		Query: q,
		OnSelectCommand: func(cmd bizblock.SlashCommand) {
			st.executeSlashCommand(s, activeEntry.ID, anchor, cmd)
		},
		OnClose: func() {
			st.mu.Lock()
			st.SlashMenuOpen = false
			st.SlashAfterBlockID = ""
			st.uxLocked().SlashQuery = ""
			st.mu.Unlock()
			st.markViewDirty(s)
		},
	})
}

func renderNotesUnfurlBar(p design.Palette, s *shell.Shell, st *Page, activeEntry noteEntry) {
	myui.Row().
		Label("notes-unfurl-bar").
		Style(style.Position(style.Absolute), style.Top(46), style.Left(12), style.Right(12), style.ZIndex(30),
			style.Padding(10), style.Gap(8), style.Background(p.Elevated), style.Radius(design.DefaultRadii.LG), style.BorderWidth(1), style.BorderColor(p.Line), style.Wrap(true), style.Align(style.Center)).
		OnKey(func(k myui.KeyEvent) bool {
			if k.Key != myui.KeyEscape {
				return false
			}
			st.mu.Lock()
			st.UnfurlOpen = false
			st.mu.Unlock()
			st.markViewDirty(s)
			return true
		}).
		Children(func() {
			design.Text(locales.NotesAppendLink()+" · "+nfTruncateRunes(activeEntry.Title, 14), design.RoleMuted, p, style.TextColor(p.Ink))
			inp := design.BareInput(st.UnfurlURL, p)
			inp.Placeholder("https://…")
			inp.AutoFocus()
			inp.Style(style.Grow(1), style.Height(28), style.PaddingX(8), style.Radius(design.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(12), style.TextColor(p.Ink))
			inp.Label("notes-unfurl-input")
			design.ActionButton(locales.NotesUnfurl(), design.ButtonPrimary, p).Label("notes-unfurl-submit").Disabled(func() bool { return strings.TrimSpace(st.UnfurlURL.Get()) == "" }).OnClick(func() {
				u := strings.TrimSpace(st.UnfurlURL.Peek())
				st.unfurlURL(s, activeEntry.ID, u)
			})
			design.ActionButton(locales.CommonClose(), design.ButtonGhost, p).
				Label("notes-unfurl-close").
				OnClick(func() {
					st.mu.Lock()
					st.UnfurlOpen = false
					st.mu.Unlock()
					st.markViewDirty(s)
				})
		})
}

func renderNotesAssetDrawer(p design.Palette, s *shell.Shell, st *Page, activeEntry noteEntry) {
	st.mu.Lock()
	atts := append([]noteAttachmentItem(nil), st.Attachments...)
	setAsCover := st.AssetSetAsCover
	st.mu.Unlock()

	myui.Column().
		Label("notes-asset-panel").
		Style(style.Position(style.Absolute), style.Top(46), style.Left(12), style.Right(12), style.ZIndex(30),
			style.Padding(10), style.Gap(8), style.Background(p.Elevated), style.Radius(design.DefaultRadii.LG), style.BorderWidth(1), style.BorderColor(p.Line), style.MaxHeight(340), style.Overflow(style.Scroll)).
		OnKey(func(k myui.KeyEvent) bool {
			if k.Key != myui.KeyEscape {
				return false
			}
			st.mu.Lock()
			st.AssetPanelOpen = false
			st.mu.Unlock()
			st.markViewDirty(s)
			return true
		}).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Wrap(true), style.Align(style.Center)).Children(func() {
				design.Text(locales.NotesImportImageAttachment(), design.RoleMuted, p, style.TextColor(p.Ink))
				inp := design.BareInput(st.AssetPathInput, p)
				inp.Placeholder(locales.NotesAssetPath())
				inp.Style(style.Grow(1), style.Height(28), style.PaddingX(8), style.Radius(design.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(12), style.TextColor(p.Ink))
				inp.Label("notes-asset-path-input")
				st.renderLibraryPicker(p, s, activeEntry.ID, setAsCover)
				design.ActionButton(locales.NotesPickFile(), design.ButtonSecondary, p).
					Label("notes-asset-pick").
					OnClick(func() {
						if s != nil {
							if picked, ok := s.PickFile(""); ok {
								st.AssetPathInput.Set(picked)
								st.markViewDirty(s)
							}
						}
					})
				design.ActionButton(locales.NotesUploadImport(), design.ButtonPrimary, p).Label("notes-asset-import-submit").OnClick(func() {
					st.uploadAndImportAttachment(s, activeEntry.ID, st.AssetPathInput.Get(), setAsCover)
				})
				design.ActionButton(locales.CommonClose(), design.ButtonGhost, p).
					Label("notes-asset-close").
					OnClick(func() {
						st.mu.Lock()
						st.AssetPanelOpen = false
						st.mu.Unlock()
						st.markViewDirty(s)
					})
			})
			if len(atts) > 0 {
				myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
					for i, att := range atts {
						cur := att
						myui.Row().Style(style.PaddingX(8), style.PaddingY(4), style.Gap(6), style.Align(style.Center), style.Radius(design.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
							design.Text(cur.Name+" -> "+cur.AssetPath, design.RoleCode, p)
							design.ActionButton(locales.NotesSetCover(), design.ButtonGhost, p).
								Label(fmt.Sprintf("notes-asset-cover-%d", i)).
								OnClick(func() {
									st.setCover(s, activeEntry.ID, cur.AssetPath, false)
								})
							if cur.LocalPath != "" {
								design.ActionButton(locales.NotesOpen(), design.ButtonGhost, p).
									Label(fmt.Sprintf("notes-asset-open-%d", i)).
									OnClick(func() {
										if st.OnOpenImageLightbox != nil && strings.HasPrefix(cur.Mime, "image/") {
											st.OnOpenImageLightbox(s, cur.LocalPath, cur.Name)
											return
										}
										if s != nil {
											_ = s.OpenLocalPath(cur.LocalPath)
										}
									})
							}
						})
					}
				})
			}
		})
}

func renderNotesHistoryDrawer(p design.Palette, s *shell.Shell, st *Page, activeEntry noteEntry) {
	st.mu.Lock()
	entries := append([]protocol.NoteHistoryEntry(nil), st.HistoryEntries...)
	selected := st.HistorySelected
	preview := st.HistoryPreview
	st.mu.Unlock()

	myui.Column().
		Label("notes-history-drawer").
		Style(
			style.Width(notesHistoryWidth),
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
				design.Text(locales.NotesRevisionsHistory(), design.RoleHeading, p)
				design.ActionButton(locales.CommonClose(), design.ButtonGhost, p).
					Label("notes-history-close").
					OnClick(func() {
						st.mu.Lock()
						st.HistoryOpen = false
						st.mu.Unlock()
						st.markViewDirty(s)
					})
			})
			myui.Column().TrackScroll(s.ScrollState("notes:drawer:history:"+activeEntry.ID)).Style(style.Grow(1), style.Overflow(style.Scroll), style.Gap(6)).Children(func() {
				if len(entries) == 0 {
					design.Text(locales.NotesNoHistory(), design.RoleMuted, p)
				}
				for i, entry := range entries {
					cur := entry
					bg := p.Page
					if cur.Frontiers == selected {
						bg = p.Selected
					}
					author := cur.Author
					if author == "human:desktop" {
						author = locales.CommonYou()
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
							style.Radius(design.DefaultRadii.LG),
							style.Background(bg),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							st.previewHistory(s, activeEntry.ID, cur.Frontiers)
						}).
						Children(func() {
							design.Text(time.UnixMilli(cur.At).Local().Format("01-02 15:04")+" · "+author, design.RoleCaption, p)
							design.Text(summary, design.RoleCaption, p, style.TextColor(p.Muted))
						})
				}
			})
			if selected != "" {
				text := revisionText(preview, activeEntry.ID, selected)
				if text == "" {
					design.Text(locales.NotesPreviewFailed(), design.RoleMuted, p)
					return
				}
				myui.Column().Label("notes-history-preview").Style(style.Height(250), style.Gap(8), style.Padding(8), style.Background(p.Page)).Children(func() {
					design.Text(locales.NotesSnapshotPreview(), design.RoleHeading, p)
					myui.Column().Style(style.Grow(1), style.MinHeight(0), style.Overflow(style.Scroll)).Children(func() {
						st.mu.Lock()
						var current string
						switch preview.NoteType {
						case protocol.NoteTypeDoc:
							current = strings.TrimSpace(note.BlocksToMarkdown(st.DocBlocks))
						case protocol.NoteTypeBase:
							if base := st.BaseDocs[activeEntry.ID]; base != nil {
								current = baseRevisionText(*base)
							}
						}
						st.mu.Unlock()
						if current != "" {
							renderRevisionChanges(p, current, text)
						} else {
							design.Text(text, design.RoleBody, p)
						}
					})
					confirm := myui.NewSignal(false)
					myui.Show(confirm, func() {
						myui.Row().Style(style.Gap(6)).Children(func() {
							design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).Label("notes-history-cancel").OnClick(func() { confirm.Set(false) })
							design.ActionButton(locales.NotesResetHistory(), design.ButtonPrimary, p).Label("notes-history-confirm").OnClick(func() { st.restoreHistory(s, activeEntry.ID, selected) })
						})
					}, func() {
						design.ActionButton(locales.NotesRestore(), design.ButtonSecondary, p).Label("notes-history-restore").OnClick(func() { confirm.Set(true) })
					})
				})
			}
		})
}

func revisionText(preview *protocol.NoteHistoryPreviewResult, id, frontiers string) string {
	if preview == nil || preview.NoteId != id || frontiers == "" || preview.Frontiers != frontiers {
		return ""
	}
	for _, file := range preview.Files {
		if file.Path != protocol.TypeSpec(preview.NoteType).EntryPath {
			continue
		}
		if preview.NoteType == protocol.NoteTypeDoc {
			doc, err := note.ParseDocDocument(file.Content)
			if err != nil {
				return ""
			}
			return strings.TrimSpace(note.BlocksToMarkdown(doc.Blocks))
		}
		if preview.NoteType == protocol.NoteTypeBase {
			base, err := note.ParseBaseDocument(file.Content)
			if err != nil {
				return ""
			}
			return baseRevisionText(base)
		}
		if raw := strings.TrimSpace(file.Content); raw != "{}" && raw != "null" {
			return raw
		}
	}
	return ""
}

func renderNotesFilesDrawer(p design.Palette, s *shell.Shell, st *Page, activeEntry noteEntry) {
	st.mu.Lock()
	files := append([]protocol.NoteFileMeta(nil), st.NoteFiles...)
	selectedPath := st.SelectedFilePath
	confirmDelPath := st.ConfirmDeleteFilePath
	fileOpErr := st.FileOpError
	st.mu.Unlock()

	myui.Column().
		Label("notes-files-drawer").
		Style(
			style.Width(notesFilesWidth),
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
				design.Text(locales.NotesNoteFiles(), design.RoleHeading, p)
				myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					design.ActionButton(locales.CommonRefresh(), design.ButtonGhost, p).
						Label("notes-files-refresh").
						OnClick(func() {
							st.listNoteFiles(s, activeEntry.ID)
						})
					design.ActionButton(locales.CommonClose(), design.ButtonGhost, p).
						Label("notes-files-close").
						OnClick(func() {
							st.mu.Lock()
							st.FilesDrawerOpen = false
							st.ConfirmDeleteFilePath = ""
							st.FileOpError = ""
							st.mu.Unlock()
							st.markViewDirty(s)
						})
				})
			})
			if fileOpErr != "" {
				myui.Row().
					Label("notes-file-error").
					Style(
						style.Width(style.Percent(100)),
						style.Padding(6, 8, 6, 8),
						style.Radius(design.DefaultRadii.MD),
						style.Background(p.BadSoft),
						style.BorderWidth(1),
						style.BorderColor(p.Berry),
					).
					Children(func() {
						design.Text(fileOpErr, design.RoleCaption, p, style.TextColor(p.Berry))
					})
			}
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				inp := design.BareInput(st.NewFilePathInput, p)
				inp.Placeholder("structure/notes.md")
				inp.Style(style.Grow(1), style.Height(26), style.PaddingX(8), style.Radius(design.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(11), style.TextColor(p.Ink))
				inp.Label("notes-file-new-path")
				design.ActionButton(locales.NotesCreate(), design.ButtonSecondary, p).
					Label("notes-file-create").
					OnClick(func() {
						path := strings.TrimSpace(st.NewFilePathInput.Get())
						if path == "" {
							path = "structure/extra.md"
						}
						st.writeNoteFile(s, activeEntry.ID, path, "# "+path+"\n", "create "+path)
					})
			})
			myui.Column().TrackScroll(s.ScrollState("notes:drawer:files:"+activeEntry.ID)).Style(style.MaxHeight(180), style.Overflow(style.Scroll), style.Gap(4)).Children(func() {
				for i, f := range files {
					cur := f
					bg := p.Page
					if cur.Path == selectedPath {
						bg = p.Selected
					}
					myui.Row().Style(style.Width(style.Percent(100)), style.Padding(6), style.Gap(6), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(design.DefaultRadii.MD), style.Background(bg), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
						myui.ButtonBase().
							Label(fmt.Sprintf("notes-file-row-%d", i)).
							Style(style.Grow(1), style.Justify(style.Start), style.Cursor(style.CursorPointer)).
							OnClick(func() {
								st.getNoteFile(s, activeEntry.ID, cur.Path)
							}).
							Children(func() {
								design.Text(cur.Path, design.RoleCode, p)
							})
						if confirmDelPath == cur.Path {
							myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
								design.ActionButton(locales.CommonConfirmDelete(), design.ButtonDanger, p).
									Label(fmt.Sprintf("notes-file-delete-confirm-%d", i)).
									OnClick(func() {
										st.deleteNoteFile(s, activeEntry.ID, cur.Path)
									})
								design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).
									Label(fmt.Sprintf("notes-file-delete-cancel-%d", i)).
									OnClick(func() {
										st.mu.Lock()
										st.ConfirmDeleteFilePath = ""
										st.mu.Unlock()
										st.markViewDirty(s)
									})
							})
						} else {
							design.ActionButton(locales.NotesDel(), design.ButtonGhost, p).
								Label(fmt.Sprintf("notes-file-delete-%d", i)).
								OnClick(func() {
									hasOpenDraft := cur.Path == selectedPath && strings.TrimSpace(st.FileEditorDraft.Peek()) != ""
									if isIrreversibleNoteFile(cur.Path) || hasOpenDraft {
										st.mu.Lock()
										st.ConfirmDeleteFilePath = cur.Path
										st.FileOpError = ""
										st.mu.Unlock()
										st.markViewDirty(s)
										return
									}
									st.softDeleteNoteFile(s, activeEntry.ID, cur)
								})
						}
					})
				}
			})
			if selectedPath != "" {
				myui.Column().Style(style.Grow(1), style.Gap(6)).Children(func() {
					design.Text(selectedPath, design.RoleCode, p, style.TextColor(p.Accent))
					ed := design.BareInput(st.FileEditorDraft, p).Label("notes-file-editor-input")
					ed.Style(style.Grow(1), style.Height(140), style.Padding(8), style.Radius(design.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), design.FontMono(), style.FontSize(11), style.TextColor(p.Ink))
					design.ActionButton(locales.NotesSaveFile(), design.ButtonPrimary, p).Label("notes-file-save").OnClick(func() {
						st.writeNoteFile(s, activeEntry.ID, selectedPath, st.FileEditorDraft.Get(), "update "+selectedPath)
					})
				})
			}
		})
}

func baseRevisionText(base note.BaseDocument) string {
	var rows []string
	for _, sheet := range base.Sheets {
		var names []string
		for _, col := range sheet.Columns {
			names = append(names, col.Name)
		}
		rows = append(rows, strings.Join(names, " · "))
		for _, row := range sheet.Rows {
			var cells []string
			for _, col := range sheet.Columns {
				cells = append(cells, baseDisplay(col, note.CellAsText(row.Cells[col.ID])))
			}
			rows = append(rows, strings.Join(cells, " · "))
		}
	}
	return strings.Join(rows, "\n")
}
