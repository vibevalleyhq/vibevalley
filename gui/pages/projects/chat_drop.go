package projects

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// MaxDropAttachmentBytes caps inline attachment uploads for dropped images and documents (10 MiB).
// Dropped files exceeding this threshold skip byte reading/uploading and insert only an @path reference.
const MaxDropAttachmentBytes int64 = 10 << 20

// DroppedPathKind classifies how a dropped filesystem or workspace path enters ChatUI.
type DroppedPathKind uint8

const (
	DroppedKindInvalid DroppedPathKind = iota
	DroppedKindFolder
	DroppedKindFile
	DroppedKindLargeFile
	DroppedKindImage
	DroppedKindDocument
)

// DroppedPathPlan describes the resolved drop disposition for one dropped path.
type DroppedPathPlan struct {
	Kind    DroppedPathKind
	AbsPath string
	RefPath string
	Name    string
	Token   string
	Size    int64
	Err     error
}

// ClassifyDroppedPath inspects rawPath with O(1) os.Stat (zero file content reads) and classifies it into:
//   - Folder        -> @dir/ path mention
//   - LargeFile     -> @file path mention (size > MaxDropAttachmentBytes)
//   - Image         -> inline multimodal image attachment upload (<= MaxDropAttachmentBytes)
//   - Document      -> dedicated document attachment upload (<= MaxDropAttachmentBytes)
//   - Regular File  -> @file path mention
func ClassifyDroppedPath(rawPath, workspaceRoot string) DroppedPathPlan {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return DroppedPathPlan{Kind: DroppedKindInvalid}
	}
	dirHint := strings.HasSuffix(trimmed, "/") || strings.HasSuffix(trimmed, `\`)
	cleanRaw := strings.TrimRight(trimmed, `/\`)
	if cleanRaw == "" && strings.HasPrefix(trimmed, "/") {
		cleanRaw = "/"
	}

	absPath := cleanRaw
	isRelInput := !filepath.IsAbs(cleanRaw)
	if isRelInput && strings.TrimSpace(workspaceRoot) != "" {
		absPath = filepath.Join(workspaceRoot, filepath.FromSlash(cleanRaw))
	}
	absPath = filepath.Clean(absPath)
	refPath := resolveWorkspaceRefPath(absPath, cleanRaw, isRelInput, workspaceRoot)
	baseName := filepath.Base(absPath)

	info, statErr := os.Stat(absPath)
	if statErr != nil {
		// Allow dragging virtual/in-memory workspace tree nodes in headless workspaces without disk files.
		if isRelInput && errors.Is(statErr, os.ErrNotExist) {
			if dirHint {
				return DroppedPathPlan{
					Kind:    DroppedKindFolder,
					AbsPath: absPath,
					RefPath: refPath,
					Name:    baseName,
					Token:   chat.FormatPathMention(refPath, true),
				}
			}
			if !chat.IsImageFilename(baseName) && !chat.IsDocumentFilename(baseName) {
				return DroppedPathPlan{
					Kind:    DroppedKindFile,
					AbsPath: absPath,
					RefPath: refPath,
					Name:    baseName,
					Token:   chat.FormatPathMention(refPath, false),
				}
			}
		}
		return DroppedPathPlan{
			Kind:    DroppedKindInvalid,
			AbsPath: absPath,
			RefPath: refPath,
			Name:    baseName,
			Err:     statErr,
		}
	}

	if info.IsDir() {
		return DroppedPathPlan{
			Kind:    DroppedKindFolder,
			AbsPath: absPath,
			RefPath: refPath,
			Name:    baseName,
			Token:   chat.FormatPathMention(refPath, true),
		}
	}
	if !info.Mode().IsRegular() {
		return DroppedPathPlan{
			Kind:    DroppedKindInvalid,
			AbsPath: absPath,
			RefPath: refPath,
			Name:    baseName,
			Err:     fmt.Errorf("%s: unsupported special file", baseName),
		}
	}

	size := info.Size()
	if size > MaxDropAttachmentBytes {
		return DroppedPathPlan{
			Kind:    DroppedKindLargeFile,
			AbsPath: absPath,
			RefPath: refPath,
			Name:    baseName,
			Token:   chat.FormatPathMention(refPath, false),
			Size:    size,
		}
	}

	if size > 0 {
		if chat.IsImageFilename(baseName) {
			return DroppedPathPlan{
				Kind:    DroppedKindImage,
				AbsPath: absPath,
				RefPath: refPath,
				Name:    baseName,
				Size:    size,
			}
		}
		if chat.IsDocumentFilename(baseName) {
			return DroppedPathPlan{
				Kind:    DroppedKindDocument,
				AbsPath: absPath,
				RefPath: refPath,
				Name:    baseName,
				Size:    size,
			}
		}
	}

	return DroppedPathPlan{
		Kind:    DroppedKindFile,
		AbsPath: absPath,
		RefPath: refPath,
		Name:    baseName,
		Token:   chat.FormatPathMention(refPath, false),
		Size:    size,
	}
}

func resolveWorkspaceRefPath(absPath, cleanRaw string, isRelInput bool, workspaceRoot string) string {
	root := strings.TrimSpace(workspaceRoot)
	if root != "" {
		normRoot := normalizeWorktreeComparePath(root)
		normAbs := normalizeWorktreeComparePath(absPath)
		if rel, err := filepath.Rel(normRoot, normAbs); err == nil {
			slashRel := filepath.ToSlash(rel)
			if slashRel != "." && slashRel != ".." && !strings.HasPrefix(slashRel, "../") {
				return slashRel
			}
		}
	}
	if isRelInput {
		return filepath.ToSlash(cleanRaw)
	}
	return filepath.ToSlash(absPath)
}

func detectDroppedMimeType(name string, raw []byte) string {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(name)))
	switch ext {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	case ".avif":
		return "image/avif"
	case ".bmp":
		return "image/bmp"
	case ".ico":
		return "image/x-icon"
	case ".tif", ".tiff":
		return "image/tiff"
	case ".heic":
		return "image/heic"
	case ".pdf":
		return "application/pdf"
	case ".doc":
		return "application/msword"
	case ".docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case ".xls":
		return "application/vnd.ms-excel"
	case ".xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case ".ppt":
		return "application/vnd.ms-powerpoint"
	case ".pptx":
		return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	case ".md", ".markdown":
		return "text/markdown"
	case ".csv":
		return "text/csv"
	case ".tsv":
		return "text/tab-separated-values"
	case ".txt":
		return "text/plain"
	case ".rtf":
		return "application/rtf"
	case ".epub":
		return "application/epub+zip"
	}
	if ext != "" {
		if byExt := mime.TypeByExtension(ext); byExt != "" {
			if semi := strings.IndexByte(byExt, ';'); semi > 0 {
				byExt = strings.TrimSpace(byExt[:semi])
			}
			return byExt
		}
	}
	if len(raw) > 0 {
		sniffed := http.DetectContentType(raw)
		if semi := strings.IndexByte(sniffed, ';'); semi > 0 {
			sniffed = strings.TrimSpace(sniffed[:semi])
		}
		if sniffed != "" {
			return sniffed
		}
	}
	return "application/octet-stream"
}

func (pg *Page) activeDropWorkspaceTargetLocked() (workspaceRoot string, targetKey SessionUIKey) {
	repo := pg.activeRepoLocked()
	var sid string
	if repo != nil {
		workspaceRoot = repo.ActiveWorktree
		if workspaceRoot == "" {
			workspaceRoot = repo.Path
		}
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
			if cwd := strings.TrimSpace(sw.CWD()); cwd != "" {
				workspaceRoot = cwd
			}
		}
	}
	targetKey = pg.ActiveSessionUIKey
	if targetKey.IsEmpty() {
		targetKey = pg.sessionKeyForRepoSessionLocked(repo, sid)
	}
	return workspaceRoot, targetKey
}

type uploadedDropAttachment struct {
	id       string
	name     string
	mimeType string
	raw      []byte
}

// HandleChatDroppedPaths processes files and folders dropped onto the ChatUI feed or composer.
// Disk stat, byte reads for <=10MiB images/documents, and attachment RPCs run via s.RunBackground off the UI thread.
func (pg *Page) HandleChatDroppedPaths(s *shell.Shell, paths []string) {
	if pg == nil || len(paths) == 0 {
		return
	}
	deduped := make([]string, 0, len(paths))
	seen := make(map[string]bool, len(paths))
	for _, raw := range paths {
		p := strings.TrimSpace(raw)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		deduped = append(deduped, p)
	}
	if len(deduped) == 0 {
		return
	}

	pg.mu.Lock()
	workspaceRoot, targetKey := pg.activeDropWorkspaceTargetLocked()
	pg.mu.Unlock()
	zh := s != nil && s.Locale == protocol.LocaleZh

	runWork := func(ctx context.Context) {
		var (
			tokens     []string
			uploaded   []uploadedDropAttachment
			largeNames []string
			firstErr   string
		)
		type uploadResp struct {
			ID string `json:"id"`
		}

		for _, rawPath := range deduped {
			if ctx.Err() != nil {
				return
			}
			plan := ClassifyDroppedPath(rawPath, workspaceRoot)
			switch plan.Kind {
			case DroppedKindFolder, DroppedKindFile:
				if plan.Token != "" {
					tokens = append(tokens, plan.Token)
				}
			case DroppedKindLargeFile:
				if plan.Token != "" {
					tokens = append(tokens, plan.Token)
				}
				largeNames = append(largeNames, fmt.Sprintf("%s (%s)", plan.Name, design.FormatHumanBytes(plan.Size)))
			case DroppedKindImage, DroppedKindDocument:
				if s == nil || s.Bridge == nil {
					// Offline/bridge-less fallback: still reference by path so nothing is lost.
					if tok := chat.FormatPathMention(plan.RefPath, false); tok != "" {
						tokens = append(tokens, tok)
					}
					continue
				}
				raw, err := os.ReadFile(plan.AbsPath)
				if err != nil {
					if firstErr == "" {
						firstErr = err.Error()
					}
					continue
				}
				if int64(len(raw)) > MaxDropAttachmentBytes {
					if tok := chat.FormatPathMention(plan.RefPath, false); tok != "" {
						tokens = append(tokens, tok)
					}
					largeNames = append(largeNames, fmt.Sprintf("%s (%s)", plan.Name, design.FormatHumanBytes(int64(len(raw)))))
					continue
				}
				mimeType := detectDroppedMimeType(plan.Name, raw)
				rpcCtx, cancel := serverCallTimeout()
				att, callErr := shell.CallServer[uploadResp](rpcCtx, s, protocol.EndpointAttachmentCreate, protocol.AttachmentUpload{
					Name: plan.Name,
					Type: mimeType,
					Data: base64.StdEncoding.EncodeToString(raw),
				})
				cancel()
				if callErr != nil {
					if firstErr == "" {
						firstErr = callErr.Error()
					}
					continue
				}
				if att.ID != "" {
					uploaded = append(uploaded, uploadedDropAttachment{
						id:       att.ID,
						name:     plan.Name,
						mimeType: mimeType,
						raw:      raw,
					})
				}
			case DroppedKindInvalid:
				if plan.Err != nil && firstErr == "" {
					firstErr = plan.Err.Error()
				}
			}
		}

		applyOnMain := func() {
			pg.applyDroppedResultsOnMain(s, targetKey, tokens, uploaded, largeNames, firstErr, zh)
		}
		if s != nil {
			s.UpdateOnMain(applyOnMain)
		} else {
			applyOnMain()
		}
	}

	if s != nil {
		s.RunBackground("chat-drop-paths", runWork)
	} else {
		runWork(context.Background())
	}
}

func (pg *Page) applyDroppedResultsOnMain(
	s *shell.Shell,
	targetKey SessionUIKey,
	tokens []string,
	uploaded []uploadedDropAttachment,
	largeNames []string,
	firstErr string,
	zh bool,
) {
	if len(tokens) == 0 && len(uploaded) == 0 && firstErr == "" {
		return
	}

	pg.mu.Lock()
	activeKey := pg.ActiveSessionUIKey
	if activeKey.IsEmpty() {
		activeKey = pg.activeSessionKeyLocked()
	}
	isCurrentTarget := targetKey.IsEmpty() || activeKey.IsEmpty() || activeKey == targetKey
	pg.ensureSessionUIMapLocked()

	for _, up := range uploaded {
		if isCurrentTarget {
			pg.PendingAttachments = append(pg.PendingAttachments, up.id)
			pg.PendingAttachNames = append(pg.PendingAttachNames, up.name)
		}
		if !targetKey.IsEmpty() {
			ui := pg.SessionUI[targetKey]
			if ui == nil {
				ui = pg.defaultSessionUILocked("")
				pg.SessionUI[targetKey] = ui
			}
			ui.PendingAttachments = append(ui.PendingAttachments, up.id)
			ui.PendingAttachNames = append(ui.PendingAttachNames, up.name)
		}
		pg.cacheAttachmentImageLocked(up.id, up.name, up.mimeType, up.raw)
	}

	var inputEl = pg.ux.ComposerInputRef
	if !isCurrentTarget && len(tokens) > 0 && !targetKey.IsEmpty() {
		ui := pg.SessionUI[targetKey]
		if ui == nil {
			ui = pg.defaultSessionUILocked("")
			pg.SessionUI[targetKey] = ui
		}
		ui.Draft = chat.AppendPathMentions(ui.Draft, tokens)
	}

	switch {
	case firstErr != "" && len(tokens) == 0 && len(uploaded) == 0:
		pg.SessionStatusNotice = firstErr
	case len(largeNames) > 0:
		joined := strings.Join(largeNames, ", ")
		if zh {
			pg.SessionStatusNotice = "大文件已按路径引用: " + joined
		} else {
			pg.SessionStatusNotice = "Large file linked by path: " + joined
		}
	case len(uploaded) > 0:
		last := uploaded[len(uploaded)-1].name
		if len(uploaded) == 1 {
			pg.SessionStatusNotice = fmt.Sprintf("%s: %s", locales.ProjectsAttached(), last)
		} else {
			pg.SessionStatusNotice = fmt.Sprintf("%s: %s (+%d)", locales.ProjectsAttached(), last, len(uploaded)-1)
		}
	}
	if len(tokens) > 0 {
		pg.ux.CompactedSessionID = ""
	}
	pg.mu.Unlock()

	if isCurrentTarget && len(tokens) > 0 {
		nextDraft := chat.AppendPathMentions(pg.ChatDraft.Peek(), tokens)
		if inputEl != nil && inputEl.Valid() {
			chat.SetComposerText(inputEl, nextDraft)
		} else {
			pg.ChatDraft.Set(nextDraft)
		}
		pg.recordActiveDraftChanged(s, nextDraft)
	} else if isCurrentTarget {
		pg.focusComposerInput()
	}

	pg.schedulePersistProjectsState(s)
	pg.bumpDomains(s, DomainComposer)
}

// HandlePastedClipboardImages stages raw clipboard images (screenshots, browser Copy Image)
// into server attachments (<=10MiB) or a local temporary staging file (>10MiB / offline) off the UI thread.
func (pg *Page) HandlePastedClipboardImages(s *shell.Shell, imgs []platform.PastedImage) {
	if pg == nil || len(imgs) == 0 {
		return
	}
	pg.mu.Lock()
	_, targetKey := pg.activeDropWorkspaceTargetLocked()
	pg.mu.Unlock()
	zh := s != nil && s.Locale == protocol.LocaleZh

	runWork := func(ctx context.Context) {
		var (
			tokens     []string
			uploaded   []uploadedDropAttachment
			largeNames []string
			firstErr   string
		)
		type uploadResp struct {
			ID string `json:"id"`
		}

		for _, img := range imgs {
			if ctx.Err() != nil {
				return
			}
			if len(img.Data) == 0 {
				continue
			}
			name := strings.TrimSpace(img.Name)
			if name == "" {
				name = "pasted-image.png"
			}
			mimeType := strings.TrimSpace(img.Mime)
			if mimeType == "" {
				mimeType = detectDroppedMimeType(name, img.Data)
			}
			if int64(len(img.Data)) > MaxDropAttachmentBytes || s == nil || s.Bridge == nil {
				savedPath, err := platform.SaveClipboardTempImage(name, img.Data)
				if err != nil {
					if firstErr == "" {
						firstErr = err.Error()
					}
					continue
				}
				if tok := chat.FormatPathMention(filepath.ToSlash(savedPath), false); tok != "" {
					tokens = append(tokens, tok)
				}
				if int64(len(img.Data)) > MaxDropAttachmentBytes {
					largeNames = append(largeNames, fmt.Sprintf("%s (%s)", filepath.Base(savedPath), design.FormatHumanBytes(int64(len(img.Data)))))
				}
				continue
			}
			rpcCtx, cancel := serverCallTimeout()
			att, callErr := shell.CallServer[uploadResp](rpcCtx, s, protocol.EndpointAttachmentCreate, protocol.AttachmentUpload{
				Name: name,
				Type: mimeType,
				Data: base64.StdEncoding.EncodeToString(img.Data),
			})
			cancel()
			if callErr != nil {
				if savedPath, err := platform.SaveClipboardTempImage(name, img.Data); err == nil {
					if tok := chat.FormatPathMention(filepath.ToSlash(savedPath), false); tok != "" {
						tokens = append(tokens, tok)
					}
				} else if firstErr == "" {
					firstErr = callErr.Error()
				}
				continue
			}
			if att.ID != "" {
				uploaded = append(uploaded, uploadedDropAttachment{
					id:       att.ID,
					name:     name,
					mimeType: mimeType,
					raw:      img.Data,
				})
			}
		}

		applyOnMain := func() {
			pg.applyDroppedResultsOnMain(s, targetKey, tokens, uploaded, largeNames, firstErr, zh)
		}
		if s != nil {
			s.UpdateOnMain(applyOnMain)
		} else {
			applyOnMain()
		}
	}

	if s != nil {
		s.RunBackground("chat-paste-images", runWork)
	} else {
		runWork(context.Background())
	}
}

func (pg *Page) handleEmptyStateDroppedPaths(s *shell.Shell, files []string) {
	if pg == nil || s == nil || s.Disconnected() || len(files) == 0 {
		return
	}
	for _, fp := range files {
		clean := filepath.Clean(strings.TrimSpace(fp))
		if clean == "" {
			continue
		}
		if info, err := os.Stat(clean); err == nil && info.IsDir() {
			pg.MountPathInput.Set(clean)
			pg.showMountForm(s)
			return
		}
	}
}
