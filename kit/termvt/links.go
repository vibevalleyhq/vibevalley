package termvt

import "os"

// LinkTargetKind distinguishes URL links from local file links.
type LinkTargetKind uint8

const (
	LinkTargetURL LinkTargetKind = iota
	LinkTargetFile
)

// LinkTarget is the resolved destination of a clickable terminal link.
type LinkTarget struct {
	Kind LinkTargetKind
	URL  string
	Path string
	Line *uint32
	Col  *uint32
}

// LinkSpan is one contiguous range of grid columns [StartCol, EndCol) on a visible row.
type LinkSpan struct {
	Row      uint16
	StartCol uint16
	EndCol   uint16
}

// Contains reports whether at lies within this span.
func (s LinkSpan) Contains(at Point) bool {
	return at.Row == s.Row && at.Col >= s.StartCol && at.Col < s.EndCol
}

// LinkMatch is a matched link on the visible viewport together with all cell spans it covers.
type LinkMatch struct {
	Target LinkTarget
	Spans  []LinkSpan
}

// Contains reports whether at lies inside any span of the match.
func (m LinkMatch) Contains(at Point) bool {
	for _, span := range m.Spans {
		if span.Contains(at) {
			return true
		}
	}
	return false
}

// LinkResolveContext supplies base directories for resolving relative and ~/ file paths.
type LinkResolveContext struct {
	Cwd         string
	ProjectRoot string
	Home        string
}

// NewLinkResolveContext constructs a LinkResolveContext populated with $HOME.
func NewLinkResolveContext(cwd, projectRoot string) LinkResolveContext {
	home, _ := os.UserHomeDir()
	return LinkResolveContext{
		Cwd:         cwd,
		ProjectRoot: projectRoot,
		Home:        home,
	}
}

type linkResolver struct {
	borrowed *LinkResolveContext
	init     func() LinkResolveContext
	cached   *LinkResolveContext
}

func (r *linkResolver) get() *LinkResolveContext {
	if r.borrowed != nil {
		return r.borrowed
	}
	if r.cached == nil && r.init != nil {
		ctx := r.init()
		r.cached = &ctx
		r.init = nil
	}
	return r.cached
}

// LinkAt returns the clickable link under viewport cell at, if any.
func LinkAt(snapshot *Snapshot, at Point, ctx LinkResolveContext) *LinkMatch {
	if snapshot == nil {
		return nil
	}
	return LinkAtRows(snapshot.Rows, snapshot.Size.Cols, at, ctx)
}

// LinkAtWith lazily evaluates resolveCtx only when a relative or ~/ file candidate is under at.
func LinkAtWith(snapshot *Snapshot, at Point, resolveCtx func() LinkResolveContext) *LinkMatch {
	if snapshot == nil {
		return nil
	}
	return LinkAtRowsWith(snapshot.Rows, snapshot.Size.Cols, at, resolveCtx)
}

// LinkAtRows hit-tests rows (with grid width cols) at viewport cell at.
func LinkAtRows(rows []*Row, cols uint16, at Point, ctx LinkResolveContext) *LinkMatch {
	res := linkResolver{borrowed: &ctx}
	return hitTestRows(rows, cols, at, &res)
}

// LinkAtRowsWith hit-tests rows lazily evaluating resolveCtx only when needed.
func LinkAtRowsWith(rows []*Row, cols uint16, at Point, resolveCtx func() LinkResolveContext) *LinkMatch {
	res := linkResolver{init: resolveCtx}
	return hitTestRows(rows, cols, at, &res)
}

func hitTestRows(rows []*Row, cols uint16, at Point, resolver *linkResolver) *LinkMatch {
	if int(at.Row) >= len(rows) {
		return nil
	}
	if hit := osc8LinkAt(rows, cols, at); hit != nil {
		return hit
	}
	logical := newLogicalLine(rows, cols, at.Row)
	targetByte, ok := logical.byteAt(at)
	if !ok {
		return nil
	}
	if hit := urlMatchAt(&logical, targetByte, at); hit != nil {
		return hit
	}
	return fileMatchAt(&logical, targetByte, at, resolver)
}
