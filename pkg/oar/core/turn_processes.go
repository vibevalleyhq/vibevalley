package core

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const turnProcessReadBudget = 5 * time.Second

// TurnCleanupResult reports the outcome of ending turn-spawned processes on Abort.
type TurnCleanupResult struct {
	Kind      string `json:"kind"` // "completed" or "failed"
	Signalled int    `json:"signalled,omitempty"`
	Foreign   int    `json:"foreign,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

type procTableRow struct {
	pid   int
	ppid  int
	pgid  int
	uid   int
	start string
}

func readProcessTableSnapshot(ctx context.Context) (map[int]procTableRow, error) {
	if runtime.GOOS == "windows" {
		return nil, UnsupportedError("endTurnProcessesOnAbort", "Windows has no POSIX process groups to isolate turn processes")
	}
	tCtx, cancel := context.WithTimeout(ctx, turnProcessReadBudget)
	defer cancel()
	out, err := exec.CommandContext(tCtx, "ps", "-ax", "-o", "pid=,ppid=,pgid=,uid=,lstart=").Output()
	if err != nil {
		return nil, IoError(err.Error())
	}
	table := make(map[int]procTableRow, 256)
	for line := range bytes.SplitSeq(out, []byte{'\n'}) {
		s := strings.TrimSpace(string(line))
		if s == "" {
			continue
		}
		fields := strings.Fields(s)
		if len(fields) < 5 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		ppid, err2 := strconv.Atoi(fields[1])
		pgid, err3 := strconv.Atoi(fields[2])
		uid, err4 := strconv.Atoi(fields[3])
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil || pid <= 0 {
			continue
		}
		start := strings.Join(fields[4:], " ")
		table[pid] = procTableRow{
			pid:   pid,
			ppid:  ppid,
			pgid:  pgid,
			uid:   uid,
			start: start,
		}
	}
	return table, nil
}

// descendantRows returns every process in snapshot that belongs to rootPID's descendant tree
// (excluding rootPID itself) or shares a process group started by one of those descendants,
// excluding anything already present with the same (pid, start) in baseline.
func turnTargetRows(rootPID int, baseline, snapshot map[int]procTableRow) []procTableRow {
	if rootPID <= 0 {
		return nil
	}
	rootRow, ok := baseline[rootPID]
	if !ok {
		return nil
	}
	snapRoot, ok := snapshot[rootPID]
	if !ok || snapRoot.start != rootRow.start {
		return nil
	}

	baselinePGIDs := map[int]bool{rootRow.pgid: true}
	for _, r := range baseline {
		baselinePGIDs[r.pgid] = true
	}

	inTree := map[int]bool{rootPID: true}
	changed := true
	for changed {
		changed = false
		for pid, r := range snapshot {
			if !inTree[pid] && inTree[r.ppid] {
				inTree[pid] = true
				changed = true
			}
		}
	}

	turnPGIDs := map[int]bool{}
	var targets []procTableRow
	seen := map[int]bool{}
	for pid, r := range snapshot {
		if pid == rootPID || !inTree[pid] {
			continue
		}
		if baseRow, existed := baseline[pid]; existed && baseRow.start == r.start {
			continue
		}
		seen[pid] = true
		targets = append(targets, r)
		if r.pgid > 0 && !baselinePGIDs[r.pgid] {
			turnPGIDs[r.pgid] = true
		}
	}
	// Also include detached grandchildren whose PPID became 1/launchd if they remain in a turn-created PGID.
	for pid, r := range snapshot {
		if pid == rootPID || seen[pid] || !turnPGIDs[r.pgid] {
			continue
		}
		if baseRow, existed := baseline[pid]; existed && baseRow.start == r.start {
			continue
		}
		seen[pid] = true
		targets = append(targets, r)
	}
	return targets
}

// TurnProcessGuard implements SessionOptions.EndTurnProcessesOnAbort by comparing a pre-turn
// process-table baseline against a pre-abort snapshot and revalidating before signaling.
type TurnProcessGuard struct {
	enabled  bool
	mu       sync.Mutex
	rootPID  int
	baseline map[int]procTableRow
	targets  []procTableRow
	aborted  bool
}

// NewTurnProcessGuard constructs a TurnProcessGuard when enabled is true.
func NewTurnProcessGuard(enabled bool) *TurnProcessGuard {
	return &TurnProcessGuard{enabled: enabled}
}

// Enabled reports whether turn-process cleanup is active for this session.
func (g *TurnProcessGuard) Enabled() bool {
	return g != nil && g.enabled
}

// BeforeTurn captures the pre-turn process-table baseline for rootPID.
func (g *TurnProcessGuard) BeforeTurn(ctx context.Context, rootPID *uint32) {
	if !g.Enabled() || rootPID == nil || *rootPID == 0 {
		return
	}
	table, err := readProcessTableSnapshot(ctx)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.rootPID = int(*rootPID)
	g.targets = nil
	g.aborted = false
	if err == nil {
		g.baseline = table
	} else {
		g.baseline = nil
	}
}

// BeforeAbort captures the pre-interrupt process-table snapshot and computes turn-spawned targets.
func (g *TurnProcessGuard) BeforeAbort(ctx context.Context, rootPID *uint32) {
	if !g.Enabled() {
		return
	}
	g.mu.Lock()
	rpid := g.rootPID
	if rpid <= 0 && rootPID != nil && *rootPID > 0 {
		rpid = int(*rootPID)
		g.rootPID = rpid
	}
	base := g.baseline
	g.mu.Unlock()
	if rpid <= 0 || base == nil {
		return
	}
	snap, err := readProcessTableSnapshot(ctx)
	if err != nil {
		return
	}
	targets := turnTargetRows(rpid, base, snap)
	g.mu.Lock()
	g.targets = targets
	g.aborted = true
	g.mu.Unlock()
}

// FinishAbort revalidates and terminates turn-spawned processes after an aborted turn settles
// (or immediately after interrupt for runtimes whose interrupt finishes synchronously), recording
// a cleanup marker on sc when sc is non-nil.
func (g *TurnProcessGuard) FinishAbort(ctx context.Context, sc *SessionCore) TurnCleanupResult {
	if !g.Enabled() {
		return TurnCleanupResult{Kind: "completed"}
	}
	g.mu.Lock()
	aborted := g.aborted
	rpid := g.rootPID
	base := g.baseline
	targets := append([]procTableRow(nil), g.targets...)
	g.aborted = false
	g.targets = nil
	g.baseline = nil
	g.mu.Unlock()

	if !aborted {
		return TurnCleanupResult{Kind: "completed"}
	}
	if rpid <= 0 || base == nil {
		res := TurnCleanupResult{Kind: "failed", Reason: "no pre-turn process baseline available"}
		recordTurnCleanup(sc, res)
		return res
	}

	fresh, err := readProcessTableSnapshot(ctx)
	if err != nil {
		res := TurnCleanupResult{Kind: "failed", Reason: err.Error()}
		recordTurnCleanup(sc, res)
		return res
	}
	baseRoot, okBase := base[rpid]
	freshRoot, okFresh := fresh[rpid]
	if !okBase || !okFresh || baseRoot.start != freshRoot.start {
		res := TurnCleanupResult{Kind: "failed", Reason: "host runtime process is not present in revalidating process table"}
		recordTurnCleanup(sc, res)
		return res
	}
	// Union pre-abort targets with any descendants newly visible in fresh before turn exit.
	more := turnTargetRows(rpid, base, fresh)
	seen := make(map[int]bool, len(targets)+len(more))
	var combined []procTableRow
	for _, r := range targets {
		if !seen[r.pid] {
			seen[r.pid] = true
			combined = append(combined, r)
		}
	}
	for _, r := range more {
		if !seen[r.pid] {
			seen[r.pid] = true
			combined = append(combined, r)
		}
	}
	if len(combined) == 0 {
		res := TurnCleanupResult{Kind: "completed", Signalled: 0}
		recordTurnCleanup(sc, res)
		return res
	}

	selfUID := os.Getuid()
	var survivors []procTableRow
	signalled := 0
	foreign := 0
	failed := 0
	for _, target := range combined {
		cur, alive := fresh[target.pid]
		if !alive || cur.start != target.start {
			continue
		}
		if selfUID >= 0 && cur.uid != selfUID {
			foreign++
			continue
		}
		if err := signalSingleProcessTerm(target.pid); err == nil {
			signalled++
			survivors = append(survivors, target)
		} else {
			failed++
		}
	}

	if len(survivors) > 0 {
		time.Sleep(80 * time.Millisecond)
		if after, err := readProcessTableSnapshot(ctx); err == nil {
			for _, target := range survivors {
				if cur, alive := after[target.pid]; alive && cur.start == target.start {
					_ = signalSingleProcessKill(target.pid)
				}
			}
		}
	}

	res := TurnCleanupResult{
		Kind:      "completed",
		Signalled: signalled,
		Foreign:   foreign,
	}
	if failed > 0 {
		res.Kind = "failed"
		res.Reason = "one or more turn processes could not be signalled"
	}
	recordTurnCleanup(sc, res)
	return res
}

// ClearTurn resets per-turn baseline state when a turn completes normally without abort.
func (g *TurnProcessGuard) ClearTurn() {
	if !g.Enabled() {
		return
	}
	g.mu.Lock()
	g.baseline = nil
	g.targets = nil
	g.aborted = false
	g.mu.Unlock()
}

// OnTurnEnded settles turn-process cleanup when a root turn finishes with reason.
// Only an aborted turn signals turn-spawned processes; if an abort was requested
// after the turn had already completed normally, nothing is signalled.
func (g *TurnProcessGuard) OnTurnEnded(ctx context.Context, sc *SessionCore, reason StopReason) TurnCleanupResult {
	if !g.Enabled() {
		return TurnCleanupResult{Kind: "completed"}
	}
	if reason == StopAborted {
		return g.FinishAbort(ctx, sc)
	}
	g.mu.Lock()
	wasAborted := g.aborted
	g.baseline = nil
	g.targets = nil
	g.aborted = false
	g.mu.Unlock()
	if wasAborted {
		res := TurnCleanupResult{
			Kind:   "failed",
			Reason: "turn ended with status " + string(reason) + ", not by interrupt",
		}
		recordTurnCleanup(sc, res)
		return res
	}
	return TurnCleanupResult{Kind: "completed"}
}

func recordTurnCleanup(sc *SessionCore, res TurnCleanupResult) {
	if sc == nil {
		return
	}
	rec := NewVoyageRecord(VoyageMarker, sc.SessionID(), NowMs())
	rec.FrameType = "cleanup"
	rec.Marker = mustJSON(struct {
		Name   string            `json:"name"`
		Result TurnCleanupResult `json:"result"`
	}{Name: "cleanup", Result: res})
	sc.mu.Lock()
	if !sc.state.Lifecycle.Ended {
		sc.recordLocked(rec)
	}
	sc.mu.Unlock()
}
