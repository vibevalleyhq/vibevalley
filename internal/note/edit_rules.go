package note

// TextBlock classifies the text blocks that Enter and Backspace edit rules act on.
type textBlock string

const (
	textBlockProse    textBlock = "prose"
	textBlockHeading  textBlock = "heading"
	textBlockTodo     textBlock = "todo"
	textBlockQuote    textBlock = "quote"
	textBlockBulleted textBlock = "bulleted"
	textBlockNumbered textBlock = "numbered"
	textBlockOther    textBlock = "other"
)

func (b textBlock) holdsText() bool {
	return b != textBlockOther
}

// ListEnter describes what pressing Enter inside a list item does.
type listEnter string

const (
	listEnterSplit     listEnter = "split"
	listEnterOutdent   listEnter = "outdent"
	listEnterLeaveList listEnter = "leaveList"
)

// ListItemEnter returns the action for Enter in a list item whose text before
// and after the caret is empty (both sides blank) or non-empty.
func listItemEnter(empty bool, nestedInListItem bool) listEnter {
	if !empty {
		return listEnterSplit
	}
	if nestedInListItem {
		return listEnterOutdent
	}
	return listEnterLeaveList
}

// BackspaceAtStart describes what pressing Backspace at the start of a block does.
type backspaceAtStart string

const (
	backspaceBecomeParagraph backspaceAtStart = "becomeParagraph"
	backspaceJoinPrevious    backspaceAtStart = "joinPrevious"
	backspaceRemoveEmpty     backspaceAtStart = "removeEmpty"
	backspaceNothing         backspaceAtStart = "nothing"
)

// BackspaceAtStartRule computes the Backspace action at the start of block,
// given its optional previous sibling and whether block is empty.
func backspaceAtStartRule(block textBlock, previous *textBlock, empty bool) backspaceAtStart {
	if block == textBlockOther {
		return backspaceNothing
	}
	if block == textBlockProse {
		if previous == nil {
			return backspaceNothing
		}
		if previous.holdsText() {
			return backspaceJoinPrevious
		}
		if empty {
			return backspaceRemoveEmpty
		}
		return backspaceNothing
	}
	return backspaceBecomeParagraph
}
