package rich

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"

	"vibevalley.dev/vibevalley/kit/markdown"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

type retainedStreamBlock struct {
	key   string
	index int
	block StreamDocBlock
}

type retainedStreamState struct {
	frozen    []retainedStreamBlock
	tail      []retainedStreamBlock
	openFence *markdown.TrailingOpenFence
}

// VvStreamingMarkdown renders a live-streaming Markdown signal with block-level GPU widget
// retention: completed (frozen) StreamDocEngine blocks are mounted via keyed myui.For so they
// are built once and never torn down or re-shaped on subsequent token deltas, while only the
// narrow active trailing block rebuilds inside a dedicated myui.Dynamic region.
func VvStreamingMarkdown(p components.Palette, srcSig *myui.Signal[string], props VvMarkdownProps) myui.Element {
	width := props.Width
	if width <= 0 {
		width = 640
	}
	dir := props.IssueDirectory
	if dir == nil {
		dir = defaultIssueDirectory
	}
	eng := props.StreamEngine
	if eng == nil {
		eng = NewStreamDocEngine(props.Mentions, props.AllowGenUI || props.AllowWidget)
	} else {
		eng.Configure(props.Mentions, props.AllowGenUI || props.AllowWidget)
	}

	var lastFrozenCount int
	var cachedFrozen []retainedStreamBlock

	stateMemo := myui.NewMemo(func() *retainedStreamState {
		src := ""
		if srcSig != nil {
			src = srcSig.Get()
		}
		if strings.TrimSpace(src) == "" {
			lastFrozenCount = 0
			cachedFrozen = nil
			return &retainedStreamState{}
		}
		upd := eng.Update(src, props.Streaming, props.Streaming)
		blocks := upd.Document.Blocks
		frozenEnd := 0
		for frozenEnd < len(blocks) && blocks[frozenEnd].Frozen {
			frozenEnd++
		}
		if frozenEnd != lastFrozenCount || (frozenEnd > 0 && len(cachedFrozen) != frozenEnd) {
			next := make([]retainedStreamBlock, frozenEnd)
			for i := range frozenEnd {
				next[i] = retainedStreamBlock{
					key:   fmt.Sprintf("f:%d:%d:%d", i, blocks[i].Block.Kind, blocks[i].CustomKind),
					index: i,
					block: blocks[i],
				}
			}
			cachedFrozen = next
			lastFrozenCount = frozenEnd
		}
		var tail []retainedStreamBlock
		if frozenEnd < len(blocks) {
			tail = make([]retainedStreamBlock, len(blocks)-frozenEnd)
			for i := frozenEnd; i < len(blocks); i++ {
				tail[i-frozenEnd] = retainedStreamBlock{
					key:   fmt.Sprintf("t:%d:%d:%d", i, blocks[i].Block.Kind, blocks[i].CustomKind),
					index: i,
					block: blocks[i],
				}
			}
		}
		return &retainedStreamState{
			frozen:    cachedFrozen,
			tail:      tail,
			openFence: upd.OpenFence,
		}
	})

	frozenCountMemo := myui.NewMemo(func() int {
		return len(stateMemo.Get().frozen)
	})

	seenIssues := make(map[uint32]bool)
	taskCounter := 0

	return myui.Column().Style(
		style.Gap(props.Size.RootGapPt()),
		style.Width(style.Percent(100)),
	).Children(func() {
		myui.For(
			func() []retainedStreamBlock {
				_ = frozenCountMemo.Get()
				return stateMemo.Peek().frozen
			},
			func(item retainedStreamBlock) string { return item.key },
			func(item retainedStreamBlock) {
				ctx := mdRenderCtx{
					textColor:    p.Ink,
					isFirstBlock: item.index == 0,
					blockIdx:     item.index,
					frozen:       true,
					streamEngine: eng,
				}
				renderStreamDocBlock(p, item.block, nil, props, dir, seenIssues, &taskCounter, width, ctx)
			},
		)
		myui.Dynamic(func() {
			st := stateMemo.Get()
			if len(st.tail) == 0 {
				return
			}
			tailSeen := make(map[uint32]bool)
			tailTasks := taskCounter
			for _, item := range st.tail {
				ctx := mdRenderCtx{
					textColor:    p.Ink,
					isFirstBlock: item.index == 0,
					blockIdx:     item.index,
					frozen:       false,
					streamEngine: eng,
				}
				renderStreamDocBlock(p, item.block, st.openFence, props, dir, tailSeen, &tailTasks, width, ctx)
			}
		})
	})
}
