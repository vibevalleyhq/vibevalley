package notes

// DocSavePhase is the L2 mutually exclusive document persistence phase derived from DocSaveMachine L1 facts.
type DocSavePhase uint8

const (
	DocSaveClean DocSavePhase = iota
	DocSaveDirty
	DocSaveSaving
	DocSaveFailed
)

// DocSaveMachine holds the L1 monotonic revision and active-RPC facts for Notes document persistence.
// L2 flags (Dirty, Saving, Phase) are purely derived so concurrent edits or cancellations while an RPC
// is in flight can never leak a stuck "Saving..." state or prematurely clear newer unsaved edits.
type DocSaveMachine struct {
	LocalRev uint64
	CleanRev uint64
	SavedSeq uint64
	InFlight int
	LastErr  string
}

// Dirty reports whether local working blocks are ahead of the last persisted/reverted baseline.
func (m DocSaveMachine) Dirty() bool {
	return m.LocalRev > m.CleanRev
}

// Saving reports whether at least one document save RPC is currently in flight.
func (m DocSaveMachine) Saving() bool {
	return m.InFlight > 0
}

// Phase derives the L2 persistence phase deterministically from L1 facts.
func (m DocSaveMachine) Phase() DocSavePhase {
	switch {
	case m.InFlight > 0:
		return DocSaveSaving
	case m.LastErr != "":
		return DocSaveFailed
	case m.LocalRev > m.CleanRev:
		return DocSaveDirty
	default:
		return DocSaveClean
	}
}

// MarkDraftEdited increments LocalRev on an inline draft edit, leaving CleanRev behind (Dirty() == true).
func (m *DocSaveMachine) MarkDraftEdited() uint64 {
	m.LocalRev++
	return m.LocalRev
}

// FenceClean increments LocalRev to invalidate any sleeping debounce timer and aligns CleanRev
// (used when reverting/cancelling an edit, switching notes, or finishing a no-op mutation).
func (m *DocSaveMachine) FenceClean(markSaved bool) uint64 {
	m.LocalRev++
	m.CleanRev = m.LocalRev
	m.LastErr = ""
	if markSaved {
		m.SavedSeq = m.LocalRev
	}
	return m.LocalRev
}

// ResetClean aligns CleanRev to current LocalRev without bumping the revision counter
// (used when entering/switching focus onto an unmodified block).
func (m *DocSaveMachine) ResetClean(clearErr bool) {
	m.CleanRev = m.LocalRev
	if clearErr {
		m.LastErr = ""
	}
}

// BeginImmediateSave increments LocalRev and records one in-flight save RPC.
func (m *DocSaveMachine) BeginImmediateSave() uint64 {
	m.LocalRev++
	m.InFlight++
	return m.LocalRev
}

// BeginDebouncedSave starts an in-flight save RPC only if mySeq is still the latest LocalRev and dirty.
func (m *DocSaveMachine) BeginDebouncedSave(mySeq uint64) bool {
	if m.LocalRev != mySeq || !m.Dirty() {
		return false
	}
	m.InFlight++
	return true
}

// AbortSaveNoOp decrements InFlight when diff computation finds zero mutation ops to send.
func (m *DocSaveMachine) AbortSaveNoOp(mySeq uint64) {
	if m.InFlight > 0 {
		m.InFlight--
	}
	if m.LocalRev == mySeq {
		m.CleanRev = mySeq
		m.SavedSeq = mySeq
	}
}

// FinishSave settles one completed save RPC (seq == 0 settles against current LocalRev).
// InFlight is unconditionally decremented when tracked, preventing stuck Saving spinners.
func (m *DocSaveMachine) FinishSave(seq uint64, trackedInFlight bool, errText string) {
	if trackedInFlight && m.InFlight > 0 {
		m.InFlight--
	}
	if errText != "" {
		m.LastErr = errText
		return
	}
	m.LastErr = ""
	target := seq
	if target == 0 {
		target = m.LocalRev
	}
	if target > m.CleanRev {
		m.CleanRev = target
	}
	if target > m.SavedSeq {
		m.SavedSeq = target
	}
}
