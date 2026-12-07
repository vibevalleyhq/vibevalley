// Package note implements VibeValley's unified 3+1 directory-backed note domain:
// primitives (doc, base, canvas, media), atomic managed directory storage,
// pure-Go CRDT collaboration (kit/crdt), presence hub, OriginWriteBatcher,
// human-touch note_suggestion anti-overwrite flow, Doc 30-block projection &
// Markdown round-trip, Base 4-view projection / formula engine / acceptance
// table locking, PageTree helpers, entity_link extraction, URL unfurling,
// and self-contained HTML export.
package note

// TextBlock classifies the text blocks that Enter and Backspace edit rules act on.
type TextBlock string

const (
	TextBlockProse    TextBlock = "prose"
	TextBlockHeading  TextBlock = "heading"
	TextBlockTodo     TextBlock = "todo"
	TextBlockQuote    TextBlock = "quote"
	TextBlockBulleted TextBlock = "bulleted"
	TextBlockNumbered TextBlock = "numbered"
	TextBlockOther    TextBlock = "other"
)

// AllTextBlocks lists every TextBlock variant in canonical order.
var AllTextBlocks = []TextBlock{
	TextBlockProse,
	TextBlockHeading,
	TextBlockTodo,
	TextBlockQuote,
	TextBlockBulleted,
	TextBlockNumbered,
	TextBlockOther,
}

func (b TextBlock) holdsText() bool {
	return b != TextBlockOther
}

// ListEnter describes what pressing Enter inside a list item does.
type ListEnter string

const (
	ListEnterSplit     ListEnter = "split"
	ListEnterOutdent   ListEnter = "outdent"
	ListEnterLeaveList ListEnter = "leaveList"
)

// ListItemEnter returns the action for Enter in a list item whose text before
// and after the caret is empty (both sides blank) or non-empty.
func ListItemEnter(empty bool, nestedInListItem bool) ListEnter {
	if !empty {
		return ListEnterSplit
	}
	if nestedInListItem {
		return ListEnterOutdent
	}
	return ListEnterLeaveList
}

// BackspaceAtStart describes what pressing Backspace at the start of a block does.
type BackspaceAtStart string

const (
	BackspaceBecomeParagraph BackspaceAtStart = "becomeParagraph"
	BackspaceJoinPrevious    BackspaceAtStart = "joinPrevious"
	BackspaceRemoveEmpty     BackspaceAtStart = "removeEmpty"
	BackspaceNothing         BackspaceAtStart = "nothing"
)

// BackspaceAtStartRule computes the Backspace action at the start of block,
// given its optional previous sibling and whether block is empty.
func BackspaceAtStartRule(block TextBlock, previous *TextBlock, empty bool) BackspaceAtStart {
	if block == TextBlockOther {
		return BackspaceNothing
	}
	if block == TextBlockProse {
		if previous == nil {
			return BackspaceNothing
		}
		if previous.holdsText() {
			return BackspaceJoinPrevious
		}
		if empty {
			return BackspaceRemoveEmpty
		}
		return BackspaceNothing
	}
	return BackspaceBecomeParagraph
}
