package note

import (
	"encoding/json"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	// ManifestSchemaVersion is the current manifest schema version for directory-backed notes.
	ManifestSchemaVersion uint32 = 1
	// TitleMaxLen is the maximum UTF-16 code-unit length for a note title.
	TitleMaxLen = 200
	// ManifestKind is the reserved manifest identifier documenting canonical relative zones.
	ManifestKind = "vibevalley.note"
)

// NoteManifest is the on-disk `<storage>/note/<id>/manifest.json`.
type NoteManifest struct {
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
func DefaultManifest(id string, noteType protocol.NoteType, title string) NoteManifest {
	spec := protocol.TypeSpec(noteType)
	return NoteManifest{
		SchemaVersion: ManifestSchemaVersion,
		ID:            id,
		NoteType:      noteType,
		Title:         title,
		Entry:         spec.EntryPath,
		Files:         []string{spec.EntryPath},
	}
}

// TitleProblem validates a note title; returns ("", false) when valid.
func TitleProblem(title string) (string, bool) {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return "note title cannot be empty", true
	}
	if utf16Len(trimmed) > TitleMaxLen {
		return fmt.Sprintf("note title exceeds %d characters", TitleMaxLen), true
	}
	return "", false
}

// ValidateManifest validates structural invariants of a decoded `manifest.json`.
func ValidateManifest(m *NoteManifest) error {
	if m == nil {
		return invalidInputErr("manifest is nil", nil)
	}
	if m.SchemaVersion != ManifestSchemaVersion {
		return invalidInputErr(fmt.Sprintf("unsupported manifest schemaVersion %d", m.SchemaVersion), nil)
	}
	if strings.TrimSpace(m.ID) == "" {
		return invalidInputErr("manifest.id cannot be empty", nil)
	}
	if problem, bad := TitleProblem(m.Title); bad {
		return invalidInputErr(problem, nil)
	}
	entryZone, err := ValidateNotePath(m.Entry)
	if err != nil {
		return err
	}
	if entryZone != NotePathZoneStructure {
		return invalidInputErr("manifest.entry must reside under structure/", nil)
	}
	for _, f := range m.Files {
		zone, err := ValidateNotePath(f)
		if err != nil {
			return err
		}
		if zone == NotePathZoneManifest {
			return invalidInputErr("manifest.files cannot list manifest.json", nil)
		}
	}
	return nil
}

// ParseManifest parses and validates `manifest.json` UTF-8 text.
func ParseManifest(raw string) (NoteManifest, error) {
	var m NoteManifest
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return NoteManifest{}, invalidInputErr("invalid manifest.json", err)
	}
	if m.Files == nil {
		m.Files = []string{}
	}
	if err := ValidateManifest(&m); err != nil {
		return NoteManifest{}, err
	}
	return m, nil
}

// SerializeManifest validates and serializes a NoteManifest as pretty JSON with trailing newline.
func SerializeManifest(m *NoteManifest) (string, error) {
	if err := ValidateManifest(m); err != nil {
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

// FormatDirectorySummary formats a concise Markdown directory summary for agent/CLI inspection.
func FormatDirectorySummary(title string, noteType protocol.NoteType, seq int64, files []protocol.NoteFileMeta) string {
	header := fmt.Sprintf("# %s\n\ntype: %s · seq: %d · files: %d", title, noteType, seq, len(files))
	if len(files) == 0 {
		return header + "\n\n(empty directory)"
	}
	var b strings.Builder
	b.WriteString(header)
	b.WriteString("\n\n## Files\n\n")
	for i, f := range files {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "- `%s` (%s, %d B)", f.Path, f.Mime, f.Size)
	}
	return b.String()
}
