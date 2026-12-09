package views

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// --- #083: Broken / Missing Local Image Placeholder Card ---

func inspectLocalImageFile(src, localPath string) localImageHealth {
	cand := strings.TrimSpace(localPath)
	if cand == "" {
		cand = strings.TrimSpace(src)
	}
	if cand == "" {
		return localImageHealth{Missing: true, Reason: "未指定图片路径", Checked: true}
	}
	if strings.HasPrefix(cand, "http://") || strings.HasPrefix(cand, "https://") || strings.HasPrefix(cand, "preset:") || (strings.HasPrefix(cand, "asset/") && localPath == "") {
		return localImageHealth{ResolvedPath: cand, Missing: false, Checked: true}
	}
	cand = strings.TrimPrefix(cand, "file://")
	info, err := os.Stat(cand)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return localImageHealth{ResolvedPath: cand, Missing: true, Reason: "本地文件不存在或为空", Checked: true}
	}
	f, err := os.Open(cand)
	if err != nil {
		return localImageHealth{ResolvedPath: cand, Missing: true, Reason: "无法读取图片文件", Checked: true}
	}
	var hdr [16]byte
	n, _ := f.Read(hdr[:])
	_ = f.Close()
	if !isSupportedImageHeader(hdr[:n]) {
		return localImageHealth{ResolvedPath: cand, Missing: true, Reason: "图片文件已损坏或格式不受支持", Checked: true}
	}
	return localImageHealth{ResolvedPath: cand, Missing: false, Checked: true}
}

func isSupportedImageHeader(b []byte) bool {
	if len(b) < 4 {
		return false
	}
	if (b[0] == 0x89 && b[1] == 'P' && b[2] == 'N' && b[3] == 'G') || (b[0] == 0xFF && b[1] == 0xD8 && b[2] == 0xFF) {
		return true
	}
	if string(b[:3]) == "GIF" || string(b[:4]) == "RIFF" || string(b[:2]) == "BM" {
		return true
	}
	low := strings.ToLower(strings.TrimSpace(string(b)))
	return strings.HasPrefix(low, "<svg") || strings.HasPrefix(low, "<?xml")
}

func (st *notesViewState) lookupImageHealth(s *shell.Shell, src, localPath string) localImageHealth {
	key := src + "|" + localPath
	st.mu.Lock()
	if cached, ok := st.uxLocked().ImageHealthCache[key]; ok && cached.Checked {
		st.mu.Unlock()
		return cached
	}
	tg := st.ensureTasksLocked()
	st.mu.Unlock()
	if !platform.IsAppRunning() {
		res := inspectLocalImageFile(src, localPath)
		st.mu.Lock()
		st.uxLocked().ImageHealthCache[key] = res
		st.mu.Unlock()
		return res
	}
	tg.Go("notes-img-probe-"+key, func(_ context.Context) {
		res := inspectLocalImageFile(src, localPath)
		st.mu.Lock()
		st.uxLocked().ImageHealthCache[key] = res
		st.mu.Unlock()
		st.wakeFromBackground(s)
	})
	return localImageHealth{ResolvedPath: src, Missing: strings.TrimSpace(src) == "", Checked: false}
}

func (st *notesViewState) relinkMediaBlockPathRPC(s *shell.Shell, noteID, blockID, newPath string) bool {
	clean := strings.TrimSpace(newPath)
	if clean == "" {
		return false
	}
	st.mu.Lock()
	st.uxLocked().ImageHealthCache = make(map[string]localImageHealth)
	var updated protocol.DocBlock
	found := false
	st.DocBlocks = note.ReplaceBlockByID(st.DocBlocks, blockID, func(b *protocol.DocBlock) protocol.DocBlock {
		cp := *b
		mk := protocol.MediaKindImage
		var capPtr *string
		var anns *[]protocol.MediaAnnotation
		if cp.Kind.Media != nil {
			mk, capPtr, anns = cp.Kind.Media.MediaKind, cp.Kind.Media.Caption, cp.Kind.Media.Annotations
		}
		cp.Kind = protocol.BlockKind{Type: protocol.BlockKindTypeMedia, Media: &protocol.BlockMedia{MediaKind: mk, Src: clean, Caption: capPtr, Annotations: anns}}
		updated, found = cp, true
		return cp
	})
	st.LastStatusMsg = "已更新图片路径: " + filepath.Base(clean)
	st.mu.Unlock()
	if found {
		_ = st.applyDocOpsRPC(s, noteID, []protocol.DocMutationOp{{Op: protocol.DocMutationOpUpdateBlock, UpdateBlock: &protocol.DocMutationUpdateBlock{Block: updated}}}, "relink media "+blockID)
	}
	st.bump(s)
	return found
}

func nearestExistingPath(path string) string {
	cur := strings.TrimPrefix(strings.TrimSpace(path), "file://")
	for cur != "" && cur != "/" && cur != "." {
		if _, err := os.Stat(cur); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return path
}

func (st *notesViewState) revealBrokenImageInFinder(s *shell.Shell, rawPath string) string {
	target := nearestExistingPath(rawPath)
	st.mu.Lock()
	st.uxLocked().LastRevealedPath = target
	st.LastStatusMsg = "已在 Finder 中定位: " + target
	st.mu.Unlock()
	if platform.IsAppRunning() && target != "" {
		_ = platform.RevealInFileManager(target)
	}
	st.bumpChrome(s)
	return target
}

func renderNotesMediaDocBlock(p components.Palette, s *shell.Shell, st *notesViewState, noteID string, cur protocol.DocBlock, beginEdit func(blockID, initialText string)) {
	src, capTxt, localPath := "", "", ""
	if cur.Kind.Media != nil {
		src = cur.Kind.Media.Src
		if cur.Kind.Media.Caption != nil {
			capTxt = *cur.Kind.Media.Caption
		}
	}
	st.mu.Lock()
	for _, att := range st.Attachments {
		if att.AssetPath == src && att.LocalPath != "" {
			localPath = att.LocalPath
			break
		}
	}
	st.mu.Unlock()
	if health := st.lookupImageHealth(s, src, localPath); health.Missing {
		renderBrokenImagePlaceholderCard(p, s, st, noteID, cur.ID, src, capTxt, health.Reason)
		return
	}
	myui.Row().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.Padding(10), style.Gap(8), style.Align(style.Center), style.Radius(components.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer)).
		OnClick(func() { beginEdit(cur.ID, capTxt) }).
		Children(func() {
			components.Icon("media", 14, p.Accent)
			myui.Text(src+" "+capTxt).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
		})
}

func renderNotesMediaFilesTabUX(p components.Palette, s *shell.Shell, st *notesViewState, noteID string) {
	st.mu.Lock()
	atts := append([]noteAttachmentItem(nil), st.Attachments...)
	st.mu.Unlock()
	if len(atts) == 0 {
		components.EmptyCard(locales.NotesNoAttachedFiles(), "", "", "", nil, p)
		return
	}
	myui.Column().Label("notes-media-files-list").Style(style.Width(style.Percent(100)), style.Gap(10)).Children(func() {
		for i, att := range atts {
			cur := att
			if health := st.lookupImageHealth(s, cur.AssetPath, cur.LocalPath); health.Missing {
				renderBrokenImagePlaceholderCard(p, s, st, noteID, fmt.Sprintf("att-%d", i), cur.LocalPath, cur.Name, health.Reason)
				continue
			}
			myui.Row().Style(style.Width(style.Percent(100)), style.Padding(10), style.Gap(8), style.Align(style.Center), style.Radius(components.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
				components.Icon("image", 14, p.Accent)
				myui.Text(cur.Name+" · "+cur.AssetPath).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.TextColor(p.Ink))
			})
		}
	})
}

func renderBrokenImagePlaceholderCard(p components.Palette, s *shell.Shell, st *notesViewState, noteID, blockID, src, caption, reason string) {
	title, reselectLbl, finderLbl := "图片文件缺失或已损坏", "重新选择路径", "在 Finder 中定位"
	if notesIsEn(s) {
		title, reselectLbl, finderLbl = "Image missing or unreadable", "Reselect path", "Reveal in Finder"
	}
	pathDisp := strings.TrimSpace(src)
	if pathDisp == "" {
		pathDisp = "(empty path)"
	}
	myui.Column().Label("notes-broken-image-"+blockID).Style(style.Width(style.Percent(100)), style.Padding(14, 16), style.Gap(10), style.Radius(components.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.LineStrong)).Children(func() {
		myui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
			myui.Box().Style(style.Width(36), style.Height(36), style.Radius(components.DefaultRadii.MD), style.Background(p.WarnSoft), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
				components.Icon("image", 18, p.WarnInk)
			})
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(500), style.TextColor(p.Ink))
				sub := reason
				if caption != "" {
					sub = caption + " · " + reason
				}
				myui.Text(sub).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
				myui.Text(nfTruncateRunes(pathDisp, 56)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Faint), style.SingleLine(true))
			})
		})
		myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			components.ActionButtonWithIcon("folder", reselectLbl, components.ButtonSecondary, p).Label("notes-broken-img-reselect-" + blockID).OnClick(func() {
				if s == nil {
					return
				}
				if res, err := s.DispatchHostOp(context.Background(), hostproto.HostOp{Op: hostproto.HostOpPickFile}); err == nil && len(res.Payload) > 0 {
					var paths []string
					if json.Unmarshal(res.Payload, &paths) == nil && len(paths) > 0 {
						st.relinkMediaBlockPathRPC(s, noteID, blockID, paths[0])
						return
					}
				}
				if platform.IsAppRunning() {
					if picked, err := platform.PickFiles(reselectLbl, false); err == nil && len(picked) > 0 && picked[0] != "" {
						st.relinkMediaBlockPathRPC(s, noteID, blockID, picked[0])
					}
				}
			})
			components.ActionButtonWithIcon("open", finderLbl, components.ButtonGhost, p).Label("notes-broken-img-reveal-" + blockID).OnClick(func() {
				st.revealBrokenImageInFinder(s, src)
			})
		})
	})
}

// --- #095: Linked Issues & Sessions Pill + Direct Jump ---

func (st *notesViewState) scheduleNoteBacklinksLoad(s *shell.Shell, noteID string) {
	if s == nil || s.Bridge == nil || noteID == "" {
		return
	}
	st.mu.Lock()
	ux := st.uxLocked()
	if ux.BacklinksRequested[noteID] {
		st.mu.Unlock()
		return
	}
	ux.BacklinksRequested[noteID] = true
	tg := st.ensureTasksLocked()
	st.mu.Unlock()
	load := func() {
		raw, err := st.callNoteRPC(s, protocol.EndpointNoteLinkList.Op(), protocol.EntityLinkListRequest{EntityKind: protocol.EntityKindNote, EntityId: noteID})
		if err != nil || len(raw) == 0 {
			return
		}
		var res protocol.EntityLinkListResult
		if json.Unmarshal(raw, &res) != nil {
			return
		}
		var items []noteBacklinkItem
		seen := make(map[string]bool)
		addLink := func(kind protocol.EntityKind, id string, title *string) {
			k := string(kind) + ":" + id
			if id == "" || seen[k] {
				return
			}
			seen[k] = true
			t := id
			if title != nil && strings.TrimSpace(*title) != "" {
				t = *title
			}
			if kind == protocol.EntityKindIssue {
				items = append(items, noteBacklinkItem{Kind: noteBacklinkIssue, ID: id, Title: t})
			} else if kind == protocol.EntityKindSession {
				items = append(items, noteBacklinkItem{Kind: noteBacklinkSession, ID: id, Title: t})
			}
		}
		for _, ln := range res.Backlinks {
			addLink(ln.SourceKind, ln.SourceId, ln.Title)
		}
		for _, ln := range res.Outgoing {
			addLink(ln.TargetKind, ln.TargetId, ln.Title)
		}
		st.mu.Lock()
		st.uxLocked().BacklinksByNoteID[noteID] = items
		st.mu.Unlock()
		if platform.IsAppRunning() {
			st.wakeFromBackground(s)
		}
	}
	if platform.IsAppRunning() {
		tg.Go("notes-backlinks-"+noteID, func(_ context.Context) { load() })
	} else {
		load()
	}
}

func (st *notesViewState) resolveNoteBacklinks(s *shell.Shell, noteID, noteTitle string) []noteBacklinkItem {
	var out []noteBacklinkItem
	seen := make(map[string]bool)
	add := func(it noteBacklinkItem) {
		k := string(it.Kind) + ":" + it.ID
		if it.ID == "" || seen[k] {
			return
		}
		seen[k] = true
		out = append(out, it)
	}
	st.mu.Lock()
	if st.ux != nil {
		for _, it := range st.ux.BacklinksByNoteID[noteID] {
			add(it)
		}
	}
	st.mu.Unlock()
	if s != nil && s.Bridge != nil {
		if board := s.Bridge.Board(); board != nil {
			for _, iss := range board.Issues {
				matched := string(iss.BodyNoteId) == noteID || (iss.AcceptanceNoteId != nil && string(*iss.AcceptanceNoteId) == noteID) ||
					(noteID != "" && strings.Contains(iss.Description, noteID)) || (noteTitle != "" && len([]rune(noteTitle)) >= 4 && strings.Contains(iss.Description, noteTitle))
				if matched {
					add(noteBacklinkItem{Kind: noteBacklinkIssue, ID: string(iss.Id), Number: iss.Number, Title: iss.Title, Status: iss.Status})
				}
			}
		}
		if sess := s.Bridge.Sessions(); sess != nil {
			for _, se := range sess.Sessions {
				if (noteID != "" && strings.Contains(se.Brief, noteID)) || (noteTitle != "" && len([]rune(noteTitle)) >= 4 && strings.Contains(se.Brief, noteTitle)) {
					add(noteBacklinkItem{Kind: noteBacklinkSession, ID: string(se.Id), Title: se.Name})
				}
			}
		}
	}
	return out
}

func (st *notesViewState) navigateToNoteBacklink(s *shell.Shell, item noteBacklinkItem) {
	st.mu.Lock()
	ux := st.uxLocked()
	ux.BacklinksOpen = false
	wb := ux.workbench
	st.mu.Unlock()
	if s == nil {
		return
	}
	if item.Kind == noteBacklinkIssue {
		if wb != nil {
			wb.mu.Lock()
			wb.SelectedIssueID = protocol.IssueId(item.ID)
			wb.mu.Unlock()
		}
		s.Navigate(string(shell.RouteBoard))
		return
	}
	if wb != nil {
		wb.mu.Lock()
		wb.SelectedSessionID = item.ID
		wb.mu.Unlock()
	}
	s.Navigate(string(shell.RouteProjects))
}

func renderNotesBacklinksPill(p components.Palette, s *shell.Shell, st *notesViewState, links []noteBacklinkItem) {
	issCount, sessCount := 0, 0
	for _, ln := range links {
		if ln.Kind == noteBacklinkIssue {
			issCount++
		} else {
			sessCount++
		}
	}
	var label string
	if notesIsEn(s) {
		switch {
		case issCount > 0 && sessCount > 0:
			label = fmt.Sprintf("Cited by %d issues, %d chats", issCount, sessCount)
		case issCount > 0:
			label = fmt.Sprintf("Cited by %d issues", issCount)
		default:
			label = fmt.Sprintf("Cited by %d chats", sessCount)
		}
	} else {
		switch {
		case issCount > 0 && sessCount > 0:
			label = fmt.Sprintf("被 %d 个工单 · %d 个对话引用", issCount, sessCount)
		case issCount > 0:
			label = fmt.Sprintf("被 %d 个工单引用", issCount)
		default:
			label = fmt.Sprintf("被 %d 个对话引用", sessCount)
		}
	}
	myui.ButtonBase().Label("notes-backlinks-pill").
		Style(style.Direction(style.Horizontal), style.Height(24), style.PaddingX(8), style.Gap(5), style.Align(style.Center), style.Radius(components.DefaultRadii.MD), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer), style.NoShrink(true)).
		OnClick(func() {
			if len(links) == 1 {
				st.navigateToNoteBacklink(s, links[0])
				return
			}
			st.mu.Lock()
			st.uxLocked().BacklinksOpen = !st.uxLocked().BacklinksOpen
			st.MoreMenuOpen = false
			st.mu.Unlock()
			st.bumpChrome(s)
		}).
		Children(func() {
			components.Icon("link", 11.5, p.Accent)
			myui.Text(label).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Ink), style.SingleLine(true))
		})
}

func renderNotesBacklinksPopover(p components.Palette, s *shell.Shell, st *notesViewState, activeEntry noteEntry) {
	links := st.resolveNoteBacklinks(s, activeEntry.ID, activeEntry.Title)
	if len(links) == 0 {
		return
	}
	myui.Row().Label("notes-backlinks-popover").Style(style.Padding(8, 16), style.Gap(6), style.Wrap(true), style.Align(style.Center), style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line), style.NoShrink(true)).Children(func() {
		for i, ln := range links {
			cur := ln
			ic, pfx := "issues", "#"
			if cur.Kind == noteBacklinkSession {
				ic, pfx = "chat", ""
			} else if cur.Number > 0 {
				pfx = fmt.Sprintf("#%d ", cur.Number)
			}
			components.ActionButtonWithIcon(ic, pfx+nfTruncateRunes(cur.Title, 28), components.ButtonSecondary, p).
				Label(fmt.Sprintf("notes-backlink-item-%d", i)).
				OnClick(func() { st.navigateToNoteBacklink(s, cur) })
		}
	})
}

// --- #107: Dispatch Note Paragraph to Project Assistant + Share Card Studio ---

func (st *notesViewState) activeNoteExcerpt() string {
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.DocBlocks) > 0 {
		var parts []string
		for _, b := range st.DocBlocks {
			if t := strings.TrimSpace(docBlockPlainText(b)); t != "" {
				parts = append(parts, t)
			}
			if len(parts) >= 3 {
				break
			}
		}
		if len(parts) > 0 {
			return strings.Join(parts, "\n\n")
		}
	}
	return strings.TrimSpace(st.currentMarkdownLocked())
}

func openNotesShareCardStudio(s *shell.Shell, noteTitle, text string) {
	if s == nil {
		return
	}
	body := strings.TrimSpace(text)
	if body == "" {
		body = strings.TrimSpace(noteTitle)
	}
	openShareCardStudio(s, ShareCardConfig{Text: body, SourceLabel: strings.TrimSpace(noteTitle), AuthorLabel: "Notes", Timestamp: time.Now().Format("2006.01.02 15:04")})
}

func dispatchNoteParagraphToProjectAgent(w *Workbench, s *shell.Shell, noteTitle, paragraph string) string {
	clean := strings.TrimSpace(paragraph)
	if clean == "" {
		return ""
	}
	prompt := fmt.Sprintf("请根据笔记「%s」中的以下需求段落执行：\n\n%s", noteTitle, clean)
	if notesIsEn(s) {
		prompt = fmt.Sprintf("Execute based on note \"%s\":\n\n%s", noteTitle, clean)
	}
	if w != nil {
		if pst := projectsStateFor(w); pst != nil {
			pst.mu.Lock()
			if pst.ChatDraft != nil {
				pst.ChatDraft.Set(prompt)
			}
			if pst.DraftBySessionID != nil && pst.lastDraftSessionKey != "" {
				pst.DraftBySessionID[pst.lastDraftSessionKey] = prompt
			}
			pst.mu.Unlock()
		}
	}
	if s != nil {
		if s.Toasts != nil {
			tTitle := "已派发给项目助手"
			if notesIsEn(s) {
				tTitle = "Sent to Project Assistant"
			}
			s.Toasts.Push(time.Now(), tTitle, nfTruncateRunes(clean, 48), components.TagToneOk, 3*time.Second)
		}
		s.Navigate(string(shell.RouteProjects))
	}
	return prompt
}

func attachNotesBlockContextMenu(el myui.Element, s *shell.Shell, st *notesViewState, fallbackText string) {
	if s == nil || st == nil {
		return
	}
	el.ContextMenu(func(m *myui.Menu) {
		m.EditItems()
		m.Separator()
		agentLbl := "发送给当前项目助手执行"
		if notesIsEn(s) {
			agentLbl = "Send to Project Assistant to Execute"
		}
		m.Item(agentLbl).OnClick(func() {
			txt := extractSelectedText(el)
			if txt == "" {
				txt = fallbackText
			}
			st.mu.Lock()
			wb, title := st.uxLocked().workbench, st.selectedEntryLocked().Title
			st.mu.Unlock()
			dispatchNoteParagraphToProjectAgent(wb, s, title, txt)
		})
		m.Item(shareMenuLabel(s)).OnClick(func() {
			txt := extractSelectedText(el)
			if txt == "" {
				txt = fallbackText
			}
			st.mu.Lock()
			title := st.selectedEntryLocked().Title
			st.mu.Unlock()
			openNotesShareCardStudio(s, title, txt)
		})
	})
}

func renderNotesBlockIntentButtons(p components.Palette, s *shell.Shell, st *notesViewState, blockID string) {
	agentLbl, shareLbl := "派发给助手", "分享卡片"
	if notesIsEn(s) {
		agentLbl, shareLbl = "Send to Agent", "Share Card"
	}
	resolveText := func() (*Workbench, string, string) {
		txt := strings.TrimSpace(st.EditDraft.Peek())
		st.mu.Lock()
		wb, title := st.uxLocked().workbench, st.selectedEntryLocked().Title
		if txt == "" {
			if blk := note.FindBlock(st.DocBlocks, blockID); blk != nil {
				txt = docBlockPlainText(*blk)
			}
		}
		st.BlockActionsOpen = false
		st.mu.Unlock()
		return wb, title, txt
	}
	components.ActionButtonWithIcon("send", agentLbl, components.ButtonGhost, p).Label("notes-block-send-agent-" + blockID).OnClick(func() {
		wb, title, txt := resolveText()
		dispatchNoteParagraphToProjectAgent(wb, s, title, txt)
	})
	components.ActionButtonWithIcon("open", shareLbl, components.ButtonGhost, p).Label("notes-block-share-card-" + blockID).OnClick(func() {
		_, title, txt := resolveText()
		openNotesShareCardStudio(s, title, txt)
	})
}
