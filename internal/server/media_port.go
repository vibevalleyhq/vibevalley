package server

import (
	"context"
	"encoding/json"
	"io"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	svcmedia "vibevalley.dev/vibevalley/internal/server/svc/media"
	svcnote "vibevalley.dev/vibevalley/internal/server/svc/note"
)

// mediaPortAdapter is the L4 HTTP adapter implementing gateway.MediaPort by combining
// svc/media (attachments & media inputs) and svc/note (note covers & HTML export)
// without coupling svc/media to note callbacks.
type mediaPortAdapter struct {
	media *svcmedia.Service
	note  *svcnote.Service
}

var _ gateway.MediaPort = mediaPortAdapter{}

func (a mediaPortAdapter) OpenAttachment(ctx context.Context, id string) (*gateway.MediaFile, *protocol.ApiError) {
	return a.media.OpenAttachment(ctx, id)
}

func (a mediaPortAdapter) OpenMediaInput(ctx context.Context, id string) (*gateway.MediaFile, *protocol.ApiError) {
	return a.media.OpenMediaInput(ctx, id)
}

func (a mediaPortAdapter) UploadMediaInput(ctx context.Context, id, contentType string, body io.Reader) (json.RawMessage, *protocol.ApiError) {
	return a.media.UploadMediaInput(ctx, id, contentType, body)
}

func (a mediaPortAdapter) OpenNoteCover(ctx context.Context, id string) (*gateway.MediaFile, *protocol.ApiError) {
	if a.note == nil {
		return nil, protocol.NewApiError(protocol.BizCodeNoteNotFound, "note service unavailable")
	}
	return a.note.OpenCover(ctx, id)
}

func (a mediaPortAdapter) ExportNoteHTML(ctx context.Context, id string) (string, *protocol.ApiError) {
	if a.note == nil {
		return "", protocol.NewApiError(protocol.BizCodeNoteNotFound, "note service unavailable")
	}
	return a.note.ExportHTMLContent(ctx, id)
}
