package state

// AsyncPhase enumerates the mutually exclusive lifecycle states of an async client resource or mutation.
type AsyncPhase uint8

const (
	AsyncIdle AsyncPhase = iota
	AsyncLoading
	AsyncReady
	AsyncRefreshing
	AsyncSaving
	AsyncFailed
)

// AsyncStatus is a compact L2 finite-state value machine replacing scattered
// (loaded, loading, busy, err, notice) boolean clusters across desktop and mobile views.
type AsyncStatus struct {
	Phase  AsyncPhase
	Loaded bool
	Err    string
	Notice string
}

// CanAutoFetch reports whether an initial background load should be triggered.
func (a AsyncStatus) CanAutoFetch() bool {
	return !a.Loaded && a.Phase != AsyncLoading
}

// Busy reports whether a load, refresh, or save operation is currently in flight.
func (a AsyncStatus) Busy() bool {
	return a.Phase == AsyncLoading || a.Phase == AsyncRefreshing || a.Phase == AsyncSaving
}

// BeginLoad transitions into AsyncLoading (or AsyncRefreshing if data was already loaded) and clears stale error text.
func (a *AsyncStatus) BeginLoad() bool {
	if a.Busy() {
		return false
	}
	if a.Loaded {
		a.Phase = AsyncRefreshing
	} else {
		a.Phase = AsyncLoading
	}
	a.Err = ""
	return true
}

// BeginSave transitions into AsyncSaving and clears any stale error or notice text.
func (a *AsyncStatus) BeginSave() bool {
	if a.Phase == AsyncSaving {
		return false
	}
	a.Phase = AsyncSaving
	a.Err = ""
	a.Notice = ""
	return true
}

// Succeed settles an async load or mutation into AsyncReady, recording an optional user notice.
func (a *AsyncStatus) Succeed(notice string) {
	a.Phase = AsyncReady
	a.Loaded = true
	a.Err = ""
	a.Notice = notice
}

// Fail settles an async load or mutation into AsyncFailed, clearing any stale success notice.
func (a *AsyncStatus) Fail(errText string) {
	a.Phase = AsyncFailed
	a.Err = errText
	a.Notice = ""
}

// AsyncJob is a comparable, generation-guarded L2 finite-state value machine for superseding or
// cancellable client background jobs with progress (e.g. Studio SVG/PNG/GIF/MP4 export).
// Because AsyncJob is comparable, it can be projected directly through *myui.Signal[AsyncJob].
type AsyncJob struct {
	Gen      uint64
	Phase    AsyncPhase
	Kind     string
	Progress float64
	Bytes    int
	Digest   string
	Notice   string
	Err      string
}

// Running reports whether this job currently has an active in-flight generation.
func (j AsyncJob) Running() bool {
	return j.Phase == AsyncLoading
}

// Begin starts a new generation for kind, superseding any prior generation and resetting progress.
func (j *AsyncJob) Begin(kind string) uint64 {
	j.Gen++
	j.Phase = AsyncLoading
	j.Kind = kind
	j.Progress = 0
	j.Err = ""
	return j.Gen
}

// Advance updates job progress in [0, 1] when gen matches the active running generation.
func (j *AsyncJob) Advance(gen uint64, progress float64) bool {
	if j.Phase != AsyncLoading || j.Gen != gen {
		return false
	}
	if progress < 0 {
		progress = 0
	} else if progress > 1 {
		progress = 1
	}
	j.Progress = progress
	return true
}

// Succeed settles the active generation into AsyncReady and rejects late write-backs from superseded runs.
func (j *AsyncJob) Succeed(gen uint64, digest string, bytes int, notice string) bool {
	if j.Phase != AsyncLoading || j.Gen != gen {
		return false
	}
	j.Phase = AsyncReady
	j.Progress = 1
	j.Digest = digest
	j.Bytes = bytes
	j.Notice = notice
	j.Err = ""
	return true
}

// Fail settles the active generation into AsyncFailed and rejects late write-backs from superseded runs.
func (j *AsyncJob) Fail(gen uint64, errText string) bool {
	if j.Phase != AsyncLoading || j.Gen != gen {
		return false
	}
	j.Phase = AsyncFailed
	j.Err = errText
	j.Notice = ""
	return true
}

// Cancel invalidates any in-flight generation and returns a running job to AsyncIdle.
func (j *AsyncJob) Cancel() {
	j.Gen++
	if j.Phase == AsyncLoading {
		j.Phase = AsyncIdle
		j.Progress = 0
	}
}
