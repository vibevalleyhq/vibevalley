package gateway

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/media/storage"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

func parseAfterSeq(r *http.Request) (int64, bool) {
	if raw := strings.TrimSpace(r.URL.Query().Get("after")); raw != "" {
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return v, true
		}
	}
	if raw := kitnet.LastEventID(r); raw != "" {
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return v, true
		}
	}
	return 0, false
}

func (h *gatewayHandler) handleSlice(w http.ResponseWriter, r *http.Request, name string) {
	caller, apiErr := h.authenticate(r, authOptions{requireClientScope: true})
	if apiErr != nil {
		h.writeAPIError(w, r, apiErr)
		return
	}
	kind, ok := protocol.ParseSliceKind(name)
	if !ok {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeRouteNotFound, fmt.Sprintf("unknown slice %s", name)))
		return
	}
	if h.server == nil || h.server.Feed() == nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, fmt.Sprintf("slice stream unavailable for %s", name)))
		return
	}
	sf := h.server.Feed()

	wantsJSON := r.URL.Query().Get("once") == "1" || strings.Contains(r.Header.Get("Accept"), "application/json")
	if wantsJSON {
		snap, found := h.snapshotForCaller(r.Context(), caller, sf, kind)
		if !found {
			h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, fmt.Sprintf("slice snapshot unavailable for %s", name)))
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(snap.JSON))
		return
	}

	afterSeq, hasAfter := parseAfterSeq(r)
	ch, unsub, subOK := sf.SubscribeKind(kind)
	if !subOK {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, fmt.Sprintf("slice stream unavailable for %s", name)))
		return
	}
	defer unsub()

	sse, err := kitnet.NewSSEWriter(w)
	if err != nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeInternalError, err.Error()))
		return
	}

	lastSent := int64(-1)
	if hasAfter {
		lastSent = afterSeq
	}
	if snap, found := h.snapshotForCaller(r.Context(), caller, sf, kind); found && (!hasAfter || snap.Seq > afterSeq) {
		if err := sse.Send(kitnet.SSEEvent{
			ID:   strconv.FormatInt(snap.Seq, 10),
			Data: snap.JSON,
		}); err != nil {
			return
		}
		lastSent = snap.Seq
	}

	ticker := time.NewTicker(sseHeartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case _, open := <-ch:
			if !open {
				return
			}
			snap, found := h.snapshotForCaller(r.Context(), caller, sf, kind)
			if found && snap.Seq > lastSent {
				if err := sse.Send(kitnet.SSEEvent{
					ID:   strconv.FormatInt(snap.Seq, 10),
					Data: snap.JSON,
				}); err != nil {
					return
				}
				lastSent = snap.Seq
			}
		case <-ticker.C:
			if err := sse.SendComment("ping"); err != nil {
				return
			}
		}
	}
}

func (h *gatewayHandler) handleLive(w http.ResponseWriter, r *http.Request) {
	caller, apiErr := h.authenticate(r, authOptions{requireClientScope: true})
	if apiErr != nil {
		h.writeAPIError(w, r, apiErr)
		return
	}
	if h.server == nil || h.server.Feed() == nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "live feed unavailable"))
		return
	}
	sf := h.server.Feed()
	afterSeq, hasAfter := parseAfterSeq(r)

	chBoard, unsubBoard, _ := sf.SubscribeKind(protocol.SliceKindBoard)
	defer unsubBoard()
	chSessions, unsubSessions, _ := sf.SubscribeKind(protocol.SliceKindSessions)
	defer unsubSessions()
	chCollab, unsubCollab, _ := sf.SubscribeKind(protocol.SliceKindCollab)
	defer unsubCollab()
	chInbox, unsubInbox, _ := sf.SubscribeKind(protocol.SliceKindInbox)
	defer unsubInbox()
	chOps, unsubOps, _ := sf.SubscribeKind(protocol.SliceKindOps)
	defer unsubOps()
	chFarm, unsubFarm, _ := sf.SubscribeKind(protocol.SliceKindFarm)
	defer unsubFarm()

	sse, err := kitnet.NewSSEWriter(w)
	if err != nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeInternalError, err.Error()))
		return
	}

	lastSent := map[protocol.SliceKind]int64{
		protocol.SliceKindBoard:    -1,
		protocol.SliceKindSessions: -1,
		protocol.SliceKindCollab:   -1,
		protocol.SliceKindInbox:    -1,
		protocol.SliceKindOps:      -1,
		protocol.SliceKindFarm:     -1,
	}
	if hasAfter {
		for k := range lastSent {
			lastSent[k] = afterSeq
		}
	}

	sendSlice := func(kind protocol.SliceKind) error {
		snap, found := h.snapshotForCaller(r.Context(), caller, sf, kind)
		if !found || snap.Seq <= lastSent[kind] {
			return nil
		}
		if err := sse.Send(kitnet.SSEEvent{
			ID:    strconv.FormatInt(snap.Seq, 10),
			Event: string(kind),
			Data:  snap.JSON,
		}); err != nil {
			return err
		}
		lastSent[kind] = snap.Seq
		return nil
	}

	for _, kind := range protocol.AllSliceKinds {
		if err := sendSlice(kind); err != nil {
			return
		}
	}

	ticker := time.NewTicker(sseHeartbeatInterval)
	defer ticker.Stop()

	for {
		if chBoard == nil && chSessions == nil && chCollab == nil && chInbox == nil && chOps == nil && chFarm == nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case _, open := <-chBoard:
			if !open {
				chBoard = nil
				continue
			}
			if err := sendSlice(protocol.SliceKindBoard); err != nil {
				return
			}
		case _, open := <-chSessions:
			if !open {
				chSessions = nil
				continue
			}
			if err := sendSlice(protocol.SliceKindSessions); err != nil {
				return
			}
		case _, open := <-chCollab:
			if !open {
				chCollab = nil
				continue
			}
			if err := sendSlice(protocol.SliceKindCollab); err != nil {
				return
			}
		case _, open := <-chInbox:
			if !open {
				chInbox = nil
				continue
			}
			if err := sendSlice(protocol.SliceKindInbox); err != nil {
				return
			}
		case _, open := <-chOps:
			if !open {
				chOps = nil
				continue
			}
			if err := sendSlice(protocol.SliceKindOps); err != nil {
				return
			}
		case _, open := <-chFarm:
			if !open {
				chFarm = nil
				continue
			}
			if err := sendSlice(protocol.SliceKindFarm); err != nil {
				return
			}
		case <-ticker.C:
			if err := sse.SendComment("ping"); err != nil {
				return
			}
		}
	}
}

func (h *gatewayHandler) handleSubscribe(w http.ResponseWriter, r *http.Request, name string) {
	caller, apiErr := h.authenticate(r, authOptions{})
	if apiErr != nil {
		h.writeAPIError(w, r, apiErr)
		return
	}
	if h.server == nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "server unavailable"))
		return
	}
	rawPayload := strings.TrimSpace(r.URL.Query().Get("payload"))
	if rawPayload == "" {
		rawPayload = "{}"
	}
	if !json.Valid([]byte(rawPayload)) {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid JSON payload"))
		return
	}
	ch, unsub, subErr := h.server.Subscribe(r.Context(), caller, name, json.RawMessage(rawPayload))
	if subErr != nil {
		h.writeAPIError(w, r, subErr)
		return
	}
	if unsub != nil {
		defer unsub()
	}

	sse, err := kitnet.NewSSEWriter(w)
	if err != nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeInternalError, err.Error()))
		return
	}

	ticker := time.NewTicker(sseHeartbeatInterval)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-ch:
			if !open {
				return
			}
			if err := sse.Send(kitnet.SSEEvent{
				ID:    ev.ID,
				Event: ev.Event,
				Data:  string(ev.Data),
			}); err != nil {
				return
			}
		case <-ticker.C:
			if err := sse.SendComment("ping"); err != nil {
				return
			}
		}
	}
}

func (h *gatewayHandler) serveMediaFile(w http.ResponseWriter, r *http.Request, name, cacheControl string, mf *storage.MediaFile) {
	if mf == nil || mf.Open == nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeNotFound, "media file not found"))
		return
	}
	rs, err := mf.Open()
	if err != nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeNotFound, err.Error()))
		return
	}
	defer func() { _ = rs.Close() }()

	ct := strings.TrimSpace(mf.ContentType)
	if ct == "" {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", cacheControl)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	http.ServeContent(w, r, name, mf.ModTime, rs)
}

func (h *gatewayHandler) handleAttachment(w http.ResponseWriter, r *http.Request, id string) {
	_, apiErr := h.authenticate(r, authOptions{allowSignedQuery: true, requireClientScope: true})
	if apiErr != nil {
		h.writeAPIError(w, r, apiErr)
		return
	}
	if h.ports.Media == nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "media port unavailable"))
		return
	}
	mf, openErr := h.ports.Media.OpenAttachment(r.Context(), id)
	if openErr != nil {
		h.writeAPIError(w, r, openErr)
		return
	}
	h.serveMediaFile(w, r, id, "private, max-age=31536000, immutable", mf)
}

func (h *gatewayHandler) handleNoteCover(w http.ResponseWriter, r *http.Request, id string) {
	_, apiErr := h.authenticate(r, authOptions{allowSignedQuery: true, requireClientScope: true})
	if apiErr != nil {
		h.writeAPIError(w, r, apiErr)
		return
	}
	if h.ports.Media == nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "media port unavailable"))
		return
	}
	mf, openErr := h.ports.Media.OpenNoteCover(r.Context(), id)
	if openErr != nil {
		h.writeAPIError(w, r, openErr)
		return
	}
	h.serveMediaFile(w, r, "cover", "private, no-cache", mf)
}

func (h *gatewayHandler) handleNoteExportHTML(w http.ResponseWriter, r *http.Request, id string) {
	_, apiErr := h.authenticate(r, authOptions{allowSignedQuery: true, requireClientScope: true})
	if apiErr != nil {
		h.writeAPIError(w, r, apiErr)
		return
	}
	if h.ports.Media == nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "media port unavailable"))
		return
	}
	htmlBody, exportErr := h.ports.Media.ExportNoteHTML(r.Context(), id)
	if exportErr != nil {
		h.writeAPIError(w, r, exportErr)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "sandbox")
	http.ServeContent(w, r, id+".html", time.Time{}, strings.NewReader(htmlBody))
}

func (h *gatewayHandler) handleMediaInputGet(w http.ResponseWriter, r *http.Request, id string) {
	_, apiErr := h.authenticate(r, authOptions{allowSignedQuery: true, requireClientScope: true})
	if apiErr != nil {
		h.writeAPIError(w, r, apiErr)
		return
	}
	if h.ports.Media == nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "media port unavailable"))
		return
	}
	mf, openErr := h.ports.Media.OpenMediaInput(r.Context(), id)
	if openErr != nil {
		h.writeAPIError(w, r, openErr)
		return
	}
	h.serveMediaFile(w, r, id, "private, no-store", mf)
}

func (h *gatewayHandler) handleMediaInputUpload(w http.ResponseWriter, r *http.Request, id string) {
	caller, apiErr := h.authenticate(r, authOptions{requireClientScope: true})
	if apiErr != nil {
		h.writeAPIError(w, r, apiErr)
		return
	}
	if r.ContentLength > maxMediaUploadSize {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodePayloadTooLarge, fmt.Sprintf("the body exceeds %d bytes", maxMediaUploadSize)))
		return
	}
	if h.ports.Media == nil {
		h.writeAPIError(w, r, protocol.NewApiError(protocol.BizCodeServiceUnavailable, "media port unavailable"))
		return
	}
	limited := io.LimitReader(r.Body, maxMediaUploadSize+1)
	res, uploadErr := h.ports.Media.UploadMediaInput(r.Context(), id, r.Header.Get("Content-Type"), limited)
	if uploadErr != nil {
		h.writeAPIError(w, r, uploadErr)
		return
	}
	writeEnvelope(w, protocol.EnvelopeRawOK(res).WithTraceID(caller.TraceID))
}
