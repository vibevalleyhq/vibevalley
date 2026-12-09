package views

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/desktop/workspace"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

func (st *projectsViewState) closeWorkspaceSessionRPC(s *shell.Shell, repo *projectRepoEntry, tabID workspace.TabID, sessionID string) {
	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionCloseWorkspace.Op(), protocol.SessionCloseWorkspaceInput{Id: sessionID}); err != nil {
			s.NotifyError(locales.AgentsCloseWorkspace(), err)
			return
		}
	}
	var nextSID, nextRT, nextDraft, nextFile string
	switched := false
	st.mu.Lock()
	if sessionID != "" && st.SessionUI != nil {
		if closedUI := st.SessionUI["sess:"+sessionID]; closedUI != nil {
			for _, rt := range closedUI.RightTerminals {
				st.closePTYLocked(rt.TermID)
			}
		}
		delete(st.SessionUI, "sess:"+sessionID)
	}
	if st.StreamSessionID == sessionID && st.StreamCancel != nil {
		st.StreamCancel()
		st.StreamCancel = nil
		st.StreamSessionID = ""
	}
	if repo != nil {
		closed := repo.Layout.CloseTab(tabID)
		for _, ct := range closed {
			if ct.Kind.Kind == workspace.PaneTerminal && ct.Kind.TerminalID != "" {
				st.closePTYLocked(ct.Kind.TerminalID)
			}
		}
		if len(repo.Layout.Sessions) == 0 {
			repo.Layout.OpenChatSession("", st.defaultSessionUILocked("").ActiveRuntime, repo.Path, new("Antigravity"))
		}
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			nextSID = sw.SessionID()
			nextRT = sw.Chat.Kind.Runtime
		}
		targetKey := st.sessionKeyForRepoSessionLocked(repo, nextSID)
		if st.ActiveSessionUIKey == "sess:"+sessionID || st.ActiveRepoID == repo.ID {
			nextDraft, nextFile = st.restoreSessionUILocked(targetKey, nextRT)
			switched = true
		}
	}
	st.mu.Unlock()
	if switched {
		st.setWorkbenchSelectedSessionID(nextSID)
		if st.ChatDraft != nil {
			st.ChatDraft.Set(nextDraft)
		}
		if st.SelectedFileID != nil {
			st.SelectedFileID.Set(nextFile)
		}
	}
	st.bump(s)
}

func (st *projectsViewState) sendSessionPromptRPC(s *shell.Shell, repo *projectRepoEntry, text string) {
	st.sendSessionPromptWithAttachmentsRPC(s, repo, text, nil, true)
}

func (st *projectsViewState) sendSessionPromptWithAttachmentsRPC(s *shell.Shell, repo *projectRepoEntry, text string, extraAttachments []string, consumeComposer bool) {
	st.sendSessionPromptToSessionRPC(s, repo, "", text, extraAttachments, consumeComposer)
}

func (st *projectsViewState) sendSessionPromptToSessionRPC(s *shell.Shell, repo *projectRepoEntry, targetSID string, text string, extraAttachments []string, consumeComposer bool) {
	clean := strings.TrimSpace(text)
	if repo == nil {
		return
	}
	st.mu.Lock()
	sid := strings.TrimSpace(targetSID)
	if sid == "" {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
	}
	targetKey := st.sessionKeyForRepoSessionLocked(repo, sid)
	var attachments []string
	var attachNames []string
	if consumeComposer {
		srcA, srcN := st.PendingAttachments, st.PendingAttachNames
		if st.ActiveSessionUIKey != "" && st.ActiveSessionUIKey != targetKey {
			if ui := st.SessionUI[targetKey]; ui != nil {
				srcA, srcN = ui.PendingAttachments, ui.PendingAttachNames
			} else {
				srcA, srcN = nil, nil
			}
		}
		attachments, attachNames = append([]string(nil), srcA...), append([]string(nil), srcN...)
	}
	if len(extraAttachments) > 0 {
		attachments = append(attachments, extraAttachments...)
	}
	if clean == "" && len(attachments) == 0 {
		st.mu.Unlock()
		return
	}
	st.mu.Unlock()

	if sid == "" {
		sid = st.openWorkspaceSessionRPC(s, repo, "")
		st.mu.Lock()
		targetKey = st.sessionKeyForRepoSessionLocked(repo, sid)
		st.mu.Unlock()
	}

	req := protocol.SessionSendInput{Id: sid, Text: clean, SendKey: new(fmt.Sprintf("send-%d", time.Now().UnixNano()))}
	if len(attachments) > 0 {
		req.Attachments = &attachments
	}
	var ctxFiles []protocol.SessionContextFile
	for _, part := range ExtractDraftParts(clean) {
		if part.Kind == "file" && strings.TrimSpace(part.Label) != "" {
			ctxFiles = append(ctxFiles, protocol.SessionContextFile{Path: strings.TrimSpace(part.Label)})
		}
	}
	if len(ctxFiles) > 0 {
		req.ContextFiles = &ctxFiles
	}
	clearComposerForTargetLocked := func() {
		if ui := st.SessionUI[targetKey]; ui != nil {
			ui.PendingAttachments, ui.PendingAttachNames, ui.EditingSeq, ui.EditingPreview, ui.Draft = nil, nil, 0, "", ""
		}
		if st.ActiveSessionUIKey == "" || st.ActiveSessionUIKey == targetKey {
			st.PendingAttachments, st.PendingAttachNames, st.EditingSeq, st.EditingPreview = nil, nil, 0, ""
		}
	}
	sendOK := true
	stillActiveTarget := false
	optID := ""
	if s != nil && s.Bridge != nil {
		optID = pushOptimisticUserMessage(st, sid, *req.SendKey, clean, attachments)
		st.bump(s)
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSend.Op(), req); err != nil {
			sendOK = false
			markOptimisticUserMessageFailed(st, sid, optID, err.Error())
			st.mu.Lock()
			st.SessionStatusNotice = err.Error()
			st.SessionWorking[sid] = false
			st.mu.Unlock()
		} else {
			st.mu.Lock()
			st.SessionWorking[sid] = true
			if consumeComposer {
				clearComposerForTargetLocked()
			}
			stillActiveTarget = st.ActiveSessionUIKey == "" || st.ActiveSessionUIKey == targetKey
			st.mu.Unlock()
			st.loadSessionEventsRPC(s, sid)
			st.ensureStreamPoller(s, sid)
		}
	} else if consumeComposer {
		st.mu.Lock()
		clearComposerForTargetLocked()
		stillActiveTarget = st.ActiveSessionUIKey == "" || st.ActiveSessionUIKey == targetKey
		st.mu.Unlock()
	}
	_ = attachNames
	if sendOK && consumeComposer && stillActiveTarget {
		st.ChatDraft.Set("")
	}
	st.bump(s)
}

func (st *projectsViewState) stopSessionRPC(s *shell.Shell, sessionID string) {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	_, err := s.Bridge.Call(ctx, protocol.EndpointSessionStop.Op(), protocol.SessionStopInput{Id: sessionID})
	st.mu.Lock()
	st.SessionWorking[sessionID] = false
	if err != nil {
		st.SessionStatusNotice = err.Error()
	} else {
		st.SessionStatusNotice = locales.ProjectsStopRequested()
	}
	sameStream := st.StreamSessionID == sessionID
	st.mu.Unlock()
	if sameStream {
		st.stopStreamPoller()
	}
	st.bump(s)
}

func sessionEventsSignature(events []protocol.SessionEvent) string {
	if len(events) == 0 {
		return "0"
	}
	var h uint64 = 14695981039346656037
	mix := func(v uint64) {
		h ^= v
		h *= 1099511628211
	}
	for _, ev := range events {
		mix(uint64(ev.Seq))
		mix(uint64(ev.Revision))
		mix(uint64(len(ev.Text)))
		if ev.Output != nil {
			mix(uint64(len(*ev.Output)))
		}
		if ev.Ok != nil {
			if *ev.Ok {
				mix(2)
			} else {
				mix(1)
			}
		} else {
			mix(3)
		}
	}
	last := events[len(events)-1]
	return fmt.Sprintf("%d:%d:%x:%s", len(events), last.Seq, h, last.Type)
}

func sessionEndedByEvents(events []protocol.SessionEvent) bool {
	if len(events) == 0 {
		return false
	}
	last := events[len(events)-1]
	return last.Type == protocol.SessionEventTypeRunEnd || last.Type == protocol.SessionEventTypeRunError
}

func (st *projectsViewState) fetchSessionEventsAndWake(s *shell.Shell, sessionID string) (ended bool, callErr bool) {
	defer func() {
		if sessionID != "" {
			st.mu.Lock()
			delete(st.SessionEventsLoading, sessionID)
			st.mu.Unlock()
		}
	}()
	if s == nil || s.Bridge == nil || sessionID == "" {
		return false, true
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	limit := int64(200)
	reply, err := s.Bridge.Call(ctx, protocol.EndpointSessionEventList.Op(), protocol.SessionEventListInput{
		Id:    sessionID,
		Limit: &limit,
	})
	if err != nil {
		return false, true
	}
	if len(reply.Payload) == 0 {
		st.mu.Lock()
		firstLoad := st.markSessionEventsLoadedLocked(sessionID)
		st.mu.Unlock()
		if firstLoad {
			st.wakeFromBackground(s)
		}
		return false, false
	}
	var page protocol.SessionEventPage
	if json.Unmarshal(reply.Payload, &page) != nil {
		return false, false
	}
	if len(page.Events) == 0 {
		st.mu.Lock()
		firstLoad := st.markSessionEventsLoadedLocked(sessionID)
		st.mu.Unlock()
		if firstLoad {
			st.wakeFromBackground(s)
		}
		return false, false
	}
	ended = sessionEndedByEvents(page.Events)
	st.mu.Lock()
	firstLoad := st.markSessionEventsLoadedLocked(sessionID)
	prevSig := sessionEventsSignature(st.SessionEvents[sessionID])
	nextSig := sessionEventsSignature(page.Events)
	changed := prevSig != nextSig
	if changed {
		// Preserve any older prepended history events beyond the 200-event tail window.
		existing := st.SessionEvents[sessionID]
		if len(existing) > 0 && len(page.Events) > 0 && existing[0].Seq < page.Events[0].Seq {
			firstTail := page.Events[0].Seq
			prefix := make([]protocol.SessionEvent, 0, len(existing))
			for _, ev := range existing {
				if ev.Seq < firstTail {
					prefix = append(prefix, ev)
				}
			}
			st.SessionEvents[sessionID] = append(prefix, page.Events...)
		} else {
			st.SessionEvents[sessionID] = page.Events
			st.SessionHasMore[sessionID] = page.HasMore
			if page.OldestSeq != nil && *page.OldestSeq > 0 {
				st.SessionOldestSeq[sessionID] = *page.OldestSeq
			} else if len(page.Events) > 0 {
				st.SessionOldestSeq[sessionID] = page.Events[0].Seq
			}
		}
	}
	var nextQueued string
	var targetRepo *projectRepoEntry
	if ended {
		st.SessionWorking[sessionID] = false
		sessKey := "sess:" + sessionID
		activeKey := st.ActiveSessionUIKey
		if activeKey == "" {
			activeKey = st.activeSessionKeyLocked()
		}
		if activeKey == sessKey && len(st.QueuedPrompts) > 0 {
			nextQueued = st.QueuedPrompts[0]
			st.QueuedPrompts = st.QueuedPrompts[1:]
			if ui := st.SessionUI[sessKey]; ui != nil {
				ui.QueuedPrompts = append([]string(nil), st.QueuedPrompts...)
			}
			targetRepo = st.repoForSessionLocked(sessionID)
		} else if ui := st.SessionUI[sessKey]; ui != nil && len(ui.QueuedPrompts) > 0 {
			nextQueued = ui.QueuedPrompts[0]
			ui.QueuedPrompts = ui.QueuedPrompts[1:]
			targetRepo = st.repoForSessionLocked(sessionID)
		}
	}
	st.mu.Unlock()
	reconcileOptimisticMessages(st, sessionID, page.Events)
	if nextQueued != "" && targetRepo != nil {
		st.runBackgroundTask("chat-queue-drain-"+sessionID, func(context.Context) {
			st.sendSessionPromptToSessionRPC(s, targetRepo, sessionID, nextQueued, nil, false)
		})
	}
	if changed || ended || firstLoad {
		st.wakeFromBackground(s)
	}
	return ended, false
}

func (st *projectsViewState) ensureStreamPoller(s *shell.Shell, sessionID string) {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	st.mu.Lock()
	if st.StreamSessionID == sessionID && st.StreamCancel != nil {
		st.mu.Unlock()
		return
	}
	if st.StreamCancel != nil {
		st.StreamCancel()
		st.StreamCancel = nil
	}
	if st.StreamTasks == nil {
		st.StreamTasks = kitcore.NewTaskGroup(context.Background())
	}
	interval := st.StreamPollInterval
	if interval <= 0 {
		interval = 200 * time.Millisecond
	}
	pollCtx, cancel := context.WithCancel(context.Background())
	st.StreamSessionID = sessionID
	st.StreamCancel = cancel
	tg := st.StreamTasks
	st.mu.Unlock()

	startSeq := s.Bridge.Sessions().Seq
	tg.Go("projects-stream-poll-"+sessionID, func(ctx context.Context) {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		defer func() {
			st.mu.Lock()
			if st.StreamSessionID == sessionID {
				st.StreamSessionID = ""
				st.StreamCancel = nil
			}
			st.mu.Unlock()
		}()
		consecutiveErrors := 0
		for {
			select {
			case <-ctx.Done():
				return
			case <-pollCtx.Done():
				return
			case <-ticker.C:
				if s.RouteSig != nil && s.RouteSig.Peek() != shell.RouteProjects {
					continue
				}
				ended, callErr := st.fetchSessionEventsAndWake(s, sessionID)
				if ended {
					return
				}
				if callErr {
					consecutiveErrors++
					if consecutiveErrors >= 5 {
						st.mu.Lock()
						st.SessionWorking[sessionID] = false
						st.mu.Unlock()
						st.wakeFromBackground(s)
						return
					}
					continue
				}
				consecutiveErrors = 0
				// Stop polling cleanly once Bridge delivers a fresh snapshot reporting Resting/Closed.
				sessSlice := s.Bridge.Sessions()
				if sessSlice.Seq != startSeq {
					for _, sv := range sessSlice.Sessions {
						if sv.Id == sessionID && sv.Phase.Tag != protocol.PhaseKindWorking {
							st.mu.Lock()
							st.SessionWorking[sessionID] = false
							st.mu.Unlock()
							_, _ = st.fetchSessionEventsAndWake(s, sessionID)
							return
						}
					}
				}
			}
		}
	})
}

func (st *projectsViewState) stopStreamPoller() {
	st.mu.Lock()
	cancel := st.StreamCancel
	st.StreamCancel = nil
	st.StreamSessionID = ""
	st.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (st *projectsViewState) syncLiveSessionStreaming(s *shell.Shell, sessionID string) bool {
	if s == nil || s.Bridge == nil || sessionID == "" {
		st.stopStreamPoller()
		return false
	}
	sessSlice := s.Bridge.Sessions()
	var bridgeWorking, bridgeFound bool
	for _, sv := range sessSlice.Sessions {
		if sv.Id == sessionID {
			bridgeFound = true
			bridgeWorking = sv.Phase.Tag == protocol.PhaseKindWorking
			break
		}
	}

	st.mu.Lock()
	seqChanged := sessSlice.Seq != st.LastSessionsSeq
	if seqChanged {
		st.LastSessionsSeq = sessSlice.Seq
		if bridgeFound && !bridgeWorking {
			st.SessionWorking[sessionID] = false
		}
	}
	needInitialLoad := !st.SessionEventsLoaded[sessionID] && !st.SessionEventsLoading[sessionID]
	if needInitialLoad {
		if st.SessionEventsLoading == nil {
			st.SessionEventsLoading = make(map[string]bool)
		}
		st.SessionEventsLoading[sessionID] = true
	}
	working := bridgeWorking || st.SessionWorking[sessionID]
	if st.StreamTasks == nil {
		st.StreamTasks = kitcore.NewTaskGroup(context.Background())
	}
	tg := st.StreamTasks
	st.mu.Unlock()

	if !platform.IsAppRunning() && needInitialLoad {
		st.loadSessionEventsRPC(s, sessionID)
		st.mu.Lock()
		delete(st.SessionEventsLoading, sessionID)
		st.mu.Unlock()
	} else if seqChanged || needInitialLoad {
		tg.Go("projects-sse-sync-"+sessionID, func(_ context.Context) {
			_, _ = st.fetchSessionEventsAndWake(s, sessionID)
		})
	}
	if working {
		st.ensureStreamPoller(s, sessionID)
	} else {
		st.stopStreamPoller()
	}
	return working
}

func (st *projectsViewState) compactSessionRPC(s *shell.Shell, sessionID string) {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	reply, err := s.Bridge.Call(ctx, protocol.EndpointSessionCompact.Op(), protocol.SessionCompactInput{Id: sessionID})
	st.mu.Lock()
	if err != nil {
		st.SessionStatusNotice = err.Error()
	} else {
		var res protocol.SessionCompactResult
		if json.Unmarshal(reply.Payload, &res) == nil && res.Summary != nil && *res.Summary != "" {
			st.SessionStatusNotice = *res.Summary
		} else {
			st.SessionStatusNotice = locales.ProjectsSessionContextCompacted()
		}
	}
	st.mu.Unlock()
	st.loadSessionEventsRPC(s, sessionID)
	st.bump(s)
}

func (st *projectsViewState) refreshRuntimesRPC(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	reply, err := s.Bridge.Call(ctx, protocol.EndpointRuntimeRefresh.Op(), nil)
	if err == nil && len(reply.Payload) > 0 {
		var runtimes []protocol.RuntimeInfo
		if json.Unmarshal(reply.Payload, &runtimes) == nil {
			st.mu.Lock()
			st.Runtimes = runtimes
			if rtID, defModel := PickPreferredRuntime(runtimes, st.ActiveRuntime, st.UserPickedRuntime); rtID != "" {
				st.ActiveRuntime = rtID
				if defModel != "" && !st.UserPickedRuntime {
					st.ActiveModel = defModel
				}
			}
			st.SessionStatusNotice = fmt.Sprintf("%s (%d)", locales.ProjectsRefreshedRuntimes(), len(runtimes))
			st.mu.Unlock()
		}
	}
	st.bump(s)
}

func (st *projectsViewState) cachedAttachmentImage(id string) *cachedAttachmentImage {
	if id == "" {
		return nil
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.AttachmentCache == nil {
		return nil
	}
	return st.AttachmentCache[id]
}

func (st *projectsViewState) cacheAttachmentImageLocked(id, name, mimeType string, raw []byte) {
	if id == "" || len(raw) == 0 || !strings.HasPrefix(strings.ToLower(mimeType), "image/") {
		return
	}
	imgSrc, err := myui.DecodeImage(raw)
	if err != nil || imgSrc == nil {
		return
	}
	if st.AttachmentCache == nil {
		st.AttachmentCache = make(map[string]*cachedAttachmentImage)
	}
	if len(st.AttachmentCache) >= 48 {
		for k := range st.AttachmentCache {
			delete(st.AttachmentCache, k)
			break
		}
	}
	copied := make([]byte, len(raw))
	copy(copied, raw)
	st.AttachmentCache[id] = &cachedAttachmentImage{
		Name:   name,
		Mime:   mimeType,
		Raw:    copied,
		Source: imgSrc,
	}
}

func (st *projectsViewState) attachBytesRPC(s *shell.Shell, name, mimeType string, raw []byte) {
	if s == nil || s.Bridge == nil || len(raw) == 0 {
		return
	}
	if strings.TrimSpace(name) == "" {
		name = "attachment"
	}
	if strings.TrimSpace(mimeType) == "" {
		mimeType = http.DetectContentType(raw)
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
	}
	st.mu.Lock()
	targetKey := st.ActiveSessionUIKey
	if targetKey == "" {
		targetKey = st.activeSessionKeyLocked()
	}
	st.mu.Unlock()
	ctx, cancel := rpcTimeoutCtx()
	reply, callErr := s.Bridge.Call(ctx, protocol.EndpointAttachmentCreate.Op(), protocol.AttachmentUpload{
		Name: name,
		Type: mimeType,
		Data: base64.StdEncoding.EncodeToString(raw),
	})
	cancel()
	st.mu.Lock()
	if callErr != nil {
		st.SessionStatusNotice = callErr.Error()
	} else {
		var att struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(reply.Payload, &att) == nil && att.ID != "" {
			st.ensureSessionUIMapLocked()
			if st.ActiveSessionUIKey == "" || st.ActiveSessionUIKey == targetKey {
				st.PendingAttachments = append(st.PendingAttachments, att.ID)
				st.PendingAttachNames = append(st.PendingAttachNames, name)
			}
			if targetKey != "" {
				ui := st.SessionUI[targetKey]
				if ui == nil {
					ui = st.defaultSessionUILocked("")
					st.SessionUI[targetKey] = ui
				}
				ui.PendingAttachments = append(ui.PendingAttachments, att.ID)
				ui.PendingAttachNames = append(ui.PendingAttachNames, name)
			}
			st.cacheAttachmentImageLocked(att.ID, name, mimeType, raw)
		}
		st.SessionStatusNotice = fmt.Sprintf("%s: %s", locales.ProjectsAttached(), name)
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) attachPickedFilesRPC(s *shell.Shell, paths []string) {
	if s == nil || s.Bridge == nil || len(paths) == 0 {
		return
	}
	for _, fp := range paths {
		raw, err := os.ReadFile(fp)
		if err != nil {
			st.mu.Lock()
			st.SessionStatusNotice = err.Error()
			st.mu.Unlock()
			st.bump(s)
			continue
		}
		name := filepath.Base(fp)
		mimeType := http.DetectContentType(raw)
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		st.attachBytesRPC(s, name, mimeType, raw)
	}
}

func (st *projectsViewState) attachCurrentFileRPC(s *shell.Shell, repo *projectRepoEntry) {
	if s == nil || s.Bridge == nil {
		return
	}
	if s.PickFilesAsync(locales.ProjectsAttachFiles(), true, func(paths []string) {
		st.attachPickedFilesRPC(s, paths)
	}) {
		return
	}
	st.mu.Lock()
	targetKey := st.ActiveSessionUIKey
	if targetKey == "" {
		targetKey = st.activeSessionKeyLocked()
	}
	fp := st.SelectedFilePath
	content := st.SelectedFileContent
	st.mu.Unlock()

	name := "workspace-context.txt"
	if fp != "" {
		name = filepath.Base(fp)
	}
	if content == "" && repo != nil {
		content = fmt.Sprintf("repo=%s branch=%s path=%s", repo.Name, repo.Branch, repo.Path)
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	reply, err := s.Bridge.Call(ctx, protocol.EndpointAttachmentCreate.Op(), protocol.AttachmentUpload{
		Name: name,
		Type: "text/plain",
		Data: base64.StdEncoding.EncodeToString([]byte(content)),
	})
	st.mu.Lock()
	if err != nil {
		st.SessionStatusNotice = err.Error()
	} else {
		var att struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(reply.Payload, &att) == nil && att.ID != "" {
			st.ensureSessionUIMapLocked()
			if st.ActiveSessionUIKey == "" || st.ActiveSessionUIKey == targetKey {
				st.PendingAttachments = append(st.PendingAttachments, att.ID)
				st.PendingAttachNames = append(st.PendingAttachNames, name)
			}
			if targetKey != "" {
				ui := st.SessionUI[targetKey]
				if ui == nil {
					ui = st.defaultSessionUILocked("")
					st.SessionUI[targetKey] = ui
				}
				ui.PendingAttachments = append(ui.PendingAttachments, att.ID)
				ui.PendingAttachNames = append(ui.PendingAttachNames, name)
			}
		}
		st.SessionStatusNotice = fmt.Sprintf("%s: %s", locales.ProjectsAttached(), name)
	}
	st.mu.Unlock()
	st.bump(s)
}

func (st *projectsViewState) loadChildTranscriptRPC(s *shell.Shell, sessionID, convID string) {
	if s == nil || s.Bridge == nil || sessionID == "" || convID == "" {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	limit := int64(50)
	reply, err := s.Bridge.Call(ctx, protocol.EndpointSessionChildTranscript.Op(), protocol.SessionChildTranscriptInput{
		Id:             sessionID,
		ConversationId: convID,
		Limit:          &limit,
	})
	if err != nil || len(reply.Payload) == 0 {
		return
	}
	var tr protocol.SessionChildTranscript
	if json.Unmarshal(reply.Payload, &tr) == nil {
		st.mu.Lock()
		st.SessionChildSteps[convID] = tr.Steps
		st.ensureSessionUIMapLocked()
		sessKey := "sess:" + sessionID
		if ui := st.SessionUI[sessKey]; ui != nil {
			ui.ActiveChildConvID = convID
		}
		activeKey := st.ActiveSessionUIKey
		if activeKey == "" {
			activeKey = st.activeSessionKeyLocked()
		}
		if activeKey == sessKey {
			st.ActiveChildConvID = convID
		}
		st.mu.Unlock()
		st.bump(s)
	}
}

func (st *projectsViewState) promptInputSignal(kind, requestID string) *myui.Signal[string] {
	key := kind + ":" + requestID
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.PromptInputs == nil {
		st.PromptInputs = make(map[string]*myui.Signal[string])
	}
	if sig, ok := st.PromptInputs[key]; ok {
		return sig
	}
	sig := myui.NewSignal("")
	st.PromptInputs[key] = sig
	return sig
}

func (st *projectsViewState) clearPromptStateLocked(requestID string) {
	delete(st.PromptErrors, requestID)
	delete(st.InteractionChoices, requestID)
	delete(st.PromptInputs, "interaction:"+requestID)
	delete(st.PromptInputs, "plan:"+requestID)
	delete(st.PromptInputs, "perm_deny:"+requestID)
}

func (st *projectsViewState) runBackgroundTask(name string, fn func(context.Context)) {
	st.mu.Lock()
	if st.StreamTasks == nil {
		st.StreamTasks = kitcore.NewTaskGroup(context.Background())
	}
	tg := st.StreamTasks
	st.mu.Unlock()
	tg.Go(name, fn)
}

func (st *projectsViewState) flashCopied(s *shell.Shell, key string) {
	if key == "" {
		return
	}
	st.mu.Lock()
	if st.CopiedKeys == nil {
		st.CopiedKeys = make(map[string]bool)
	}
	st.CopiedKeys[key] = true
	st.mu.Unlock()
	st.bump(s)
	st.runBackgroundTask("chat-copy-reset-"+key, func(ctx context.Context) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(1500 * time.Millisecond):
		}
		st.mu.Lock()
		delete(st.CopiedKeys, key)
		st.mu.Unlock()
		st.wakeFromBackground(s)
	})
}

func (st *projectsViewState) respondPermissionRPC(s *shell.Shell, sessionID, requestID string, decision protocol.SessionPermissionDecision, message string) bool {
	if s == nil || s.Bridge == nil || sessionID == "" || requestID == "" {
		return false
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	payload := protocol.SessionRespondPermissionInput{
		Id:        sessionID,
		RequestId: requestID,
		Decision:  decision,
	}
	if trimmed := strings.TrimSpace(message); trimmed != "" {
		payload.Message = new(trimmed)
	}
	if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionRespondPermission.Op(), payload); err != nil {
		st.mu.Lock()
		if st.PromptErrors == nil {
			st.PromptErrors = make(map[string]string)
		}
		st.PromptErrors[requestID] = err.Error()
		st.mu.Unlock()
		st.bump(s)
		return false
	}
	st.mu.Lock()
	st.ResolvedRequests[requestID] = true
	st.clearPromptStateLocked(requestID)
	st.mu.Unlock()
	st.loadSessionEventsRPC(s, sessionID)
	st.bump(s)
	return true
}

func (st *projectsViewState) respondPermissionBatchAsync(s *shell.Shell, sessionID string, perms []protocol.SessionPermissionRequest, decision protocol.SessionPermissionDecision) {
	if s == nil || s.Bridge == nil || sessionID == "" || len(perms) == 0 {
		return
	}
	batch := append([]protocol.SessionPermissionRequest(nil), perms...)
	st.runBackgroundTask("chat-perm-batch-"+sessionID, func(context.Context) {
		for _, perm := range batch {
			if perm.Plan != nil && strings.TrimSpace(*perm.Plan) != "" {
				continue
			}
			ctx, cancel := rpcTimeoutCtx()
			_, err := s.Bridge.Call(ctx, protocol.EndpointSessionRespondPermission.Op(), protocol.SessionRespondPermissionInput{
				Id:        sessionID,
				RequestId: perm.RequestId,
				Decision:  decision,
			})
			cancel()
			st.mu.Lock()
			if err != nil {
				if st.PromptErrors == nil {
					st.PromptErrors = make(map[string]string)
				}
				st.PromptErrors[perm.RequestId] = err.Error()
			} else {
				st.ResolvedRequests[perm.RequestId] = true
				st.clearPromptStateLocked(perm.RequestId)
			}
			st.mu.Unlock()
		}
		st.loadSessionEventsRPC(s, sessionID)
		st.wakeFromBackground(s)
	})
}

func (st *projectsViewState) respondInteractionRPC(s *shell.Shell, sessionID, requestID, text string, cancelled bool) bool {
	if s == nil || s.Bridge == nil || sessionID == "" || requestID == "" {
		return false
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	req := protocol.SessionRespondInteractionInput{
		Id:        sessionID,
		RequestId: requestID,
		Cancelled: new(cancelled),
	}
	if !cancelled && strings.TrimSpace(text) != "" {
		req.Text = new(strings.TrimSpace(text))
	}
	if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionRespondInteraction.Op(), req); err != nil {
		st.mu.Lock()
		if st.PromptErrors == nil {
			st.PromptErrors = make(map[string]string)
		}
		st.PromptErrors[requestID] = err.Error()
		st.mu.Unlock()
		st.bump(s)
		return false
	}
	st.mu.Lock()
	st.ResolvedRequests[requestID] = true
	st.clearPromptStateLocked(requestID)
	st.mu.Unlock()
	st.InteractionReplyInput.Set("")
	st.loadSessionEventsRPC(s, sessionID)
	st.bump(s)
	return true
}

func renderProjectsView(w *Workbench, s *shell.Shell) {
	p := s.Env.Palette
	st := projectsStateFor(w)
	winCtx := myui.Current()

	st.scheduleBootstrap(s)
	st.scheduleRuntimesSync(s, false)

	syncAndHydrate := func() *projectRepoEntry {
		if s != nil {
			trackSeqSig(s.SessionsSeq)
			trackSeqSig(s.BoardSeq)
			trackShellRev(s)
		}
		if st.rev != nil {
			_ = st.rev.Get()
		}
		st.mu.Lock()
		pendingDiff := st.syncReposFromBridgeLocked(s)
		activeRepo := st.activeRepoLocked()
		needActiveHydrate := activeRepo != nil && !activeRepo.GitLoaded && !activeRepo.DiskLoading
		st.mu.Unlock()
		st.applyPendingDiffLoad(pendingDiff)
		if needActiveHydrate {
			st.scheduleRepoDiskRefresh(s, activeRepo)
		}
		return activeRepo
	}

	renderMainStage := func() {
		myui.Column().
			Label("projects-main-stage").
			Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Background(p.Page), style.Overflow(style.Clip)).
			Children(func() {
				myui.Dynamic(func() {
					activeRepo := syncAndHydrate()
					st.mu.Lock()
					sidebarVisible, rightPaneOpen, activeRightTab := st.SidebarVisible, st.RightPaneOpen, st.ActiveRightTab
					if activeRightTab == "" {
						activeRightTab = rightTabFiles
					}
					st.mu.Unlock()
					renderProjectsTopBar(p, s, st, activeRepo, sidebarVisible, rightPaneOpen, activeRightTab)
				})
				myui.DynamicOn(func() bool { return syncAndHydrate() != nil }, func(hasRepo bool) {
					if !hasRepo {
						myui.Dynamic(func() { _ = syncAndHydrate(); renderProjectsEmptyState(p, s, st) })
						return
					}
					myui.Column().Label("workspace-primary-chat").Style(style.Grow(1), style.MinHeight(0), style.Width(style.Percent(100)), style.Background(p.Page), style.Overflow(style.Clip)).Children(func() {
						renderProjectSessionPane(p, s, st)
					})
				})
			})
	}
	renderStageAndRight := func() {
		myui.DynamicOn(func() bool {
			activeRepo := syncAndHydrate()
			winW := windowWidthOf(winCtx)
			st.mu.Lock()
			open := activeRepo != nil && st.RightPaneOpen
			st.mu.Unlock()
			return !(winW > 0 && winW < 1100) && open
		}, func(open bool) {
			if !open {
				renderMainStage()
				return
			}
			components.Split(st.RightPaneWidth, renderMainStage, func() { renderRightHubPane(p, s, st) }).
				Second().
				Limits(myui.SplitLimits{FirstMin: 320, SecondMin: 260, SecondMax: 960}).
				Reset(376).
				Label("projects-right-split")
		})
	}
	myui.Row().
		Label("projects-view").
		Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Background(p.Page), style.Overflow(style.Clip)).
		Children(func() {
			myui.DynamicOn(func() bool {
				_ = syncAndHydrate()
				st.mu.Lock()
				vis := st.SidebarVisible
				st.mu.Unlock()
				return vis
			}, func(vis bool) {
				if !vis {
					renderStageAndRight()
					return
				}
				components.Split(st.SidebarWidth, func() { renderProjectsSidebar(p, s, st, syncAndHydrate) }, renderStageAndRight).
					Limits(myui.SplitLimits{FirstMin: 180, FirstMax: 420, SecondMin: 360}).
					Reset(256).
					Label("projects-sidebar-split")
			})
		})
}

func renderProjectsSidebar(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	syncAndHydrate func() *projectRepoEntry,
) {
	myui.Column().
		Label("projects-sidebar").
		Style(
			style.Width(style.Percent(100)),
			style.Grow(1),
			style.MinWidth(0),
			style.MinHeight(0),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.Overflow(style.Clip),
		).
		Children(func() {
			myui.Dynamic(func() {
				activeRepo := syncAndHydrate()
				st.mu.Lock()
				mountFormOpen, mountError := st.MountFormOpen, st.MountError
				repos := append([]*projectRepoEntry(nil), st.Repos...)
				anyExpanded := false
				for _, r := range repos {
					if st.ExpandedRepos[r.ID] {
						anyExpanded = true
						break
					}
				}
				st.mu.Unlock()
				myui.Row().DragWindow().Style(style.Height(44), style.Width(style.Percent(100)), style.NoShrink(true), style.PaddingX(10), style.Gap(6), style.Align(style.Center), style.Justify(style.SpaceBetween), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
						components.IconToggleButton("sidebar", 14, locales.ProjectsCollapseSidebar(), false, p).
							Label("sidebar-toggle").
							OnClick(func() {
								st.mu.Lock()
								st.SidebarVisible = false
								st.mu.Unlock()
								st.bump(s)
							})
						myui.Text(locales.ProjectsProjects()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(13),
							style.FontWeight(600),
							style.TextColor(p.Ink),
							style.SingleLine(true),
						)
					})
					myui.Row().Style(style.Align(style.Center), style.Gap(2)).Children(func() {
						if len(repos) > 0 {
							foldIcon := "collapseAll"
							foldTip := locales.ProjectsCollapseAllRepos()
							if !anyExpanded {
								foldIcon = "expandAll"
								foldTip = locales.ProjectsExpandAllRepos()
							}
							components.IconToggleButton(foldIcon, 13, foldTip, false, p).
								Label("sidebar-fold-all").
								OnClick(func() {
									st.mu.Lock()
									next := !anyExpanded
									for _, r := range repos {
										st.ExpandedRepos[r.ID] = next
									}
									st.mu.Unlock()
									st.bump(s)
								})
						}
						components.IconToggleButton("repos", 13, locales.ProjectsManageRefreshRepos(), false, p).
							Label("sidebar-manage-repos").
							OnClick(func() {
								st.fetchRepoListRPC(s)
								if activeRepo != nil {
									st.refreshRepoDiskState(activeRepo)
								}
								st.bump(s)
							})
						components.IconToggleButton("folder", 13, locales.ProjectsMountLocalRepo(), mountFormOpen, p).
							Label("sidebar-add-repo").
							OnClick(func() {
								st.mu.Lock()
								st.MountFormOpen = !st.MountFormOpen
								st.MountError = ""
								st.mu.Unlock()
								st.bump(s)
							})
					})
				})

				// Inline mount repository form (only shown when user clicks folder icon)
				if mountFormOpen {
					myui.Column().
						Label("projects-mount-form").
						Style(
							style.Margin(8, 8, 4, 8),
							style.Padding(8),
							style.Gap(6),
							style.Radius(8),
							style.Background(p.Elevated),
							style.BorderWidth(1),
							style.BorderColor(p.LineStrong),
							style.NoShrink(true),
						).
						Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
								myui.Text(locales.ProjectsMountLocalGitRepository()).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11.5),
									style.FontWeight(500),
									style.TextColor(p.Ink),
								)
								components.CompactIconButton("folder", locales.ProjectsBrowseFolder(), components.CompactToneDefault, p).
									Label("projects-pick-folder").
									OnClick(func() {
										if s.Host != nil && s.Host.MainWindow() != nil {
											if picked, err := platform.PickFolder(locales.ProjectsSelectLocalGitRepository()); err == nil && picked != "" {
												st.MountPathInput.Set(picked)
												st.bump(s)
											}
										}
									})
							})
							components.TextField(st.MountPathInput, locales.ProjectsAbsolutePathToRepo(), p)
							if mountError != "" {
								myui.Text(mountError).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11),
									style.TextColor(p.Berry),
								)
							}
							myui.Row().Style(style.Gap(6), style.Justify(style.End)).Children(func() {
								components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).OnClick(func() {
									st.mu.Lock()
									st.MountFormOpen = false
									st.MountError = ""
									st.mu.Unlock()
									st.bump(s)
								})
								components.ActionButton(locales.ProjectsMount(), components.ButtonPrimary, p).
									Label("projects-mount-confirm").
									OnClick(func() {
										raw := strings.TrimSpace(st.MountPathInput.Get())
										st.mountRepoPath(s, raw)
									})
							})
						})
				}
			})

			// Scrollable Repo -> Sessions Tree (persistent ScrollContainer outside Dynamic)
			persistentScroll(p, s, "projects:sidebar", func() {
				activeRepo := syncAndHydrate()
				st.mu.Lock()
				repos := make([]*projectRepoEntry, len(st.Repos))
				copy(repos, st.Repos)
				st.mu.Unlock()
				myui.Column().Style(style.Padding(8, 8, 14, 8), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
					if len(repos) == 0 {
						myui.Text(locales.ProjectsNoMountedRepositoriesClick()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(400),
							style.TextColor(p.Faint),
							style.Padding(10),
						)
						return
					}
					for _, repo := range repos {
						renderSidebarRepoGroup(p, s, st, repo, activeRepo != nil && activeRepo.ID == repo.ID)
					}
				})
			})
		})
}

func renderSidebarRepoGroup(
	p components.Palette,
	s *shell.Shell,
	st *projectsViewState,
	repo *projectRepoEntry,
	isActiveRepo bool,
) {
	st.mu.Lock()
	expanded := st.ExpandedRepos[repo.ID]
	activeSessionIdx := repo.Layout.ActiveSession
	sessionsCopy := make([]workspace.SessionWorkspace, len(repo.Layout.Sessions))
	copy(sessionsCopy, repo.Layout.Sessions)
	worktrees := make([]projectWorktreeItem, len(repo.Worktrees))
	copy(worktrees, repo.Worktrees)
	menuOpenID := st.SessionMenuOpenID
	workingMap := make(map[string]bool, len(st.SessionWorking))
	maps.Copy(workingMap, st.SessionWorking)
	st.mu.Unlock()

	parentHint := filepath.Base(filepath.Dir(repo.Path))
	if parentHint == "." || parentHint == "/" || parentHint == repo.Name {
		parentHint = ""
	}

	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(3)).Children(func() {
		// Top level = Project (bound to 1 repo): Line 1 = Name + parentHint + `+`; Line 2 = path + ⑂ branch
		rowBg := style.Transparent
		if isActiveRepo && !expanded {
			rowBg = p.Selected
		}
		myui.Row().
			Label("workspace-repo-"+repo.Name).
			Style(
				style.Width(style.Percent(100)),
				style.MinWidth(0),
				style.MinHeight(46),
				style.Padding(7, 6, 7, 8),
				style.Gap(6),
				style.Align(style.Start),
				style.Radius(7),
				style.Background(rowBg),
				style.Hover(style.Background(p.Hover)),
			).
			Children(func() {
				if isActiveRepo && !expanded {
					myui.Box().Style(
						style.Width(2),
						style.Height(18),
						style.MarginTop(2),
						style.Radius(1),
						style.Background(p.Accent),
						style.NoShrink(true),
					)
				}

				// Clickable project header (toggles expand + activates project)
				myui.ButtonBase().
					Label("repo-"+repo.Name).
					Style(
						style.Direction(style.Horizontal),
						style.Grow(1),
						style.MinWidth(0),
						style.Gap(8),
						style.Align(style.Start),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						if isActiveRepo {
							st.mu.Lock()
							st.ExpandedRepos[repo.ID] = !st.ExpandedRepos[repo.ID]
							st.mu.Unlock()
							st.bump(s)
						} else {
							st.selectRepo(s, repo)
						}
					}).
					Children(func() {
						iconCol := p.Muted
						if isActiveRepo {
							iconCol = p.Accent
						} else if expanded {
							iconCol = p.Ink
						}
						myui.Box().Style(style.PaddingTop(2), style.NoShrink(true)).Children(func() {
							components.Icon("repos", 14, iconCol)
						})
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
							myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Align(style.Center), style.Gap(5)).Children(func() {
								components.EllipsisText(repo.Name,
									style.MinWidth(0),
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(13),
									style.FontWeight(600),
									style.TextColor(p.Ink),
								)
								if parentHint != "" {
									components.EllipsisText(parentHint,
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11),
										style.FontWeight(400),
										style.TextColor(p.Faint),
									)
								}
							})
							myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Align(style.Center), style.Gap(6)).Children(func() {
								components.MiddlePathText(repo.Path,
									style.Grow(1),
									style.MinWidth(0),
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(10.5),
									style.FontWeight(400),
									style.TextColor(p.Faint),
									style.SingleLine(true),
									style.Overflow(style.Clip),
								)
								if repo.Branch != "" {
									myui.Row().
										Style(
											style.Align(style.Center),
											style.Gap(2.5),
											style.Padding(1, 5, 1, 4),
											style.Radius(4),
											style.Background(p.Page),
											style.BorderWidth(1),
											style.BorderColor(p.Line),
											style.NoShrink(true),
										).
										Children(func() {
											components.Icon("branch", 9.5, p.Faint)
											myui.Text(projectsTruncateRunes(repo.Branch, 11)).Style(
												style.Font(components.DefaultTypography.Mono),
												style.FontSize(10),
												style.FontWeight(400),
												style.TextColor(p.Muted),
												style.SingleLine(true),
											)
										})
								}
							})
						})
					})

				// Compact + button to open a new session in this project
				myui.ButtonBase().
					Label("sidebar-new-chat-repo-"+repo.Name).
					Tooltip(locales.ProjectsNewSession()).
					Style(
						style.Width(22),
						style.Height(22),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(5),
						style.Cursor(style.CursorPointer),
						style.NoShrink(true),
						style.Hover(style.Background(p.Selected)),
					).
					OnClick(func() {
						curDraft := st.ChatDraft.Peek()
						st.mu.Lock()
						st.saveActiveSessionUILocked(curDraft)
						st.ActiveRepoID = repo.ID
						st.ExpandedRepos[repo.ID] = true
						st.mu.Unlock()
						st.openNewSessionOptimistic(s, repo)
					}).
					Children(func() {
						components.Icon("add", 12, p.Muted)
					})
			})

		// Second level = Sessions directly under Project (pure 2-level tree; zero intermediate worktree rows!)
		if expanded {
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(3), style.PaddingTop(1)).Children(func() {
				renderSidebarSessionsList(p, s, st, repo, worktrees, isActiveRepo, activeSessionIdx, sessionsCopy, menuOpenID, workingMap, 16)
			})
		}
	})
}
