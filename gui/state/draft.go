package state

import myui "github.com/egoist/mygo/ui"

// Draft manages a local editable copy of an upstream reactive value T on the UI thread.
// It exposes fine-grained two-way field signals via the Go 1.27 generic method Field[F comparable],
// tracks dirty state reactively through Dirty() *myui.Memo[bool], and stays in sync with
// upstream changes while clean without clobbering unsaved local edits.
type Draft[T any] struct {
	equal func(a, b T) bool

	base    *myui.Signal[T]
	current *myui.Signal[T]
	syncSig *myui.Signal[uint64]
	dirty   *myui.Memo[bool]

	syncing bool
	fields  []*draftFieldEntry[T]

	Saving *myui.Signal[bool]
	Err    *myui.Signal[string]
	Notice *myui.Signal[string]
}

type draftFieldEntry[T any] struct {
	alive bool
	sync  func(T)
}

// NewDraft creates a Draft for any comparable struct/value T fed by upstream.
// upstream may be nil for a purely local draft initialized to the zero value of T.
func NewDraft[T comparable](upstream func() T) *Draft[T] {
	return NewDraftFunc(upstream, func(a, b T) bool { return a == b })
}

// NewDraftFunc creates a Draft for any type T (including structs with slices/maps or custom
// normalization like strings.TrimSpace) using equal to compare draft and baseline values.
func NewDraftFunc[T any](upstream func() T, equal func(a, b T) bool) *Draft[T] {
	if equal == nil {
		equal = func(a, b T) bool { return false }
	}
	var initial T
	if upstream != nil {
		initial = myui.Untrack(upstream)
	}
	d := &Draft[T]{
		equal:   equal,
		base:    myui.NewSignalFunc(initial, equal),
		current: myui.NewSignalFunc(initial, equal),
		syncSig: myui.NewSignal[uint64](0),
		Saving:  myui.NewSignal(false),
		Err:     myui.NewSignal(""),
		Notice:  myui.NewSignal(""),
	}
	d.dirty = myui.NewMemo(func() bool {
		return !d.equal(d.current.Get(), d.base.Get())
	})

	if upstream != nil {
		seeded := false
		myui.WatchFunc(func() T {
			_ = d.syncSig.Get()
			return upstream()
		}, func(fresh, _ T) {
			if !seeded {
				seeded = true
				d.base.Set(fresh)
				d.applyCurrent(fresh)
				return
			}
			d.Sync(fresh)
		}, equal)
	}
	return d
}

// Field binds one comparable field of T (selected by locate) to a two-way *myui.Signal[F]
// suitable for TextInput, Checkbox, or other MyGo widgets. Writing to the returned signal
// updates the draft value and Dirty(); Reset, Commit, and clean upstream updates push the
// new field value back into the signal automatically.
func (d *Draft[T]) Field[F comparable](locate func(v *T) *F) *myui.Signal[F] {
	cur := d.current.Peek()
	sig := myui.NewSignal(*locate(&cur))
	entry := &draftFieldEntry[T]{
		alive: true,
		sync: func(v T) {
			sig.Set(*locate(&v))
		},
	}
	d.fields = append(d.fields, entry)
	myui.OnCleanup(func() {
		entry.alive = false
	})

	first := true
	myui.Watch(sig.Get, func(val, _ F) {
		if first {
			first = false
			return
		}
		if d.syncing {
			return
		}
		next := d.current.Peek()
		if *locate(&next) == val {
			return
		}
		*locate(&next) = val
		d.current.Set(next)
	})
	return sig
}

// Dirty returns a reactive Memo reporting whether the draft currently differs from its baseline.
func (d *Draft[T]) Dirty() *myui.Memo[bool] {
	return d.dirty
}

// Value returns the current draft snapshot untracked (safe in event handlers and save callbacks).
func (d *Draft[T]) Value() T {
	return d.current.Peek()
}

// Get returns the current draft snapshot tracked for reactive bindings and memos.
func (d *Draft[T]) Get() T {
	return d.current.Get()
}

// Base returns the latest committed or synced baseline value untracked.
func (d *Draft[T]) Base() T {
	return d.base.Peek()
}

// Set replaces the current draft value and updates all bound Field signals without changing Base.
func (d *Draft[T]) Set(v T) {
	d.applyCurrent(v)
}

// Update edits a copy of the current draft value in place and syncs bound Field signals.
func (d *Draft[T]) Update(fn func(v *T)) {
	next := d.current.Peek()
	fn(&next)
	d.applyCurrent(next)
}

// Sync updates the upstream baseline to fresh. If the draft is currently clean, the editable
// value and all bound Field signals also advance to fresh; unsaved user edits are preserved.
func (d *Draft[T]) Sync(fresh T) {
	wasDirty := !d.equal(d.current.Peek(), d.base.Peek())
	d.base.Set(fresh)
	if !wasDirty {
		d.applyCurrent(fresh)
	}
}

// Reset discards local edits by restoring the current draft and all bound Field signals to Base,
// and clears Err and Notice.
func (d *Draft[T]) Reset() {
	d.Err.Set("")
	d.Notice.Set("")
	d.applyCurrent(d.base.Peek())
}

// Commit marks saved as the new clean baseline, updates the current draft and all bound Field
// signals to saved, and clears Saving and Err.
func (d *Draft[T]) Commit(saved T) {
	d.Saving.Set(false)
	d.Err.Set("")
	d.base.Set(saved)
	d.applyCurrent(saved)
}

// Acknowledge updates Base to saved after an async save of submitted completes.
// If the user already made further edits while the save was in flight (current != submitted),
// those newer edits are preserved while Base advances to saved.
func (d *Draft[T]) Acknowledge(submitted, saved T) {
	d.Saving.Set(false)
	d.Err.Set("")
	if d.equal(d.current.Peek(), submitted) {
		d.base.Set(saved)
		d.applyCurrent(saved)
		return
	}
	d.base.Set(saved)
}

func (d *Draft[T]) applyCurrent(v T) {
	d.syncing = true
	defer func() { d.syncing = false }()
	d.current.Set(v)
	n := 0
	for _, f := range d.fields {
		if !f.alive {
			continue
		}
		f.sync(v)
		d.fields[n] = f
		n++
	}
	d.fields = d.fields[:n]
}
