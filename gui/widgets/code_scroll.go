package widgets

import (
	"hash/maphash"
	"sync"

	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"vibevalley.dev/vibevalley/pkg/cache"
)

type codeBlockUIState struct {
	folded       *myui.Signal[bool]
	wrapped      *myui.Signal[bool]
	edState      *editor.State
	buf          *editor.Buffer
	bufCode      string
	bufLang      *editor.Language
	appliedFocus int
}

type diffViewUIState struct {
	diffState *editor.DiffState
	patchHash uint64
	patchLen  int
	context   int
}

const (
	codeBlockStateCacheCap = 256
	diffViewStateCacheCap  = 128
)

var (
	codeBlockStateMu    sync.Mutex
	codeBlockStateCache = cache.NewLRU[uint64, *codeBlockUIState](codeBlockStateCacheCap)
	diffViewStateMu     sync.Mutex
	diffViewStateCache  = cache.NewLRU[uint64, *diffViewUIState](diffViewStateCacheCap)
)

func hashCodeBlockOptions(opts CodeBlockOptions) uint64 {
	var h maphash.Hash
	h.SetSeed(codeHashSeedA)
	_, _ = h.WriteString(opts.Language)
	_ = h.WriteByte(0)
	if opts.StateKey != "" {
		_, _ = h.WriteString(opts.StateKey)
	} else {
		_, _ = h.WriteString(opts.Code)
	}
	_ = h.WriteByte(0)
	var nums [16]byte
	uStart := uint64(opts.StartLine)
	uFold := uint64(opts.FoldLines)
	for i := range 8 {
		nums[i] = byte(uStart >> (i * 8))
		nums[8+i] = byte(uFold >> (i * 8))
	}
	_, _ = h.Write(nums[:])
	return h.Sum64()
}

func persistentCodeBlockState(opts CodeBlockOptions, defaultFold bool) *codeBlockUIState {
	key := hashCodeBlockOptions(opts)

	codeBlockStateMu.Lock()
	defer codeBlockStateMu.Unlock()
	if st, ok := codeBlockStateCache.Get(key); ok && st != nil {
		return st
	}
	st := &codeBlockUIState{
		folded:  myui.NewSignal(defaultFold),
		wrapped: myui.NewSignal(opts.Wrap),
		edState: &editor.State{},
	}
	codeBlockStateCache.Insert(key, st)
	return st
}

func hashDiffLines(title string, lines []DiffLine) (uint64, int) {
	var h maphash.Hash
	h.SetSeed(codeHashSeedB)
	_, _ = h.WriteString(title)
	_ = h.WriteByte(0)
	totalLen := len(lines)
	for _, l := range lines {
		_ = h.WriteByte(byte(l.Kind))
		_, _ = h.WriteString(l.Text)
		_ = h.WriteByte('\n')
		totalLen += len(l.Text)
	}
	return h.Sum64(), totalLen
}

func persistentDiffViewState(opts DiffViewOptions, lines []DiffLine) *editor.DiffState {
	patchHash, patchLen := hashDiffLines(opts.Title, lines)
	var kh maphash.Hash
	kh.SetSeed(codeHashSeedA)
	if opts.StateKey != "" {
		_, _ = kh.WriteString(opts.StateKey)
	} else {
		_, _ = kh.WriteString(opts.Title)
		_ = kh.WriteByte(0)
		var b [8]byte
		for i := range 8 {
			b[i] = byte(patchHash >> (i * 8))
		}
		_, _ = kh.Write(b[:])
	}
	key := kh.Sum64()

	diffViewStateMu.Lock()
	st, ok := diffViewStateCache.Get(key)
	if !ok || st == nil {
		st = &diffViewUIState{diffState: &editor.DiffState{}}
		diffViewStateCache.Insert(key, st)
	}
	needPatch := st.patchHash != patchHash || st.patchLen != patchLen || st.context != opts.ContextLines
	if needPatch {
		st.patchHash = patchHash
		st.patchLen = patchLen
		st.context = opts.ContextLines
	}
	ds := st.diffState
	diffViewStateMu.Unlock()

	if needPatch {
		ds.SetPatch(diffLinesToFilePatch(opts.Title, lines))
	}
	return ds
}
