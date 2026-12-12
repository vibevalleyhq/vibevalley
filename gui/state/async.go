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
