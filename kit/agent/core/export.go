package core

import (
	"context"
	"encoding/json"

	"vibevalley.dev/vibevalley/kit/agent/durable"
)

const verdictDocKind = "pi.verdict"

func sanitizeCoreDoc(doc durable.Document, sliced bool) (*durable.Document, error) {
	if !sliced {
		return &doc, nil
	}
	if doc.DocKind == InboxDoc.Kind || doc.DocKind == verdictDocKind {
		return nil, nil
	}
	if doc.DocKind == GovernanceDoc.Kind {
		var gov GovernanceState
		_ = json.Unmarshal(doc.State, &gov)
		gov.PendingPermissions = nil
		gov.LastRubricVerdict = nil
		encoded, err := json.Marshal(gov)
		if err != nil {
			return nil, durable.WrapError(durable.ErrJSON, "encode sanitized governance doc", err)
		}
		doc.State = encoded
	}
	return &doc, nil
}

// ExportConversationTo exports a conversation into dest, dropping live inbox/verdict docs
// and scrubbing pending governance state when sliced via opts.AtSeq.
func ExportConversationTo(ctx context.Context, src *durable.Store, convID string, dest *durable.Store, opts durable.ExportOptions) (durable.ExportManifest, error) {
	return src.ExportConversationFiltered(ctx, convID, dest, opts, sanitizeCoreDoc)
}

// ExportConversationJSONL exports a conversation to a JSONL directory, sanitizing live docs when sliced.
func ExportConversationJSONL(ctx context.Context, src *durable.Store, convID, destDir string, opts durable.ExportOptions) (durable.ExportManifest, error) {
	return src.ExportConversationJSONLFiltered(ctx, convID, destDir, opts, sanitizeCoreDoc)
}
