package rich

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"

	"vibevalley.dev/vibevalley/gui/components/genui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/pkg/markdown"
)

// retainedStreamKey carries only comparable structural identity so myui.For never
// remounts a frozen block or a live interactive ```ui fence when tokens arrive or
// when the ```ui fence transitions from streaming to settled.
type retainedStreamKey struct {
	key         string
	index       int
	answerSlot  int
	interactive bool
}

type interactiveSlotUpdate struct {
	slot        int
	code        string
	streaming   bool
	interrupted bool
}

type retainedTailBlock struct {
	index      int
	answerSlot int
	block      StreamDocBlock
}

type retainedStreamState struct {
	retained    []retainedStreamKey
	blocksByIdx []StreamDocBlock
	interactive []interactiveSlotUpdate
	tail        []retainedTailBlock
	openFence   *markdown.TrailingOpenFence
	streaming   bool
}

// VvStreamingMarkdown renders a live-streaming Markdown signal with block-level GPU widget
// retention: completed (frozen) blocks AND live interactive ```ui fences are mounted via
// keyed myui.For so they are built once and never torn down on subsequent token deltas or
// fence closure, while only non-interactive trailing blocks rebuild inside myui.Dynamic.
func VvStreamingMarkdown(p design.Palette, srcSig *myui.Signal[string], props VvMarkdownProps) myui.Element {
	srcFn := func() string {
		if srcSig == nil {
			return ""
		}
		return srcSig.Get()
	}
	var streamingFn func() bool
	if props.StreamingSig != nil {
		streamingFn = props.StreamingSig.Get
	}
	return VvStreamingMarkdownFunc(p, srcFn, streamingFn, props)
}

// VvStreamingMarkdownFunc is the pull-based entry point for VvStreamingMarkdown when the
// caller already tracks streaming text and status in reactive memos or signals.
func VvStreamingMarkdownFunc(p design.Palette, srcFn func() string, streamingFn func() bool, props VvMarkdownProps) myui.Element {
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
		eng = NewStreamDocEngine(props.Mentions, props.AllowInteractiveUI)
	} else {
		eng.Configure(props.Mentions, props.AllowInteractiveUI)
	}

	var generation uint64

	stateMemo := myui.NewMemo(func() *retainedStreamState {
		src := ""
		if srcFn != nil {
			src = srcFn()
		}
		streaming := props.Streaming
		if streamingFn != nil {
			streaming = streamingFn()
		}
		if eng.beginAnswer(src) {
			generation++
		}
		if strings.TrimSpace(src) == "" {
			return &retainedStreamState{streaming: streaming}
		}
		upd := eng.Update(src, streaming, streaming)
		blocks := upd.Document.Blocks

		retained := make([]retainedStreamKey, 0, len(blocks))
		var interactive []interactiveSlotUpdate
		var tail []retainedTailBlock
		nextSlot := 0

		for i, blk := range blocks {
			slot := nextSlot
			isUI := isInteractiveFenceBlock(blk, props.AllowInteractiveUI)
			if isUI {
				nextSlot++
				code := blk.Block.Code
				live := blk.CustomKind == CustomLiveFence
				if live && upd.OpenFence != nil {
					code = upd.OpenFence.Body
				}
				interrupted := !live && blk.Block.Unclosed
				interactive = append(interactive, interactiveSlotUpdate{
					slot:        slot,
					code:        code,
					streaming:   live,
					interrupted: interrupted,
				})
				// Live open and closed ```ui fences share the exact same key so
				// active slider drags survive both token appends and fence closure.
				retained = append(retained, retainedStreamKey{
					key:         fmt.Sprintf("ui:%d:%d", generation, slot),
					index:       i,
					answerSlot:  slot,
					interactive: true,
				})
				continue
			}
			if blk.Frozen {
				retained = append(retained, retainedStreamKey{
					key:        fmt.Sprintf("f:%d:%d:%d:%d", generation, i, blk.Block.Kind, blk.CustomKind),
					index:      i,
					answerSlot: slot,
				})
				continue
			}
			tail = append(tail, retainedTailBlock{
				index:      i,
				answerSlot: slot,
				block:      blk,
			})
		}
		return &retainedStreamState{
			retained:    retained,
			blocksByIdx: blocks,
			interactive: interactive,
			tail:        tail,
			openFence:   upd.OpenFence,
			streaming:   streaming,
		}
	})

	retainedKeysMemo := myui.NewMemoFunc(func() []retainedStreamKey {
		return stateMemo.Get().retained
	}, slices.Equal)

	seenIssues := make(map[uint32]bool)
	taskCounter := 0

	root := myui.Column().Style(
		style.Gap(props.Size.RootGapPt()),
		style.Width(style.Percent(100)),
	)
	if props.Selectable {
		root = root.Selectable()
	}
	return root.Children(func() {
		myui.For(
			retainedKeysMemo.Get,
			func(item retainedStreamKey) string { return item.key },
			func(item retainedStreamKey) {
				if item.interactive {
					slot := item.answerSlot
					genui.Render(p, genui.Props{
						Session: eng.blockSession(slot),
						Track: func() (string, bool, bool) {
							st := stateMemo.Get()
							for _, u := range st.interactive {
								if u.slot == slot {
									return u.code, u.streaming, u.interrupted
								}
							}
							return "", false, false
						},
						Width:             width,
						OnInsertSelection: props.OnInsertSelection,
					})
					return
				}
				st := stateMemo.Peek()
				if item.index < 0 || item.index >= len(st.blocksByIdx) {
					return
				}
				blk := st.blocksByIdx[item.index]
				ctx := mdRenderCtx{
					textColor:    p.Ink,
					isFirstBlock: item.index == 0,
					blockIdx:     item.index,
					answerSlot:   item.answerSlot,
					frozen:       true,
					streamEngine: eng,
				}
				renderStreamDocBlock(p, blk, nil, props, dir, seenIssues, &taskCounter, width, ctx)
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
					answerSlot:   item.answerSlot,
					frozen:       false,
					streamEngine: eng,
				}
				renderStreamDocBlock(p, item.block, st.openFence, props, dir, tailSeen, &tailTasks, width, ctx)
			}
		})
	})
}
