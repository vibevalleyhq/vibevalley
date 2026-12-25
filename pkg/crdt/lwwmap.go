package crdt

import (
	"slices"
	"strings"
)

// MapOpKind discriminates LWW-Element-Map operations.
type mapOpKind uint8

const (
	mapOpSet       mapOpKind = 1
	mapOpDelete    mapOpKind = 2
	mapOpEnsureMap mapOpKind = 3
)

// MapOp is a single field-level LWW-Element-Map operation at Path[Key].
// Path uses '\x00' as internal path separator (never exposed externally).
type intMapOp struct {
	Stamp lamportStamp
	Path  []string // hierarchical map path, e.g. ["entries", "elements/card-1", "style"]
	Key   string
	Kind  mapOpKind
	Val   Value // valid when Kind == MapOpSet
}

type mapEntryKey struct {
	path string
	key  string
}

type mapRegister struct {
	stamp   lamportStamp
	kind    mapOpKind
	val     Value
	history []intMapOp // ordered by Stamp for selective undo lookup
}

// LWWMapStore implements nested LWW-Element-Map containers with deterministic
// (Lamport, Peer, Counter) conflict resolution and ancestor-delete shadowing.
type lwwMapStore struct {
	// maps[encodedPath][key] = winning register
	maps map[string]map[string]*mapRegister
	// parentClear[encodedSubPath] = highest stamp where that submap was deleted or
	// overwritten by a scalar value, shadowing older descendant writes.
	parentClear map[string]lamportStamp
	seen        map[OpID]struct{}
}

// NewLWWMapStore creates an empty nested LWW-Element-Map store.
func newLWWMapStore() *lwwMapStore {
	return &lwwMapStore{
		maps:        make(map[string]map[string]*mapRegister),
		parentClear: make(map[string]lamportStamp),
		seen:        make(map[OpID]struct{}),
	}
}

func encodeMapPath(segments []string) string {
	return strings.Join(segments, "\x00")
}

func childMapPath(parent []string, key string) string {
	if len(parent) == 0 {
		return key
	}
	var b strings.Builder
	for _, seg := range parent {
		b.WriteString(seg)
		b.WriteByte(0)
	}
	b.WriteString(key)
	return b.String()
}

func joinPath(parent []string, key string) []string {
	out := make([]string, len(parent)+1)
	copy(out, parent)
	out[len(parent)] = key
	return out
}

// Apply integrates a MapOp idempotently into the LWWMapStore.
func (s *lwwMapStore) Apply(op intMapOp) {
	if _, dup := s.seen[op.Stamp.ID]; dup {
		return
	}
	s.seen[op.Stamp.ID] = struct{}{}

	encPath := encodeMapPath(op.Path)
	m := s.maps[encPath]
	if m == nil {
		m = make(map[string]*mapRegister)
		s.maps[encPath] = m
	}

	// Track deletion/scalar-overwrite clears on the child submap path.
	if op.Kind == mapOpDelete || op.Kind == mapOpSet {
		subPath := childMapPath(op.Path, op.Key)
		prevClear, hasClear := s.parentClear[subPath]
		if !hasClear || op.Stamp.Compare(prevClear) > 0 {
			s.parentClear[subPath] = op.Stamp
		}
	}

	reg := m[op.Key]
	if reg == nil {
		reg = &mapRegister{
			stamp:   op.Stamp,
			kind:    op.Kind,
			val:     op.Val.Clone(),
			history: []intMapOp{cloneMapOp(op)},
		}
		m[op.Key] = reg
		return
	}

	// Maintain sorted history for selective origin undo.
	idx, _ := slices.BinarySearchFunc(reg.history, op.Stamp, func(e intMapOp, target lamportStamp) int {
		return e.Stamp.Compare(target)
	})
	reg.history = slices.Insert(reg.history, idx, cloneMapOp(op))

	if op.Stamp.Compare(reg.stamp) > 0 {
		reg.stamp = op.Stamp
		reg.kind = op.Kind
		reg.val = op.Val.Clone()
	}
}

func cloneMapOp(op intMapOp) intMapOp {
	return intMapOp{
		Stamp: op.Stamp,
		Path:  append([]string(nil), op.Path...),
		Key:   op.Key,
		Kind:  op.Kind,
		Val:   op.Val.Clone(),
	}
}

// minLiveStamp returns the highest ancestor clear stamp along path (strictly
// greater than any shadowed descendant).
func (s *lwwMapStore) ancestorClearStamp(path []string) (lamportStamp, bool) {
	var maxStamp lamportStamp
	has := false
	for i := 1; i <= len(path); i++ {
		prefix := encodeMapPath(path[:i])
		if st, ok := s.parentClear[prefix]; ok {
			if !has || st.Compare(maxStamp) > 0 {
				maxStamp = st
				has = true
			}
		}
	}
	return maxStamp, has
}

// GetMap materializes a live nested map at path as map[string]Value.
// Returns (nil, false) if the map has no live keys and was not explicitly ensured.
func (s *lwwMapStore) GetMap(path []string) (map[string]Value, bool) {
	encPath := encodeMapPath(path)
	m := s.maps[encPath]
	if len(m) == 0 {
		return nil, false
	}
	ancClear, hasAncClear := s.ancestorClearStamp(path)

	out := make(map[string]Value)
	for k, reg := range m {
		if hasAncClear && reg.stamp.Compare(ancClear) <= 0 {
			continue
		}
		switch reg.kind {
		case mapOpDelete:
			// Deleted at reg.stamp; check if a newer submap write revived it.
			subPath := joinPath(path, k)
			if subVal, ok := s.GetMap(subPath); ok && len(subVal) > 0 {
				out[k] = Value{Kind: KindMap, Map: subVal}
			}
		case mapOpSet:
			// Scalar/list set at reg.stamp; check if a strictly newer submap write exists.
			subPath := joinPath(path, k)
			if subVal, ok := s.GetMap(subPath); ok && len(subVal) > 0 {
				out[k] = Value{Kind: KindMap, Map: subVal}
			} else {
				out[k] = reg.val.Clone()
			}
		case mapOpEnsureMap:
			subPath := joinPath(path, k)
			subVal, _ := s.GetMap(subPath)
			if subVal == nil {
				subVal = make(map[string]Value)
			}
			out[k] = Value{Kind: KindMap, Map: subVal}
		}
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

// GetKey resolves a single key inside the map at path.
func (s *lwwMapStore) GetKey(path []string, key string) (Value, bool) {
	encPath := encodeMapPath(path)
	m := s.maps[encPath]
	if m == nil {
		return nullValue(), false
	}
	reg, ok := m[key]
	if !ok {
		return nullValue(), false
	}
	ancClear, hasAncClear := s.ancestorClearStamp(path)
	if hasAncClear && reg.stamp.Compare(ancClear) <= 0 {
		return nullValue(), false
	}
	switch reg.kind {
	case mapOpDelete:
		subPath := joinPath(path, key)
		if subVal, ok := s.GetMap(subPath); ok && len(subVal) > 0 {
			return Value{Kind: KindMap, Map: subVal}, true
		}
		return nullValue(), false
	case mapOpSet:
		subPath := joinPath(path, key)
		if subVal, ok := s.GetMap(subPath); ok && len(subVal) > 0 {
			return Value{Kind: KindMap, Map: subVal}, true
		}
		return reg.val.Clone(), true
	case mapOpEnsureMap:
		subPath := joinPath(path, key)
		subVal, _ := s.GetMap(subPath)
		if subVal == nil {
			subVal = make(map[string]Value)
		}
		return Value{Kind: KindMap, Map: subVal}, true
	default:
		return nullValue(), false
	}
}

// CurrentWinner returns the winning MapOp at (path, key) if any.
func (s *lwwMapStore) CurrentWinner(path []string, key string) (intMapOp, bool) {
	encPath := encodeMapPath(path)
	m := s.maps[encPath]
	if m == nil {
		return intMapOp{}, false
	}
	reg, ok := m[key]
	if !ok || len(reg.history) == 0 {
		return intMapOp{}, false
	}
	return cloneMapOp(reg.history[len(reg.history)-1]), true
}

// History returns all MapOps recorded for (path, key) in ascending stamp order.
func (s *lwwMapStore) History(path []string, key string) []intMapOp {
	encPath := encodeMapPath(path)
	m := s.maps[encPath]
	if m == nil {
		return nil
	}
	reg, ok := m[key]
	if !ok {
		return nil
	}
	out := make([]intMapOp, len(reg.history))
	for i, op := range reg.history {
		out[i] = cloneMapOp(op)
	}
	return out
}

// exportShallowOps exports only the winning register per (path, key) plus any
// active parentClear markers, in deterministic order.
func (s *lwwMapStore) exportShallowOps() []intMapOp {
	var out []intMapOp
	paths := make([]string, 0, len(s.maps))
	for p := range s.maps {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	for _, encPath := range paths {
		m := s.maps[encPath]
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		var segs []string
		if encPath != "" {
			segs = strings.Split(encPath, "\x00")
		}
		for _, k := range keys {
			reg := m[k]
			// Preserve active parentClear markers when winning op is MapOpEnsureMap,
			// which does not itself set parentClear on replay.
			if reg.kind == mapOpEnsureMap {
				subPath := childMapPath(segs, k)
				if pcStamp, hasClear := s.parentClear[subPath]; hasClear && pcStamp != reg.stamp {
					out = append(out, intMapOp{
						Stamp: pcStamp,
						Path:  segs,
						Key:   k,
						Kind:  mapOpDelete,
					})
				}
			}
			out = append(out, intMapOp{
				Stamp: reg.stamp,
				Path:  segs,
				Key:   k,
				Kind:  reg.kind,
				Val:   reg.val.Clone(),
			})
		}
	}
	slices.SortFunc(out, func(a, b intMapOp) int {
		return a.Stamp.Compare(b.Stamp)
	})
	return out
}
