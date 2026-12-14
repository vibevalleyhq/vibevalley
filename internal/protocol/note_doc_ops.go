package protocol

import (
	"encoding/json"
	"fmt"
)

func (k BlockKind) MarshalJSON() ([]byte, error) {
	switch k.Type {
	case BlockKindTypeProse:
		return MarshalTagged("BlockKind", "type", k.Type, k.Prose)
	case BlockKindTypeHeading:
		return MarshalTagged("BlockKind", "type", k.Type, k.Heading)
	case BlockKindTypeBulleted:
		return MarshalTagged("BlockKind", "type", k.Type, k.Bulleted)
	case BlockKindTypeNumbered:
		return MarshalTagged("BlockKind", "type", k.Type, k.Numbered)
	case BlockKindTypeTodo:
		return MarshalTagged("BlockKind", "type", k.Type, k.Todo)
	case BlockKindTypeCallout:
		return MarshalTagged("BlockKind", "type", k.Type, k.Callout)
	case BlockKindTypeCode:
		return MarshalTagged("BlockKind", "type", k.Type, k.Code)
	case BlockKindTypeKpi:
		return MarshalTagged("BlockKind", "type", k.Type, k.Kpi)
	case BlockKindTypeChart:
		return MarshalTagged("BlockKind", "type", k.Type, k.Chart)
	case BlockKindTypeDiagram:
		return MarshalTagged("BlockKind", "type", k.Type, k.Diagram)
	case BlockKindTypeCompare:
		return MarshalTagged("BlockKind", "type", k.Type, k.Compare)
	case BlockKindTypeMedia:
		return MarshalTagged("BlockKind", "type", k.Type, k.Media)
	case BlockKindTypePreview:
		return MarshalTagged("BlockKind", "type", k.Type, k.Preview)
	case BlockKindTypeBaseEmbed:
		return MarshalTagged("BlockKind", "type", k.Type, k.BaseEmbed)
	case BlockKindTypeIssueCard:
		return MarshalTagged("BlockKind", "type", k.Type, k.IssueCard)
	case BlockKindTypeIssueList:
		return MarshalTaggedOpt("type", k.Type, k.IssueList)
	case BlockKindTypeColumns, BlockKindTypeDivider:
		return MarshalTagOnly("type", k.Type)
	case BlockKindTypeColumn:
		return MarshalTaggedOpt("type", k.Type, k.Column)
	case BlockKindTypePageBreak:
		return MarshalTaggedOpt("type", k.Type, k.PageBreak)
	case BlockKindTypeQuote:
		return MarshalTagged("BlockKind", "type", k.Type, k.Quote)
	case BlockKindTypeToggle:
		return MarshalTagged("BlockKind", "type", k.Type, k.Toggle)
	case BlockKindTypeTable:
		return MarshalTagged("BlockKind", "type", k.Type, k.Table)
	case BlockKindTypeBookmark:
		return MarshalTagged("BlockKind", "type", k.Type, k.Bookmark)
	case BlockKindTypeToc:
		return MarshalTaggedOpt("type", k.Type, k.Toc)
	case BlockKindTypeMath:
		return MarshalTagged("BlockKind", "type", k.Type, k.Math)
	case BlockKindTypeSvgArtifact:
		return MarshalTagged("BlockKind", "type", k.Type, k.SvgArtifact)
	case BlockKindTypeEmbed:
		return MarshalTagged("BlockKind", "type", k.Type, k.Embed)
	case BlockKindTypeMotionScene:
		return MarshalTagged("BlockKind", "type", k.Type, k.MotionScene)
	case BlockKindTypeWidget:
		return MarshalTagged("BlockKind", "type", k.Type, k.Widget)
	default:
		return nil, fmt.Errorf("BlockKind: invalid type %q", k.Type)
	}
}

func (k *BlockKind) UnmarshalJSON(data []byte) error {
	t, err := UnmarshalTypeTag[BlockKindType](data)
	if err != nil {
		return err
	}
	*k = BlockKind{Type: t}
	switch t {
	case BlockKindTypeProse:
		return UnmarshalTagged(data, &k.Prose)
	case BlockKindTypeHeading:
		return UnmarshalTagged(data, &k.Heading)
	case BlockKindTypeBulleted:
		return UnmarshalTagged(data, &k.Bulleted)
	case BlockKindTypeNumbered:
		return UnmarshalTagged(data, &k.Numbered)
	case BlockKindTypeTodo:
		return UnmarshalTagged(data, &k.Todo)
	case BlockKindTypeCallout:
		return UnmarshalTagged(data, &k.Callout)
	case BlockKindTypeCode:
		return UnmarshalTagged(data, &k.Code)
	case BlockKindTypeKpi:
		return UnmarshalTagged(data, &k.Kpi)
	case BlockKindTypeChart:
		return UnmarshalTagged(data, &k.Chart)
	case BlockKindTypeDiagram:
		return UnmarshalTagged(data, &k.Diagram)
	case BlockKindTypeCompare:
		return UnmarshalTagged(data, &k.Compare)
	case BlockKindTypeMedia:
		return UnmarshalTagged(data, &k.Media)
	case BlockKindTypePreview:
		return UnmarshalTagged(data, &k.Preview)
	case BlockKindTypeBaseEmbed:
		return UnmarshalTagged(data, &k.BaseEmbed)
	case BlockKindTypeIssueCard:
		return UnmarshalTagged(data, &k.IssueCard)
	case BlockKindTypeIssueList:
		return UnmarshalTagged(data, &k.IssueList)
	case BlockKindTypeColumns, BlockKindTypeDivider:
		return nil
	case BlockKindTypeColumn:
		return UnmarshalTagged(data, &k.Column)
	case BlockKindTypePageBreak:
		return UnmarshalTagged(data, &k.PageBreak)
	case BlockKindTypeQuote:
		return UnmarshalTagged(data, &k.Quote)
	case BlockKindTypeToggle:
		return UnmarshalTagged(data, &k.Toggle)
	case BlockKindTypeTable:
		return UnmarshalTagged(data, &k.Table)
	case BlockKindTypeBookmark:
		return UnmarshalTagged(data, &k.Bookmark)
	case BlockKindTypeToc:
		return UnmarshalTagged(data, &k.Toc)
	case BlockKindTypeMath:
		return UnmarshalTagged(data, &k.Math)
	case BlockKindTypeSvgArtifact:
		return UnmarshalTagged(data, &k.SvgArtifact)
	case BlockKindTypeEmbed:
		return UnmarshalTagged(data, &k.Embed)
	case BlockKindTypeMotionScene:
		return UnmarshalTagged(data, &k.MotionScene)
	case BlockKindTypeWidget:
		return UnmarshalTagged(data, &k.Widget)
	default:
		return fmt.Errorf("BlockKind: invalid type %q", t)
	}
}

type DocMutationOpType string

const (
	DocMutationOpInsertBlock DocMutationOpType = "insertBlock"
	DocMutationOpUpdateBlock DocMutationOpType = "updateBlock"
	DocMutationOpMoveBlock   DocMutationOpType = "moveBlock"
	DocMutationOpDeleteBlock DocMutationOpType = "deleteBlock"
	DocMutationOpTextDiff    DocMutationOpType = "textDiff"
)

type DocMutationInsertBlock struct {
	Block        DocBlock `json:"block"`
	ParentId     *string  `json:"parentId,omitempty"`
	AfterBlockId *string  `json:"afterBlockId,omitempty"`
}

type DocMutationUpdateBlock struct {
	Block DocBlock `json:"block"`
}

type DocMutationMoveBlock struct {
	BlockId      string  `json:"blockId"`
	ParentId     *string `json:"parentId,omitempty"`
	AfterBlockId *string `json:"afterBlockId,omitempty"`
}

type DocMutationDeleteBlock struct {
	BlockId string `json:"blockId"`
}

type DocMutationTextDiff struct {
	BlockId     string `json:"blockId"`
	Offset      uint32 `json:"offset"`
	DeleteCount uint32 `json:"deleteCount"`
	Insert      string `json:"insert"`
}

// DocMutationOp is internally tagged by "op" (insertBlock | updateBlock | moveBlock | deleteBlock | textDiff).
type DocMutationOp struct {
	Op          DocMutationOpType
	InsertBlock *DocMutationInsertBlock
	UpdateBlock *DocMutationUpdateBlock
	MoveBlock   *DocMutationMoveBlock
	DeleteBlock *DocMutationDeleteBlock
	TextDiff    *DocMutationTextDiff
}

func (op DocMutationOp) MarshalJSON() ([]byte, error) {
	switch op.Op {
	case DocMutationOpInsertBlock:
		return MarshalTagged("DocMutationOp", "op", op.Op, op.InsertBlock)
	case DocMutationOpUpdateBlock:
		return MarshalTagged("DocMutationOp", "op", op.Op, op.UpdateBlock)
	case DocMutationOpMoveBlock:
		return MarshalTagged("DocMutationOp", "op", op.Op, op.MoveBlock)
	case DocMutationOpDeleteBlock:
		return MarshalTagged("DocMutationOp", "op", op.Op, op.DeleteBlock)
	case DocMutationOpTextDiff:
		return MarshalTagged("DocMutationOp", "op", op.Op, op.TextDiff)
	default:
		return nil, fmt.Errorf("DocMutationOp: invalid op %q", op.Op)
	}
}

func (op *DocMutationOp) UnmarshalJSON(data []byte) error {
	t, err := UnmarshalOpTag[DocMutationOpType](data)
	if err != nil {
		return err
	}
	*op = DocMutationOp{Op: t}
	switch t {
	case DocMutationOpInsertBlock:
		return UnmarshalTagged(data, &op.InsertBlock)
	case DocMutationOpUpdateBlock:
		return UnmarshalTagged(data, &op.UpdateBlock)
	case DocMutationOpMoveBlock:
		return UnmarshalTagged(data, &op.MoveBlock)
	case DocMutationOpDeleteBlock:
		return UnmarshalTagged(data, &op.DeleteBlock)
	case DocMutationOpTextDiff:
		return UnmarshalTagged(data, &op.TextDiff)
	default:
		return fmt.Errorf("DocMutationOp: invalid op %q", t)
	}
}

type NoteDocApplyOpsRequest struct {
	ID      NoteId          `json:"id"`
	Ops     []DocMutationOp `json:"ops"`
	Origin  *string         `json:"origin,omitempty"`
	Summary *string         `json:"summary,omitempty"`
}

func (r NoteDocApplyOpsRequest) MarshalJSON() ([]byte, error) {
	type alias NoteDocApplyOpsRequest
	r.Ops = NonNilSlice(r.Ops)
	return json.Marshal(alias(r))
}
