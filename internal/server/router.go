package server

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/actor"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/server/gateway"
)

// Router implements gateway.Server with exhaustive dispatch across all
// protocol.EndpointId ops, 3 NativeEndpointId ops, and 7 SubscriptionId streams.
type Router struct {
	d        routerDeps
	handlers []endpointBinding
	subMu    sync.Mutex
	subSeq   uint64
	subCan   map[uint64]context.CancelFunc
}

func newRouter(d routerDeps) *Router {
	r := &Router{
		d:      d,
		subCan: make(map[uint64]context.CancelFunc),
	}
	r.registerEndpoints()
	return r
}

// Feed returns the lock-free 6-slice StateFeed.
func (r *Router) Feed() *feed.StateFeed {
	return r.d.store.Feed
}

// Call executes an RPC op through gateway.RunRPC (trace ID, observer, fault gate, RBAC, dispatch).
func (r *Router) Call(ctx context.Context, caller gateway.CallerContext, op string, payload json.RawMessage) protocol.Envelope {
	ctx = actor.With(ctx, r.actorFromCaller(caller))
	return gateway.RunRPC(ctx, r.d.meta, caller, op, payload, r.dispatchEndpoint, r.dispatchNative)
}

// CloseSubscriptions cancels all active streaming subscriptions.
func (r *Router) CloseSubscriptions() {
	r.subMu.Lock()
	cancels := r.subCan
	r.subCan = make(map[uint64]context.CancelFunc)
	r.subMu.Unlock()
	for _, fn := range cancels {
		fn()
	}
}

// Subscribe opens a streaming subscription for any of the 7 protocol.SubscriptionIds.
func (r *Router) Subscribe(ctx context.Context, caller gateway.CallerContext, name string, payload json.RawMessage) (<-chan gateway.LiveEvent, func(), *protocol.ApiError) {
	id, ok := protocol.SubscriptionIdFromName(name)
	if !ok {
		return nil, nil, protocol.NewApiError(protocol.BizCodeRouteNotFound, "unknown subscription "+name)
	}
	spec := id.Spec()
	if denied := gateway.CheckSubscribe(caller, name, spec.Can); denied != nil {
		return nil, nil, denied.ApiErr()
	}
	ctx = actor.With(ctx, r.actorFromCaller(caller))

	var filter subFilterPayload
	if len(payload) > 0 {
		_ = json.Unmarshal(payload, &filter)
	}
	targetID := filter.entityID()

	if err := r.checkSubscribeAccess(ctx, id, targetID); err != nil {
		return nil, nil, err
	}

	subCtx, rawCancel := context.WithCancel(ctx)
	r.subMu.Lock()
	r.subSeq++
	subID := r.subSeq
	if r.subCan == nil {
		r.subCan = make(map[uint64]context.CancelFunc)
	}
	cancel := func() {
		rawCancel()
		r.subMu.Lock()
		delete(r.subCan, subID)
		r.subMu.Unlock()
	}
	r.subCan[subID] = rawCancel
	r.subMu.Unlock()

	ch := make(chan gateway.LiveEvent, 16)

	// Note subscriptions listen to real NoteService change notifications instead of SliceKindCollab.
	if id == protocol.SubscriptionNotePresenceFollow {
		presCh, unsubPres := r.d.note.Manager().SubscribePresence()
		r.d.store.Tasks.Go("sub."+name, func(taskCtx context.Context) {
			defer close(ch)
			defer unsubPres()
			defer cancel()

			peers := r.d.note.Manager().PresenceSnapshot(protocol.NoteId(targetID))
			initData, _ := json.Marshal(protocol.NotePresenceEvent{
				Tag:   protocol.NotePresenceEventTagSnapshot,
				Peers: peers,
			})
			select {
			case ch <- gateway.LiveEvent{Event: name, Data: initData}:
			case <-subCtx.Done():
				return
			case <-taskCtx.Done():
				return
			}
			for {
				select {
				case <-subCtx.Done():
					return
				case <-taskCtx.Done():
					return
				case notif, open := <-presCh:
					if !open {
						return
					}
					if targetID != "" && string(notif.NoteID) != targetID {
						continue
					}
					data, err := json.Marshal(notif.Event)
					if err != nil {
						continue
					}
					select {
					case ch <- gateway.LiveEvent{Event: name, Data: data}:
					case <-subCtx.Done():
						return
					case <-taskCtx.Done():
						return
					}
				}
			}
		})
		return ch, cancel, nil
	}

	if id == protocol.SubscriptionNoteFollow || id == protocol.SubscriptionNoteSuggestionFollow {
		noteCh, unsubNotes := r.d.note.SubscribeChanges()
		r.d.store.Tasks.Go("sub."+name, func(taskCtx context.Context) {
			defer close(ch)
			defer unsubNotes()
			defer cancel()

			emitNote := func(changedID string) bool {
				if targetID != "" && changedID != "*" && changedID != targetID {
					return true
				}
				var data json.RawMessage
				if targetID != "" {
					if n, apiErr := r.d.note.Get(taskCtx, targetID); apiErr == nil {
						data, _ = json.Marshal(n)
					}
				}
				if len(data) == 0 {
					data, _ = json.Marshal(struct {
						NoteID string `json:"noteId"`
						Event  string `json:"event"`
					}{NoteID: changedID, Event: name})
				}
				select {
				case ch <- gateway.LiveEvent{Event: name, Data: data}:
					return true
				case <-subCtx.Done():
					return false
				case <-taskCtx.Done():
					return false
				}
			}

			if !emitNote(targetID) {
				return
			}
			for {
				select {
				case <-subCtx.Done():
					return
				case <-taskCtx.Done():
					return
				case changedID, open := <-noteCh:
					if !open {
						return
					}
					if !emitNote(changedID) {
						return
					}
				}
			}
		})
		return ch, cancel, nil
	}

	sliceKind := protocol.SliceKindCollab
	switch id {
	case protocol.SubscriptionChannelFollow, protocol.SubscriptionChannelReports:
		sliceKind = protocol.SliceKindCollab
	case protocol.SubscriptionSessionWatch:
		sliceKind = protocol.SliceKindSessions
	case protocol.SubscriptionIssueWatch:
		sliceKind = protocol.SliceKindBoard
	}

	buildFilteredPayload := func() (int64, json.RawMessage, bool) {
		raw, found := r.d.store.Feed.SnapshotRaw(sliceKind)
		if !found {
			return 0, nil, false
		}
		if targetID == "" {
			return raw.Seq, json.RawMessage(raw.JSON), true
		}
		switch id {
		case protocol.SubscriptionIssueWatch:
			snap := r.d.store.Feed.Board().Load()
			if snap == nil {
				return 0, nil, false
			}
			for _, iss := range snap.Data.Issues {
				if iss.Id == targetID {
					b, _ := json.Marshal(iss)
					return snap.Seq, b, true
				}
			}
			return snap.Seq, nil, false
		case protocol.SubscriptionSessionWatch:
			snap := r.d.store.Feed.Sessions().Load()
			if snap == nil {
				return 0, nil, false
			}
			for _, sv := range snap.Data.Sessions {
				if sv.Id == targetID {
					b, _ := json.Marshal(sv)
					return snap.Seq, b, true
				}
			}
			return snap.Seq, nil, false
		case protocol.SubscriptionChannelFollow, protocol.SubscriptionChannelReports:
			snap := r.d.store.Feed.Collab().Load()
			if snap == nil || snap.Data.Chat == nil {
				return 0, nil, false
			}
			for _, chItem := range snap.Data.Chat.Channels {
				if chItem.Id == targetID {
					b, _ := json.Marshal(chItem)
					return snap.Seq, b, true
				}
			}
			return snap.Seq, nil, false
		default:
			return raw.Seq, json.RawMessage(raw.JSON), true
		}
	}

	wake, unsub, _ := r.d.store.Feed.SubscribeKind(sliceKind)
	r.d.store.Tasks.Go("sub."+name, func(taskCtx context.Context) {
		defer close(ch)
		defer unsub()
		defer cancel()

		var lastSeq int64 = -1
		emitIfChanged := func() bool {
			seq, data, ok := buildFilteredPayload()
			if !ok || seq <= lastSeq || len(data) == 0 {
				return true
			}
			lastSeq = seq
			select {
			case ch <- gateway.LiveEvent{Event: name, Data: data}:
				return true
			case <-subCtx.Done():
				return false
			case <-taskCtx.Done():
				return false
			}
		}

		if !emitIfChanged() {
			return
		}
		for {
			select {
			case <-subCtx.Done():
				return
			case <-taskCtx.Done():
				return
			case _, open := <-wake:
				if !open {
					return
				}
				if !emitIfChanged() {
					return
				}
			}
		}
	})
	return ch, cancel, nil
}

func (r *Router) dispatchNative(ctx context.Context, _ gateway.CallerContext, id protocol.NativeEndpointId, payload json.RawMessage) (json.RawMessage, *protocol.ApiError) {
	switch id {
	case protocol.NativeEndpointAttachmentFile:
		req, err := gateway.DecodeInput[protocol.AttachmentFileInput](payload)
		if err != nil {
			return nil, err
		}
		mf, err := r.d.media.OpenAttachment(ctx, req.Id)
		if err != nil {
			return nil, err
		}
		return gateway.EncodeResult(protocol.AttachmentFile{
			Path: filepath.Join(env.HomeSubdirAttachments.PathUnder(r.d.store.Home), "attachments", req.Id),
			Type: mf.ContentType,
			Name: req.Id,
		})
	case protocol.NativeEndpointMediaInputFile:
		req, err := gateway.DecodeInput[protocol.MediaInputFileInput](payload)
		if err != nil {
			return nil, err
		}
		mf, err := r.d.media.OpenMediaInput(ctx, req.Id)
		if err != nil {
			return nil, err
		}
		return gateway.EncodeResult(protocol.AttachmentFile{
			Path: r.d.media.MediaInputLocalPath(req.Id),
			Type: mf.ContentType,
			Name: req.Id,
		})
	case protocol.NativeEndpointMediaInputUploadFile:
		req, err := gateway.DecodeInput[protocol.MediaInputUploadFileInput](payload)
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(req.Path) == "" {
			return nil, protocol.NewApiError(protocol.BizCodeInvalidInput, "path is required")
		}
		f, openErr := os.Open(req.Path)
		if openErr != nil {
			return nil, protocol.NewApiError(protocol.BizCodeNotFound, openErr.Error())
		}
		defer f.Close()
		return r.d.media.UploadMediaInput(ctx, req.Id, "application/octet-stream", f)
	default:
		return nil, protocol.NewApiError(protocol.BizCodeRouteNotFound, "unknown native endpoint")
	}
}

func (r *Router) dispatchEndpoint(ctx context.Context, caller gateway.CallerContext, id protocol.EndpointId, payload json.RawMessage) (json.RawMessage, *protocol.ApiError) {
	if id >= 0 && int(id) < len(r.handlers) && r.handlers[id].callJSON != nil {
		return r.handlers[id].callJSON(ctx, caller, payload)
	}
	return nil, protocol.NewApiError(protocol.BizCodeRouteNotFound, "unhandled endpoint")
}
