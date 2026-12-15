package projects

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) cachedAttachmentImage(id string) *cachedAttachmentImage {
	if id == "" {
		return nil
	}
	pg.mu.Lock()
	defer pg.mu.Unlock()
	if pg.AttachmentCache == nil {
		return nil
	}
	return pg.AttachmentCache[id]
}

func (pg *Page) cacheAttachmentImageLocked(id, name, mimeType string, raw []byte) {
	if id == "" || len(raw) == 0 {
		return
	}
	if pg.AttachmentCache == nil {
		pg.AttachmentCache = make(map[string]*cachedAttachmentImage)
	}
	if len(pg.AttachmentCache) >= 64 {
		for k := range pg.AttachmentCache {
			delete(pg.AttachmentCache, k)
			break
		}
	}
	isImg := strings.HasPrefix(strings.ToLower(mimeType), "image/")
	if !isImg {
		pg.AttachmentCache[id] = &cachedAttachmentImage{
			Name:  name,
			Mime:  mimeType,
			Size:  int64(len(raw)),
			IsDoc: chat.IsDocumentFilename(name),
		}
		return
	}
	imgSrc, err := myui.DecodeImage(raw)
	if err != nil || imgSrc == nil {
		pg.AttachmentCache[id] = &cachedAttachmentImage{
			Name: name,
			Mime: mimeType,
			Size: int64(len(raw)),
		}
		return
	}
	copied := make([]byte, len(raw))
	copy(copied, raw)
	pg.AttachmentCache[id] = &cachedAttachmentImage{
		Name:   name,
		Mime:   mimeType,
		Size:   int64(len(raw)),
		Raw:    copied,
		Source: imgSrc,
	}
}

func (pg *Page) attachBytesRPC(s *shell.Shell, name, mimeType string, raw []byte) {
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
	pg.mu.Lock()
	targetKey := pg.ActiveSessionUIKey
	if targetKey == "" {
		targetKey = pg.activeSessionKeyLocked()
	}
	pg.mu.Unlock()
	type uploadResp struct {
		ID string `json:"id"`
	}
	ctx, cancel := rpcTimeoutCtx()
	att, callErr := shell.CallRPC[uploadResp](ctx, s, protocol.EndpointAttachmentCreate, protocol.AttachmentUpload{
		Name: name,
		Type: mimeType,
		Data: base64.StdEncoding.EncodeToString(raw),
	})
	cancel()
	pg.mu.Lock()
	if callErr != nil {
		pg.SessionStatusNotice = callErr.Error()
	} else {
		if att.ID != "" {
			pg.ensureSessionUIMapLocked()
			if pg.ActiveSessionUIKey == "" || pg.ActiveSessionUIKey == targetKey {
				pg.PendingAttachments = append(pg.PendingAttachments, att.ID)
				pg.PendingAttachNames = append(pg.PendingAttachNames, name)
			}
			if targetKey != "" {
				ui := pg.SessionUI[targetKey]
				if ui == nil {
					ui = pg.defaultSessionUILocked("")
					pg.SessionUI[targetKey] = ui
				}
				ui.PendingAttachments = append(ui.PendingAttachments, att.ID)
				ui.PendingAttachNames = append(ui.PendingAttachNames, name)
			}
			pg.cacheAttachmentImageLocked(att.ID, name, mimeType, raw)
		}
		pg.SessionStatusNotice = fmt.Sprintf("%s: %s", locales.ProjectsAttached(), name)
	}
	pg.mu.Unlock()
	pg.bump(s)
}

func (pg *Page) attachPickedFilesRPC(s *shell.Shell, paths []string) {
	if s == nil || s.Bridge == nil || len(paths) == 0 {
		return
	}
	for _, fp := range paths {
		raw, err := os.ReadFile(fp)
		if err != nil {
			pg.mu.Lock()
			pg.SessionStatusNotice = err.Error()
			pg.mu.Unlock()
			pg.bump(s)
			continue
		}
		name := filepath.Base(fp)
		mimeType := http.DetectContentType(raw)
		if mimeType == "" {
			mimeType = "application/octet-stream"
		}
		pg.attachBytesRPC(s, name, mimeType, raw)
	}
}

func (pg *Page) attachCurrentFileRPC(s *shell.Shell, repo *RepoEntry) {
	if s == nil || s.Bridge == nil {
		return
	}
	if s.PickFilesAsync(locales.ProjectsAttachFiles(), true, func(paths []string) {
		pg.attachPickedFilesRPC(s, paths)
	}) {
		return
	}
	pg.mu.Lock()
	targetKey := pg.ActiveSessionUIKey
	if targetKey == "" {
		targetKey = pg.activeSessionKeyLocked()
	}
	fp := pg.SelectedFilePath
	content := pg.SelectedFileContent
	pg.mu.Unlock()

	name := "workspace-context.txt"
	if fp != "" {
		name = filepath.Base(fp)
	}
	if content == "" && repo != nil {
		content = fmt.Sprintf("repo=%s branch=%s path=%s", repo.Name, repo.Branch, repo.Path)
	}
	type uploadResp struct {
		ID string `json:"id"`
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	att, err := shell.CallRPC[uploadResp](ctx, s, protocol.EndpointAttachmentCreate, protocol.AttachmentUpload{
		Name: name,
		Type: "text/plain",
		Data: base64.StdEncoding.EncodeToString([]byte(content)),
	})
	pg.mu.Lock()
	if err != nil {
		pg.SessionStatusNotice = err.Error()
	} else {
		if att.ID != "" {
			pg.ensureSessionUIMapLocked()
			if pg.ActiveSessionUIKey == "" || pg.ActiveSessionUIKey == targetKey {
				pg.PendingAttachments = append(pg.PendingAttachments, att.ID)
				pg.PendingAttachNames = append(pg.PendingAttachNames, name)
			}
			if targetKey != "" {
				ui := pg.SessionUI[targetKey]
				if ui == nil {
					ui = pg.defaultSessionUILocked("")
					pg.SessionUI[targetKey] = ui
				}
				ui.PendingAttachments = append(ui.PendingAttachments, att.ID)
				ui.PendingAttachNames = append(ui.PendingAttachNames, name)
			}
		}
		pg.SessionStatusNotice = fmt.Sprintf("%s: %s", locales.ProjectsAttached(), name)
	}
	pg.mu.Unlock()
	pg.bump(s)
}

func (pg *Page) loadChildTranscriptRPC(s *shell.Shell, sessionID, convID string) {
	if s == nil || s.Bridge == nil || sessionID == "" || convID == "" {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	limit := int64(50)
	if tr, err := shell.CallRPC[protocol.SessionChildTranscript](ctx, s, protocol.EndpointSessionChildTranscript, protocol.SessionChildTranscriptInput{
		Id:             sessionID,
		ConversationId: convID,
		Limit:          &limit,
	}); err == nil {
		pg.mu.Lock()
		pg.SessionChildSteps[convID] = tr.Steps
		pg.ensureSessionUIMapLocked()
		sessKey := "sess:" + sessionID
		if ui := pg.SessionUI[sessKey]; ui != nil {
			ui.ActiveChildConvID = convID
		}
		activeKey := pg.ActiveSessionUIKey
		if activeKey == "" {
			activeKey = pg.activeSessionKeyLocked()
		}
		if activeKey == sessKey {
			pg.ActiveChildConvID = convID
		}
		pg.mu.Unlock()
		pg.bumpDomains(s, DomainFeed)
	}
}

func (pg *Page) promptInputSignal(kind, requestID string) *myui.Signal[string] {
	key := kind + ":" + requestID
	pg.mu.Lock()
	defer pg.mu.Unlock()
	if pg.PromptInputs == nil {
		pg.PromptInputs = make(map[string]*myui.Signal[string])
	}
	if sig, ok := pg.PromptInputs[key]; ok {
		return sig
	}
	sig := myui.NewSignal("")
	pg.PromptInputs[key] = sig
	return sig
}

func (pg *Page) clearPromptStateLocked(requestID string) {
	delete(pg.PromptErrors, requestID)
	delete(pg.InteractionChoices, requestID)
	delete(pg.PromptInputs, "interaction:"+requestID)
	delete(pg.PromptInputs, "plan:"+requestID)
	delete(pg.PromptInputs, "perm_deny:"+requestID)
}

func (pg *Page) runBackgroundTask(name string, fn func(context.Context)) {
	pg.mu.Lock()
	if pg.StreamTasks == nil {
		pg.StreamTasks = kitcore.NewTaskGroup(context.Background())
	}
	tg := pg.StreamTasks
	pg.mu.Unlock()
	tg.Go(name, fn)
}

func (pg *Page) flashCopied(s *shell.Shell, key string) {
	if key == "" {
		return
	}
	pg.mu.Lock()
	if pg.CopiedKeys == nil {
		pg.CopiedKeys = make(map[string]bool)
	}
	pg.CopiedKeys[key] = true
	pg.mu.Unlock()
	pg.bumpDomains(s, DomainFeed)
	pg.runBackgroundTask("chat-copy-reset-"+key, func(ctx context.Context) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(1500 * time.Millisecond):
		}
		pg.mu.Lock()
		delete(pg.CopiedKeys, key)
		pg.mu.Unlock()
		pg.wakeDomainsFromBackground(s, DomainFeed)
	})
}

func (pg *Page) respondPermissionRPC(s *shell.Shell, sessionID, requestID string, decision protocol.SessionPermissionDecision, message string) bool {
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
		pg.mu.Lock()
		if pg.PromptErrors == nil {
			pg.PromptErrors = make(map[string]string)
		}
		pg.PromptErrors[requestID] = err.Error()
		pg.mu.Unlock()
		pg.bumpDomains(s, DomainFeed)
		return false
	}
	pg.mu.Lock()
	pg.ResolvedRequests[requestID] = true
	pg.clearPromptStateLocked(requestID)
	pg.mu.Unlock()
	pg.loadSessionEventsRPC(s, sessionID)
	pg.bumpDomains(s, DomainFeed)
	return true
}

func (pg *Page) respondPermissionBatchAsync(s *shell.Shell, sessionID string, perms []protocol.SessionPermissionRequest, decision protocol.SessionPermissionDecision) {
	if s == nil || s.Bridge == nil || sessionID == "" || len(perms) == 0 {
		return
	}
	batch := append([]protocol.SessionPermissionRequest(nil), perms...)
	pg.runBackgroundTask("chat-perm-batch-"+sessionID, func(context.Context) {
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
			pg.mu.Lock()
			if err != nil {
				if pg.PromptErrors == nil {
					pg.PromptErrors = make(map[string]string)
				}
				pg.PromptErrors[perm.RequestId] = err.Error()
			} else {
				pg.ResolvedRequests[perm.RequestId] = true
				pg.clearPromptStateLocked(perm.RequestId)
			}
			pg.mu.Unlock()
		}
		pg.loadSessionEventsRPC(s, sessionID)
		pg.wakeDomainsFromBackground(s, DomainFeed)
	})
}

func (pg *Page) respondInteractionRPC(s *shell.Shell, sessionID, requestID, text string, cancelled bool) bool {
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
		req.Answers = map[string]protocol.SessionQuestionItemAnswer{
			"q1": {Text: strings.TrimSpace(text)},
		}
	}
	if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionRespondInteraction.Op(), req); err != nil {
		pg.mu.Lock()
		if pg.PromptErrors == nil {
			pg.PromptErrors = make(map[string]string)
		}
		pg.PromptErrors[requestID] = err.Error()
		pg.mu.Unlock()
		pg.bumpDomains(s, DomainFeed)
		return false
	}
	pg.mu.Lock()
	pg.ResolvedRequests[requestID] = true
	pg.clearPromptStateLocked(requestID)
	pg.mu.Unlock()
	pg.InteractionReplyInput.Set("")
	pg.loadSessionEventsRPC(s, sessionID)
	pg.bumpDomains(s, DomainFeed)
	return true
}
