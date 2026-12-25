package note

import (
	"encoding/json"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	// MediaSchemaVersion is the current schema version for structure/media.json.
	mediaSchemaVersion uint32 = 1
	// MediaFilePath is the canonical entry path for NoteTypeMedia.
	mediaFilePath = "structure/media.json"
)

// MediaDocumentItem is one media storyboard/gallery/transcript item inside structure/media.json.
type mediaDocumentItem struct {
	ID          string                     `json:"id"`
	Kind        *string                    `json:"kind,omitempty"`
	Src         *string                    `json:"src,omitempty"`
	Title       *string                    `json:"title,omitempty"`
	Caption     *string                    `json:"caption,omitempty"`
	DurationSec *float64                   `json:"durationSec,omitempty"`
	PosterAsset *string                    `json:"posterAsset,omitempty"`
	Annotations []protocol.MediaAnnotation `json:"annotations,omitempty"`
	Extra       map[string]json.RawMessage `json:"-"`
}

var mediaItemKnownKeys = map[string]struct{}{
	"id": {}, "kind": {}, "src": {}, "title": {}, "caption": {},
	"durationSec": {}, "posterAsset": {}, "annotations": {},
}

func (item mediaDocumentItem) MarshalJSON() ([]byte, error) {
	m := make(map[string]json.RawMessage, len(item.Extra)+8)
	for k, v := range item.Extra {
		if _, known := mediaItemKnownKeys[k]; !known {
			m[k] = v
		}
	}
	var err error
	if m["id"], err = json.Marshal(item.ID); err != nil {
		return nil, err
	}
	if item.Kind != nil {
		if m["kind"], err = json.Marshal(*item.Kind); err != nil {
			return nil, err
		}
	}
	if item.Src != nil {
		if m["src"], err = json.Marshal(*item.Src); err != nil {
			return nil, err
		}
	}
	if item.Title != nil {
		if m["title"], err = json.Marshal(*item.Title); err != nil {
			return nil, err
		}
	}
	if item.Caption != nil {
		if m["caption"], err = json.Marshal(*item.Caption); err != nil {
			return nil, err
		}
	}
	if item.DurationSec != nil {
		if m["durationSec"], err = json.Marshal(*item.DurationSec); err != nil {
			return nil, err
		}
	}
	if item.PosterAsset != nil {
		if m["posterAsset"], err = json.Marshal(*item.PosterAsset); err != nil {
			return nil, err
		}
	}
	if len(item.Annotations) > 0 {
		if m["annotations"], err = json.Marshal(item.Annotations); err != nil {
			return nil, err
		}
	}
	return json.Marshal(m)
}

func (item *mediaDocumentItem) UnmarshalJSON(data []byte) error {
	type alias mediaDocumentItem
	var dec alias
	if err := json.Unmarshal(data, &dec); err != nil {
		return err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	var extra map[string]json.RawMessage
	for k, v := range raw {
		if _, known := mediaItemKnownKeys[k]; !known {
			if extra == nil {
				extra = make(map[string]json.RawMessage)
			}
			extra[k] = v
		}
	}
	*item = mediaDocumentItem(dec)
	item.Extra = extra
	return nil
}

// MediaDocument is the canonical `structure/media.json` document schema for NoteTypeMedia.
type mediaDocument struct {
	Version     uint32                     `json:"version"`
	Title       string                     `json:"title"`
	MediaKind   string                     `json:"mediaKind"`
	Caption     string                     `json:"caption"`
	DurationSec *float64                   `json:"durationSec,omitempty"`
	PosterAsset *string                    `json:"posterAsset,omitempty"`
	Items       []mediaDocumentItem        `json:"items,omitempty"`
	Annotations []protocol.MediaAnnotation `json:"annotations,omitempty"`
	Extra       map[string]json.RawMessage `json:"-"`
}

var mediaDocKnownKeys = map[string]struct{}{
	"version": {}, "title": {}, "mediaKind": {}, "caption": {},
	"durationSec": {}, "posterAsset": {}, "items": {}, "annotations": {},
}

func (doc mediaDocument) MarshalJSON() ([]byte, error) {
	m := make(map[string]json.RawMessage, len(doc.Extra)+8)
	for k, v := range doc.Extra {
		if _, known := mediaDocKnownKeys[k]; !known {
			m[k] = v
		}
	}
	var err error
	if m["version"], err = json.Marshal(doc.Version); err != nil {
		return nil, err
	}
	if m["title"], err = json.Marshal(doc.Title); err != nil {
		return nil, err
	}
	if m["mediaKind"], err = json.Marshal(doc.MediaKind); err != nil {
		return nil, err
	}
	if m["caption"], err = json.Marshal(doc.Caption); err != nil {
		return nil, err
	}
	if doc.DurationSec != nil {
		if m["durationSec"], err = json.Marshal(*doc.DurationSec); err != nil {
			return nil, err
		}
	}
	if doc.PosterAsset != nil {
		if m["posterAsset"], err = json.Marshal(*doc.PosterAsset); err != nil {
			return nil, err
		}
	}
	if len(doc.Items) > 0 {
		if m["items"], err = json.Marshal(doc.Items); err != nil {
			return nil, err
		}
	}
	if len(doc.Annotations) > 0 {
		if m["annotations"], err = json.Marshal(doc.Annotations); err != nil {
			return nil, err
		}
	}
	return json.Marshal(m)
}

func (doc *mediaDocument) UnmarshalJSON(data []byte) error {
	type alias mediaDocument
	dec := alias{Version: mediaSchemaVersion, MediaKind: "audio"}
	if err := json.Unmarshal(data, &dec); err != nil {
		return err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	var extra map[string]json.RawMessage
	for k, v := range raw {
		if _, known := mediaDocKnownKeys[k]; !known {
			if extra == nil {
				extra = make(map[string]json.RawMessage)
			}
			extra[k] = v
		}
	}
	*doc = mediaDocument(dec)
	doc.Extra = extra
	if strings.TrimSpace(doc.MediaKind) == "" {
		doc.MediaKind = "audio"
	}
	return nil
}

// ParseMediaDocument parses `structure/media.json` into a strongly-typed MediaDocument.
func parseMediaDocument(raw string) (mediaDocument, error) {
	var doc mediaDocument
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return mediaDocument{}, invalidInputErr("invalid media.json", err)
	}
	if strings.TrimSpace(doc.MediaKind) == "" {
		doc.MediaKind = "audio"
	}
	return doc, nil
}

// CollectMediaAnnotations collects all root and per-item MediaAnnotation entries from a MediaDocument.
func collectMediaAnnotations(doc *mediaDocument) []protocol.MediaAnnotation {
	if doc == nil {
		return nil
	}
	out := append([]protocol.MediaAnnotation(nil), doc.Annotations...)
	for _, item := range doc.Items {
		out = append(out, item.Annotations...)
	}
	return out
}

// ExtractMediaLinks extracts typed wikilinks and `#NN` issue references from a MediaDocument's text fields.
func extractMediaLinks(doc *mediaDocument) []protocol.NoteLinkRef {
	if doc == nil {
		return nil
	}
	var out []protocol.NoteLinkRef
	out = append(out, extractMarkdownLinks(doc.Title)...)
	out = append(out, extractMarkdownLinks(doc.Caption)...)
	for _, item := range doc.Items {
		if item.Title != nil {
			out = append(out, extractMarkdownLinks(*item.Title)...)
		}
		if item.Caption != nil {
			out = append(out, extractMarkdownLinks(*item.Caption)...)
		}
	}
	anns := collectMediaAnnotations(doc)
	out = append(out, extractAnnotationLinks(anns)...)
	return dedupLinks(out)
}
