package widgets

import (
	"hash/maphash"
	"sync"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/cache"
)

type codeBlockUIState struct {
	folded  *myui.Signal[bool]
	wrapped *myui.Signal[bool]
	scroll  *myui.ScrollState
}

const codeBlockStateCacheCap = 256

var (
	codeBlockStateMu    sync.Mutex
	codeBlockStateCache = cache.NewLRU[uint64, codeBlockUIState](codeBlockStateCacheCap)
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

func persistentCodeBlockState(opts CodeBlockOptions, defaultFold bool) (folded, wrapped *myui.Signal[bool], scroll *myui.ScrollState) {
	key := hashCodeBlockOptions(opts)

	codeBlockStateMu.Lock()
	defer codeBlockStateMu.Unlock()
	if st, ok := codeBlockStateCache.Get(key); ok {
		return st.folded, st.wrapped, st.scroll
	}
	st := codeBlockUIState{
		folded:  myui.NewSignal(defaultFold),
		wrapped: myui.NewSignal(opts.Wrap),
		scroll:  myui.NewScrollState(),
	}
	codeBlockStateCache.Insert(key, st)
	return st.folded, st.wrapped, st.scroll
}
