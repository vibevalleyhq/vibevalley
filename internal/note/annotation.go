package note

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// DocAnnotationEntry is a flattened reference to a MediaAnnotation inside a DocDocument.
type DocAnnotationEntry struct {
	BlockID    string
	AssetSrc   string
	Annotation protocol.MediaAnnotation
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	if v < 0 {
		v = 0
	} else if v > 1 {
		v = 1
	}
	return math.Round(v*10_000.0) / 10_000.0
}

// NormalizeRect clamps a normalized rectangle into [0, 1] with x + w <= 1 and y + h <= 1.
func NormalizeRect(rect protocol.MediaAnnotationRect) protocol.MediaAnnotationRect {
	x := clamp01(float64(rect.X))
	y := clamp01(float64(rect.Y))
	w := clamp01(math.Min(float64(rect.W), 1.0-x))
	h := clamp01(math.Min(float64(rect.H), 1.0-y))
	return protocol.MediaAnnotationRect{
		X: protocol.JsNumber(x),
		Y: protocol.JsNumber(y),
		W: protocol.JsNumber(w),
		H: protocol.JsNumber(h),
	}
}

// NormalizePoint clamps a normalized point into [0, 1].
func NormalizePoint(point protocol.MediaAnnotationPoint) protocol.MediaAnnotationPoint {
	return protocol.MediaAnnotationPoint{
		X: protocol.JsNumber(clamp01(float64(point.X))),
		Y: protocol.JsNumber(clamp01(float64(point.Y))),
	}
}

func cleanOptStr(raw *string) *string {
	if raw == nil {
		return nil
	}
	t := strings.TrimSpace(*raw)
	if t == "" {
		return nil
	}
	return &t
}

func cleanOptIssueID(raw *protocol.IssueId) *protocol.IssueId {
	if raw == nil {
		return nil
	}
	t := strings.TrimSpace(string(*raw))
	if t == "" {
		return nil
	}
	id := protocol.IssueId(t)
	return &id
}

// NextAnnotationNumber returns one past the highest annotation number currently in use.
func NextAnnotationNumber(existing []protocol.MediaAnnotation) uint32 {
	var maxNum uint32
	for _, a := range existing {
		if a.Number > maxNum {
			maxNum = a.Number
		}
	}
	if maxNum == math.MaxUint32 {
		return maxNum
	}
	return maxNum + 1
}

// NormalizeAnnotation validates, normalizes coordinates, and assigns stable id / number / timestamps.
func NormalizeAnnotation(
	input protocol.MediaAnnotation,
	existing []protocol.MediaAnnotation,
	generatedID string,
	now int64,
) (protocol.MediaAnnotation, error) {
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return protocol.MediaAnnotation{}, invalidInputErr("annotation title cannot be empty", nil)
	}
	id := strings.TrimSpace(input.ID)
	if id == "" {
		id = generatedID
	}

	var prior *protocol.MediaAnnotation
	for i := range existing {
		if existing[i].ID == id {
			prior = &existing[i]
			break
		}
	}

	var number uint32
	switch {
	case input.Number > 0:
		number = input.Number
	case prior != nil:
		number = prior.Number
	default:
		number = NextAnnotationNumber(existing)
	}

	rect := NormalizeRect(input.Rect)
	var to *protocol.MediaAnnotationPoint
	if input.To != nil {
		p := NormalizePoint(*input.To)
		to = &p
	}

	var kind *protocol.MediaAnnotationKind
	if input.Kind != nil {
		k := *input.Kind
		kind = &k
	} else {
		var inferred protocol.MediaAnnotationKind
		switch {
		case to != nil:
			inferred = protocol.MediaAnnotationKindArrow
		case float64(rect.W) > 0 || float64(rect.H) > 0:
			inferred = protocol.MediaAnnotationKindRect
		default:
			inferred = protocol.MediaAnnotationKindPin
		}
		kind = &inferred
	}

	author := cleanOptStr(input.Author)
	if author == nil && prior != nil && prior.Author != nil {
		a := *prior.Author
		author = &a
	}

	var createdAt *int64
	switch {
	case prior != nil && prior.CreatedAt != nil:
		v := *prior.CreatedAt
		createdAt = &v
	case input.CreatedAt != nil:
		v := *input.CreatedAt
		createdAt = &v
	default:
		v := now
		createdAt = &v
	}

	updatedAt := now
	return protocol.MediaAnnotation{
		ID:        id,
		Number:    number,
		Kind:      kind,
		Rect:      rect,
		To:        to,
		Side:      input.Side,
		Severity:  input.Severity,
		Title:     title,
		Body:      cleanOptStr(input.Body),
		Status:    input.Status,
		IssueId:   cleanOptIssueID(input.IssueId),
		BaseRowId: cleanOptStr(input.BaseRowId),
		Author:    author,
		CreatedAt: createdAt,
		UpdatedAt: &updatedAt,
	}, nil
}

// SummarizeAnnotations computes an aggregate MediaAnnotationSummary over a slice of annotations.
func SummarizeAnnotations(anns []protocol.MediaAnnotation) protocol.MediaAnnotationSummary {
	var s protocol.MediaAnnotationSummary
	for _, ann := range anns {
		s.Total++
		switch ann.Status {
		case protocol.MediaAnnotationStatusOpen:
			s.Open++
		case protocol.MediaAnnotationStatusResolved:
			s.Resolved++
		}
		switch ann.Severity {
		case protocol.MediaAnnotationSeverityP0:
			s.P0++
		case protocol.MediaAnnotationSeverityP1:
			s.P1++
		case protocol.MediaAnnotationSeverityP2:
			s.P2++
		case protocol.MediaAnnotationSeverityUx:
			s.Ux++
		}
		if ann.BaseRowId != nil && strings.TrimSpace(*ann.BaseRowId) != "" {
			s.LinkedRows++
		}
		if ann.IssueId != nil && strings.TrimSpace(string(*ann.IssueId)) != "" {
			s.LinkedIssues++
		}
	}
	return s
}

// ExtractAnnotationLinks extracts outgoing issue and wikilink references from a slice of MediaAnnotations.
func ExtractAnnotationLinks(anns []protocol.MediaAnnotation) []protocol.NoteLinkRef {
	var out []protocol.NoteLinkRef
	for _, ann := range anns {
		if ann.IssueId != nil {
			if issueID := strings.TrimSpace(string(*ann.IssueId)); issueID != "" {
				var title *string
				if t := strings.TrimSpace(ann.Title); t != "" {
					title = &t
				}
				out = append(out, protocol.NoteLinkRef{
					Kind:     protocol.EntityKindIssue,
					ID:       issueID,
					Relation: protocol.RelationKindLink,
					Title:    title,
				})
			}
		}
		out = append(out, ExtractMarkdownLinks(ann.Title)...)
		if ann.Body != nil {
			out = append(out, ExtractMarkdownLinks(*ann.Body)...)
		}
	}
	return DedupLinks(out)
}

// UpsertAnnotationInList upserts one normalized annotation into a list, sorting stably by (number, id).
func UpsertAnnotationInList(
	list *[]protocol.MediaAnnotation,
	input protocol.MediaAnnotation,
	generatedID string,
	now int64,
) (protocol.MediaAnnotation, error) {
	normalized, err := NormalizeAnnotation(input, *list, generatedID, now)
	if err != nil {
		return protocol.MediaAnnotation{}, err
	}
	replaced := false
	for i := range *list {
		if (*list)[i].ID == normalized.ID {
			(*list)[i] = normalized
			replaced = true
			break
		}
	}
	if !replaced {
		*list = append(*list, normalized)
	}
	sort.Slice(*list, func(i, j int) bool {
		if (*list)[i].Number != (*list)[j].Number {
			return (*list)[i].Number < (*list)[j].Number
		}
		return (*list)[i].ID < (*list)[j].ID
	})
	return normalized, nil
}

// DeleteAnnotationInList removes an annotation by annotationID from list.
func DeleteAnnotationInList(list *[]protocol.MediaAnnotation, annotationID string) (*protocol.MediaAnnotation, bool) {
	for i := range *list {
		if (*list)[i].ID == annotationID {
			removed := (*list)[i]
			*list = append((*list)[:i], (*list)[i+1:]...)
			return &removed, true
		}
	}
	return nil, false
}

func collectDocAnnotationsRec(blocks []protocol.DocBlock, out *[]DocAnnotationEntry) {
	for _, block := range blocks {
		switch block.Kind.Type {
		case protocol.BlockKindTypeMedia:
			if block.Kind.Media != nil && block.Kind.Media.Annotations != nil {
				for _, ann := range *block.Kind.Media.Annotations {
					*out = append(*out, DocAnnotationEntry{
						BlockID:    block.ID,
						AssetSrc:   block.Kind.Media.Src,
						Annotation: ann,
					})
				}
			}
		case protocol.BlockKindTypeCompare:
			if block.Kind.Compare != nil && block.Kind.Compare.Annotations != nil {
				for _, ann := range *block.Kind.Compare.Annotations {
					src := block.Kind.Compare.AfterAsset
					if ann.Side != nil && *ann.Side == protocol.MediaAnnotationSideBefore {
						src = block.Kind.Compare.BeforeAsset
					}
					*out = append(*out, DocAnnotationEntry{
						BlockID:    block.ID,
						AssetSrc:   src,
						Annotation: ann,
					})
				}
			}
		}
		if block.Children != nil {
			collectDocAnnotationsRec(*block.Children, out)
		}
	}
}

// CollectDocAnnotations collects every MediaAnnotation across all Media and Compare blocks.
func CollectDocAnnotations(blocks []protocol.DocBlock) []DocAnnotationEntry {
	var out []DocAnnotationEntry
	collectDocAnnotationsRec(blocks, &out)
	return out
}

// DocAnnotationSummary computes the aggregate MediaAnnotationSummary for a document, or nil when none exist.
func DocAnnotationSummary(blocks []protocol.DocBlock) *protocol.MediaAnnotationSummary {
	entries := CollectDocAnnotations(blocks)
	if len(entries) == 0 {
		return nil
	}
	anns := make([]protocol.MediaAnnotation, len(entries))
	for i, e := range entries {
		anns[i] = e.Annotation
	}
	s := SummarizeAnnotations(anns)
	return &s
}

// FindFirstBaseEmbed finds the first BaseEmbed block in a block tree, returning (noteID, sheetID, found).
func FindFirstBaseEmbed(blocks []protocol.DocBlock) (protocol.NoteId, *string, bool) {
	for _, block := range blocks {
		if block.Kind.Type == protocol.BlockKindTypeBaseEmbed && block.Kind.BaseEmbed != nil {
			if strings.TrimSpace(string(block.Kind.BaseEmbed.NoteId)) != "" {
				return block.Kind.BaseEmbed.NoteId, block.Kind.BaseEmbed.SheetId, true
			}
		}
		if block.Children != nil {
			if noteID, sheetID, ok := FindFirstBaseEmbed(*block.Children); ok {
				return noteID, sheetID, true
			}
		}
	}
	return "", nil, false
}

func findBlockAnnotationsSlot(blocks []protocol.DocBlock, blockID string) **[]protocol.MediaAnnotation {
	for i := range blocks {
		if blocks[i].ID == blockID {
			switch blocks[i].Kind.Type {
			case protocol.BlockKindTypeMedia:
				if blocks[i].Kind.Media != nil {
					return &blocks[i].Kind.Media.Annotations
				}
			case protocol.BlockKindTypeCompare:
				if blocks[i].Kind.Compare != nil {
					return &blocks[i].Kind.Compare.Annotations
				}
			}
			return nil
		}
		if blocks[i].Children != nil {
			if slot := findBlockAnnotationsSlot(*blocks[i].Children, blockID); slot != nil {
				return slot
			}
		}
	}
	return nil
}

// UpsertDocBlockAnnotation upserts a normalized MediaAnnotation onto a Media or Compare block.
func UpsertDocBlockAnnotation(
	blocks []protocol.DocBlock,
	blockID string,
	input protocol.MediaAnnotation,
	generatedID string,
	now int64,
) (protocol.MediaAnnotation, []protocol.MediaAnnotation, error) {
	slot := findBlockAnnotationsSlot(blocks, blockID)
	if slot == nil {
		return protocol.MediaAnnotation{}, nil, noteNotFoundErr(fmt.Sprintf("media or compare block `%s` not found", blockID))
	}
	if *slot == nil {
		empty := make([]protocol.MediaAnnotation, 0, 1)
		*slot = &empty
	}
	saved, err := UpsertAnnotationInList(*slot, input, generatedID, now)
	if err != nil {
		return protocol.MediaAnnotation{}, nil, err
	}
	cp := append([]protocol.MediaAnnotation(nil), (**slot)...)
	return saved, cp, nil
}

// DeleteDocBlockAnnotation deletes a MediaAnnotation from a Media or Compare block.
func DeleteDocBlockAnnotation(
	blocks []protocol.DocBlock,
	blockID string,
	annotationID string,
) (*protocol.MediaAnnotation, []protocol.MediaAnnotation, error) {
	slot := findBlockAnnotationsSlot(blocks, blockID)
	if slot == nil {
		return nil, nil, noteNotFoundErr(fmt.Sprintf("media or compare block `%s` not found", blockID))
	}
	var removed *protocol.MediaAnnotation
	if *slot != nil {
		removed, _ = DeleteAnnotationInList(*slot, annotationID)
	}
	var remaining []protocol.MediaAnnotation
	if *slot != nil && len(**slot) > 0 {
		remaining = append([]protocol.MediaAnnotation(nil), (**slot)...)
	} else {
		*slot = nil
	}
	return removed, remaining, nil
}

// MutateDocAnnotationByID mutates a specific annotation inside blockID in place; returns true when found and modified.
func MutateDocAnnotationByID(
	blocks []protocol.DocBlock,
	blockID string,
	annotationID string,
	mutate func(*protocol.MediaAnnotation) bool,
) bool {
	slot := findBlockAnnotationsSlot(blocks, blockID)
	if slot == nil || *slot == nil {
		return false
	}
	list := **slot
	for i := range list {
		if list[i].ID == annotationID {
			return mutate(&list[i])
		}
	}
	return false
}

// ExtractMediaDocAnnotations extracts all valid MediaAnnotation entries from `structure/media.json`.
func ExtractMediaDocAnnotations(raw string) []protocol.MediaAnnotation {
	doc, err := ParseMediaDocument(raw)
	if err != nil {
		return nil
	}
	return CollectMediaAnnotations(&doc)
}

func mutateMediaDocAnnotations(
	raw string,
	itemID *string,
	mutate func(*[]protocol.MediaAnnotation) (*protocol.MediaAnnotation, error),
) (string, *protocol.MediaAnnotation, []protocol.MediaAnnotation, error) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &root); err != nil {
		return "", nil, nil, invalidInputErr("invalid media.json", err)
	}
	if root == nil {
		return "", nil, nil, invalidInputErr("media.json root must be a JSON object", nil)
	}

	targetID := ""
	if itemID != nil {
		targetID = strings.TrimSpace(*itemID)
	}

	var result *protocol.MediaAnnotation
	var updatedList []protocol.MediaAnnotation

	if targetID == "" {
		var list []protocol.MediaAnnotation
		if rawAnns, ok := root["annotations"]; ok {
			_ = json.Unmarshal(rawAnns, &list)
		}
		var err error
		result, err = mutate(&list)
		if err != nil {
			return "", nil, nil, err
		}
		updatedList = append([]protocol.MediaAnnotation(nil), list...)
		if len(list) == 0 {
			delete(root, "annotations")
		} else {
			enc, err := json.Marshal(list)
			if err != nil {
				return "", nil, nil, internalErr("serialize annotations failed", err)
			}
			root["annotations"] = enc
		}
	} else {
		rawItems, ok := root["items"]
		if !ok {
			return "", nil, nil, noteNotFoundErr(fmt.Sprintf("media item `%s` not found", targetID))
		}
		var items []map[string]json.RawMessage
		if err := json.Unmarshal(rawItems, &items); err != nil {
			return "", nil, nil, noteNotFoundErr(fmt.Sprintf("media item `%s` not found", targetID))
		}
		foundIdx := -1
		for i, item := range items {
			if rawID, ok := item["id"]; ok {
				var idStr string
				if json.Unmarshal(rawID, &idStr) == nil && idStr == targetID {
					foundIdx = i
					break
				}
			}
		}
		if foundIdx < 0 {
			return "", nil, nil, noteNotFoundErr(fmt.Sprintf("media item `%s` not found", targetID))
		}
		var list []protocol.MediaAnnotation
		if rawAnns, ok := items[foundIdx]["annotations"]; ok {
			_ = json.Unmarshal(rawAnns, &list)
		}
		var err error
		result, err = mutate(&list)
		if err != nil {
			return "", nil, nil, err
		}
		updatedList = append([]protocol.MediaAnnotation(nil), list...)
		if len(list) == 0 {
			delete(items[foundIdx], "annotations")
		} else {
			enc, err := json.Marshal(list)
			if err != nil {
				return "", nil, nil, internalErr("serialize annotations failed", err)
			}
			items[foundIdx]["annotations"] = enc
		}
		encItems, err := json.Marshal(items)
		if err != nil {
			return "", nil, nil, internalErr("serialize media items failed", err)
		}
		root["items"] = encItems
	}

	encoded, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		return "", nil, nil, internalErr("serialize media.json failed", err)
	}
	return string(encoded) + "\n", result, updatedList, nil
}

// UpsertMediaDocAnnotation upserts a normalized MediaAnnotation in `structure/media.json`.
func UpsertMediaDocAnnotation(
	raw string,
	itemID *string,
	input protocol.MediaAnnotation,
	generatedID string,
	now int64,
) (string, protocol.MediaAnnotation, []protocol.MediaAnnotation, error) {
	enc, saved, list, err := mutateMediaDocAnnotations(raw, itemID, func(l *[]protocol.MediaAnnotation) (*protocol.MediaAnnotation, error) {
		a, err := UpsertAnnotationInList(l, input, generatedID, now)
		if err != nil {
			return nil, err
		}
		return &a, nil
	})
	if err != nil {
		return "", protocol.MediaAnnotation{}, nil, err
	}
	return enc, *saved, list, nil
}

// DeleteMediaDocAnnotation deletes a MediaAnnotation from `structure/media.json`.
func DeleteMediaDocAnnotation(
	raw string,
	itemID *string,
	annotationID string,
) (string, *protocol.MediaAnnotation, []protocol.MediaAnnotation, error) {
	return mutateMediaDocAnnotations(raw, itemID, func(l *[]protocol.MediaAnnotation) (*protocol.MediaAnnotation, error) {
		removed, _ := DeleteAnnotationInList(l, annotationID)
		return removed, nil
	})
}
