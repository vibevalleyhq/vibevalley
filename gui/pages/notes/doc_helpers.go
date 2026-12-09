package notes

import (
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func cloneDocBlocksSlice(blocks []protocol.DocBlock) []protocol.DocBlock {
	if len(blocks) == 0 {
		return nil
	}
	raw, err := json.Marshal(blocks)
	if err != nil {
		cp := make([]protocol.DocBlock, len(blocks))
		copy(cp, blocks)
		return cp
	}
	var out []protocol.DocBlock
	if err := json.Unmarshal(raw, &out); err != nil {
		cp := make([]protocol.DocBlock, len(blocks))
		copy(cp, blocks)
		return cp
	}
	return out
}

func syncNextBlockSeqRec(seq *int, blocks []protocol.DocBlock) {
	for _, b := range blocks {
		for _, pfx := range []string{"blk_", "b"} {
			if rest, ok := strings.CutPrefix(b.ID, pfx); ok {
				if n, err := strconv.Atoi(rest); err == nil && n >= *seq {
					*seq = n + 1
				}
			}
		}
		if b.Children != nil && len(*b.Children) > 0 {
			syncNextBlockSeqRec(seq, *b.Children)
		}
	}
}

func (st *Page) syncNextBlockSeqLocked(blocks []protocol.DocBlock) {
	syncNextBlockSeqRec(&st.NextBlockSeq, blocks)
}

func starterDocBlocksForCreatedNote(title string) []protocol.DocBlock {
	clean := strings.TrimSpace(title)
	if clean == "" {
		clean = locales.NotesEmptyTitlePlaceholder()
	}
	return []protocol.DocBlock{
		{
			ID:   "b1",
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 1, Text: clean}},
		},
		{
			ID:   "b2",
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: ""}},
		},
	}
}

func setDocBlockEditableText(blk *protocol.DocBlock, text string) {
	if blk == nil {
		return
	}
	switch blk.Kind.Type {
	case protocol.BlockKindTypeHeading:
		lvl := uint8(2)
		if blk.Kind.Heading != nil && blk.Kind.Heading.Level > 0 {
			lvl = blk.Kind.Heading.Level
		}
		blk.Kind = protocol.BlockKind{
			Type:    protocol.BlockKindTypeHeading,
			Heading: &protocol.BlockHeading{Level: lvl, Text: text},
		}
	case protocol.BlockKindTypeBulleted:
		blk.Kind = protocol.BlockKind{
			Type:     protocol.BlockKindTypeBulleted,
			Bulleted: &protocol.BlockText{Text: text},
		}
	case protocol.BlockKindTypeNumbered:
		blk.Kind = protocol.BlockKind{
			Type:     protocol.BlockKindTypeNumbered,
			Numbered: &protocol.BlockText{Text: text},
		}
	case protocol.BlockKindTypeTodo:
		checked := blk.Kind.Todo != nil && blk.Kind.Todo.Checked
		blk.Kind = protocol.BlockKind{
			Type: protocol.BlockKindTypeTodo,
			Todo: &protocol.BlockTodo{Checked: checked, Text: text},
		}
	case protocol.BlockKindTypeCallout:
		tone := protocol.CalloutToneTip
		var title *string
		if blk.Kind.Callout != nil {
			if blk.Kind.Callout.Tone != "" {
				tone = blk.Kind.Callout.Tone
			}
			title = blk.Kind.Callout.Title
		}
		blk.Kind = protocol.BlockKind{
			Type:    protocol.BlockKindTypeCallout,
			Callout: &protocol.BlockCallout{Tone: tone, Title: title, Text: text},
		}
	case protocol.BlockKindTypeQuote:
		var attr *string
		if blk.Kind.Quote != nil {
			attr = blk.Kind.Quote.Attribution
		}
		blk.Kind = protocol.BlockKind{
			Type:  protocol.BlockKindTypeQuote,
			Quote: &protocol.BlockQuote{Text: text, Attribution: attr},
		}
	case protocol.BlockKindTypeCode:
		var lang *string
		if blk.Kind.Code != nil {
			lang = blk.Kind.Code.Language
		}
		blk.Kind = protocol.BlockKind{
			Type: protocol.BlockKindTypeCode,
			Code: &protocol.BlockCode{Language: lang, Code: text},
		}
	case protocol.BlockKindTypeToggle:
		blk.Kind = protocol.BlockKind{
			Type:   protocol.BlockKindTypeToggle,
			Toggle: &protocol.BlockToggle{Title: text},
		}
	case protocol.BlockKindTypeMath:
		var disp *bool
		if blk.Kind.Math != nil {
			disp = blk.Kind.Math.Display
		}
		blk.Kind = protocol.BlockKind{
			Type: protocol.BlockKindTypeMath,
			Math: &protocol.BlockMath{Expression: text, Display: disp},
		}
	case protocol.BlockKindTypeDiagram:
		blk.Kind = protocol.BlockKind{
			Type:    protocol.BlockKindTypeDiagram,
			Diagram: &protocol.BlockDiagram{Source: text},
		}
	case protocol.BlockKindTypeEmbed:
		var meta *protocol.EmbedMeta
		if blk.Kind.Embed != nil {
			meta = blk.Kind.Embed.Meta
		}
		blk.Kind = protocol.BlockKind{
			Type:  protocol.BlockKindTypeEmbed,
			Embed: &protocol.BlockEmbed{Url: strings.TrimSpace(text), Meta: meta},
		}
	case protocol.BlockKindTypeMedia:
		mk := protocol.MediaKindImage
		src := ""
		var anns *[]protocol.MediaAnnotation
		if blk.Kind.Media != nil {
			mk = blk.Kind.Media.MediaKind
			src = blk.Kind.Media.Src
			anns = blk.Kind.Media.Annotations
		}
		capCopy := text
		blk.Kind = protocol.BlockKind{
			Type: protocol.BlockKindTypeMedia,
			Media: &protocol.BlockMedia{
				MediaKind:   mk,
				Src:         src,
				Caption:     &capCopy,
				Annotations: anns,
			},
		}
	default:
		blk.Kind = protocol.BlockKind{
			Type:  protocol.BlockKindTypeProse,
			Prose: &protocol.BlockText{Text: text},
		}
	}
}

func isDocBlockEditableKind(kind protocol.BlockKindType) bool {
	switch kind {
	case protocol.BlockKindTypeProse,
		protocol.BlockKindTypeHeading,
		protocol.BlockKindTypeBulleted,
		protocol.BlockKindTypeNumbered,
		protocol.BlockKindTypeTodo,
		protocol.BlockKindTypeCallout,
		protocol.BlockKindTypeQuote,
		protocol.BlockKindTypeCode,
		protocol.BlockKindTypeToggle,
		protocol.BlockKindTypeMath,
		protocol.BlockKindTypeDiagram,
		protocol.BlockKindTypeEmbed,
		protocol.BlockKindTypeMedia:
		return true
	default:
		return false
	}
}

func findEditableNeighborBlock(blocks []protocol.DocBlock, currentID string, prev bool) (string, string, bool) {
	candID := currentID
	for range len(blocks) + 2 {
		nextID, ok := note.NeighborBlockID(blocks, candID, prev)
		if !ok || nextID == "" || nextID == candID {
			return "", "", false
		}
		blk := note.FindBlock(blocks, nextID)
		if blk != nil && isDocBlockEditableKind(blk.Kind.Type) {
			return blk.ID, docBlockPlainText(*blk), true
		}
		candID = nextID
	}
	return "", "", false
}

func runesToUTF16Offset(text string, runePos int) int {
	if runePos <= 0 {
		return 0
	}
	byteIdx := 0
	count := 0
	for byteIdx < len(text) && count < runePos {
		_, size := utf8.DecodeRuneInString(text[byteIdx:])
		byteIdx += size
		count++
	}
	return note.ByteToUTF16(text, byteIdx)
}

func utf16ToRuneOffset(text string, u16Offset int) int {
	byteIdx := note.UTF16ToByte(text, u16Offset)
	if byteIdx <= 0 {
		return 0
	}
	if byteIdx > len(text) {
		byteIdx = len(text)
	}
	return utf8.RuneCountInString(text[:byteIdx])
}

func docBlockPlainText(blk protocol.DocBlock) string {
	switch blk.Kind.Type {
	case protocol.BlockKindTypeHeading:
		if blk.Kind.Heading != nil {
			return blk.Kind.Heading.Text
		}
	case protocol.BlockKindTypeBulleted:
		if blk.Kind.Bulleted != nil {
			return blk.Kind.Bulleted.Text
		}
	case protocol.BlockKindTypeNumbered:
		if blk.Kind.Numbered != nil {
			return blk.Kind.Numbered.Text
		}
	case protocol.BlockKindTypeTodo:
		if blk.Kind.Todo != nil {
			return blk.Kind.Todo.Text
		}
	case protocol.BlockKindTypeCallout:
		if blk.Kind.Callout != nil {
			return blk.Kind.Callout.Text
		}
	case protocol.BlockKindTypeQuote:
		if blk.Kind.Quote != nil {
			return blk.Kind.Quote.Text
		}
	case protocol.BlockKindTypeCode:
		if blk.Kind.Code != nil {
			return blk.Kind.Code.Code
		}
	case protocol.BlockKindTypeToggle:
		if blk.Kind.Toggle != nil {
			return blk.Kind.Toggle.Title
		}
	case protocol.BlockKindTypeMath:
		if blk.Kind.Math != nil {
			return blk.Kind.Math.Expression
		}
	case protocol.BlockKindTypeDiagram:
		if blk.Kind.Diagram != nil {
			return blk.Kind.Diagram.Source
		}
	case protocol.BlockKindTypeEmbed:
		if blk.Kind.Embed != nil {
			return blk.Kind.Embed.Url
		}
	case protocol.BlockKindTypeMedia:
		if blk.Kind.Media != nil && blk.Kind.Media.Caption != nil {
			return *blk.Kind.Media.Caption
		}
	case protocol.BlockKindTypeProse:
		if blk.Kind.Prose != nil {
			return blk.Kind.Prose.Text
		}
	}
	return ""
}
