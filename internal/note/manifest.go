package note

import (
	"encoding/json"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	// ManifestSchemaVersion is the current manifest schema version for directory-backed notes.
	manifestSchemaVersion uint32 = 1
	// TitleMaxLen is the maximum UTF-16 code-unit length for a note title.
	titleMaxLen = 200
)

// NoteManifest is the on-disk `<storage>/note/<id>/manifest.json`.
type noteManifest struct {
	SchemaVersion uint32                     `json:"schemaVersion"`
	ID            string                     `json:"id"`
	NoteType      protocol.NoteType          `json:"noteType"`
	Title         string                     `json:"title"`
	Entry         string                     `json:"entry"`
	Files         []string                   `json:"files"`
	Meta          map[string]json.RawMessage `json:"meta,omitempty"`
	InTree        *bool                      `json:"inTree,omitempty"`
}

// DefaultManifest constructs a default manifest for a newly created note directory.
func defaultManifest(id string, noteType protocol.NoteType, title string) noteManifest {
	spec := protocol.TypeSpec(noteType)
	return noteManifest{
		SchemaVersion: manifestSchemaVersion,
		ID:            id,
		NoteType:      noteType,
		Title:         title,
		Entry:         spec.EntryPath,
		Files:         []string{spec.EntryPath},
	}
}

// TitleProblem validates a note title; returns ("", false) when valid.
func titleProblem(title string) (string, bool) {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return "note title cannot be empty", true
	}
	if utf16Len(trimmed) > titleMaxLen {
		return fmt.Sprintf("note title exceeds %d characters", titleMaxLen), true
	}
	return "", false
}

// ValidateManifest validates structural invariants of a decoded `manifest.json`.
func validateManifest(m *noteManifest) error {
	if m == nil {
		return invalidInputErr("manifest is nil", nil)
	}
	if m.SchemaVersion != manifestSchemaVersion {
		return invalidInputErr(fmt.Sprintf("unsupported manifest schemaVersion %d", m.SchemaVersion), nil)
	}
	if strings.TrimSpace(m.ID) == "" {
		return invalidInputErr("manifest.id cannot be empty", nil)
	}
	if problem, bad := titleProblem(m.Title); bad {
		return invalidInputErr(problem, nil)
	}
	entryZone, err := validateNotePath(m.Entry)
	if err != nil {
		return err
	}
	if entryZone != notePathZoneStructure {
		return invalidInputErr("manifest.entry must reside under structure/", nil)
	}
	for _, f := range m.Files {
		zone, err := validateNotePath(f)
		if err != nil {
			return err
		}
		if zone == notePathZoneManifest {
			return invalidInputErr("manifest.files cannot list manifest.json", nil)
		}
	}
	return nil
}

// ParseManifest parses and validates `manifest.json` UTF-8 text.
func parseManifest(raw string) (noteManifest, error) {
	var m noteManifest
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return noteManifest{}, invalidInputErr("invalid manifest.json", err)
	}
	if m.Files == nil {
		m.Files = []string{}
	}
	if err := validateManifest(&m); err != nil {
		return noteManifest{}, err
	}
	return m, nil
}

// SerializeManifest validates and serializes a NoteManifest as pretty JSON with trailing newline.
func serializeManifest(m *noteManifest) (string, error) {
	if err := validateManifest(m); err != nil {
		return "", err
	}
	cp := *m
	if cp.Files == nil {
		cp.Files = []string{}
	}
	if len(cp.Meta) == 0 {
		cp.Meta = nil
	}
	b, err := json.MarshalIndent(cp, "", "  ")
	if err != nil {
		return "", internalErr("serialize manifest.json failed", err)
	}
	return string(b) + "\n", nil
}
