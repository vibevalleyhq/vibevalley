package note

import (
	"encoding/json"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	// MediaSchemaVersion is the current schema version for structure/media.json.
	MediaSchemaVersion uint32 = 1
	// MediaFilePath is the canonical entry path for NoteTypeMedia.
	MediaFilePath = "structure/media.json"
)

// MediaDocumentItem is one media storyboard/gallery/transcript item inside structure/media.json.
type MediaDocumentItem struct {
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

func (item MediaDocumentItem) MarshalJSON() ([]byte, error) {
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

func (item *MediaDocumentItem) UnmarshalJSON(data []byte) error {
	type alias MediaDocumentItem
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
	*item = MediaDocumentItem(dec)
	item.Extra = extra
	return nil
}

// MediaDocument is the canonical `structure/media.json` document schema for NoteTypeMedia.
type MediaDocument struct {
	Version     uint32                     `json:"version"`
	Title       string                     `json:"title"`
	MediaKind   string                     `json:"mediaKind"`
	Caption     string                     `json:"caption"`
	DurationSec *float64                   `json:"durationSec,omitempty"`
	PosterAsset *string                    `json:"posterAsset,omitempty"`
	Items       []MediaDocumentItem        `json:"items,omitempty"`
	Annotations []protocol.MediaAnnotation `json:"annotations,omitempty"`
	Extra       map[string]json.RawMessage `json:"-"`
}

var mediaDocKnownKeys = map[string]struct{}{
	"version": {}, "title": {}, "mediaKind": {}, "caption": {},
	"durationSec": {}, "posterAsset": {}, "items": {}, "annotations": {},
}

// DefaultMediaDocument constructs an empty MediaDocument with default version and mediaKind.
func DefaultMediaDocument() MediaDocument {
	return MediaDocument{
		Version:   MediaSchemaVersion,
		MediaKind: "audio",
	}
}

func (doc MediaDocument) MarshalJSON() ([]byte, error) {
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

func (doc *MediaDocument) UnmarshalJSON(data []byte) error {
	type alias MediaDocument
	dec := alias{Version: MediaSchemaVersion, MediaKind: "audio"}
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
	*doc = MediaDocument(dec)
	doc.Extra = extra
	if strings.TrimSpace(doc.MediaKind) == "" {
		doc.MediaKind = "audio"
	}
	return nil
}

// ParseMediaDocument parses `structure/media.json` into a strongly-typed MediaDocument.
func ParseMediaDocument(raw string) (MediaDocument, error) {
	var doc MediaDocument
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return MediaDocument{}, invalidInputErr("invalid media.json", err)
	}
	if strings.TrimSpace(doc.MediaKind) == "" {
		doc.MediaKind = "audio"
	}
	return doc, nil
}

// SerializeMediaDocument serializes a MediaDocument to canonical pretty JSON with trailing newline.
func SerializeMediaDocument(doc *MediaDocument) (string, error) {
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", internalErr("serialize media.json failed", err)
	}
	return string(b) + "\n", nil
}

// CollectMediaAnnotations collects all root and per-item MediaAnnotation entries from a MediaDocument.
func CollectMediaAnnotations(doc *MediaDocument) []protocol.MediaAnnotation {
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
func ExtractMediaLinks(doc *MediaDocument) []protocol.NoteLinkRef {
	if doc == nil {
		return nil
	}
	var out []protocol.NoteLinkRef
	out = append(out, ExtractMarkdownLinks(doc.Title)...)
	out = append(out, ExtractMarkdownLinks(doc.Caption)...)
	for _, item := range doc.Items {
		if item.Title != nil {
			out = append(out, ExtractMarkdownLinks(*item.Title)...)
		}
		if item.Caption != nil {
			out = append(out, ExtractMarkdownLinks(*item.Caption)...)
		}
	}
	anns := CollectMediaAnnotations(doc)
	out = append(out, ExtractAnnotationLinks(anns)...)
	return DedupLinks(out)
}
