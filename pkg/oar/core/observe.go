package core

import (
	"context"
	"encoding/json"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

// AttributionTier declares how sub-agent work appears in a runtime's event stream.
type AttributionTier = sessionmodel.AttributionTier

const (
	AttributionNone       = sessionmodel.AttributionNone
	AttributionOpaque     = sessionmodel.AttributionOpaque
	AttributionAttributed = sessionmodel.AttributionAttributed
	AttributionNested     = sessionmodel.AttributionNested
)

// CompositeCallKey builds an attribution-safe key `(agentPath, callID)` preventing
// cross-subagent toolCallId / turnId collisions in a flattened event stream.
func CompositeCallKey(agentPath []string, callID string) string {
	if len(agentPath) == 0 {
		return callID
	}
	return strings.Join(agentPath, "\x1f") + "\x1e" + callID
}

// SessionNode represents one root or child agent session in a SessionGraph.
type SessionNode struct {
	ID        string   `json:"id"`
	ParentID  *string  `json:"parentId,omitempty"`
	AgentName *string  `json:"agentName,omitempty"`
	AgentPath []string `json:"agentPath"`
}

// SessionEdge links a parent session (and optional originating tool call) to a child session.
type SessionEdge struct {
	ParentSessionID string   `json:"parentSessionId"`
	ChildSessionID  string   `json:"childSessionId"`
	CallID          string   `json:"callId,omitempty"`
	AgentPath       []string `json:"agentPath"`
}

// SessionGraph captures the observed parent/child session topology of a run.
type SessionGraph struct {
	RootID string        `json:"rootId"`
	Nodes  []SessionNode `json:"nodes"`
	Edges  []SessionEdge `json:"edges"`
}

// GraphOfEvents folds an Event slice into a deduplicated SessionGraph.
func GraphOfEvents(rootID string, events []Event) SessionGraph {
	g := SessionGraph{
		RootID: rootID,
		Nodes:  []SessionNode{{ID: rootID, AgentPath: []string{}}},
		Edges:  []SessionEdge{},
	}
	seenNodes := map[string]int{rootID: 0}
	seenEdges := map[string]struct{}{}

	ensureNode := func(id string, parent *string, name *string, path []string) {
		if id == "" {
			return
		}
		if idx, ok := seenNodes[id]; ok {
			if g.Nodes[idx].ParentID == nil && parent != nil {
				p := *parent
				g.Nodes[idx].ParentID = &p
			}
			if g.Nodes[idx].AgentName == nil && name != nil {
				n := *name
				g.Nodes[idx].AgentName = &n
			}
			return
		}
		var parentCopy, nameCopy *string
		if parent != nil && *parent != "" {
			p := *parent
			parentCopy = &p
		}
		if name != nil && *name != "" {
			n := *name
			nameCopy = &n
		}
		cpPath := append([]string{}, path...)
		seenNodes[id] = len(g.Nodes)
		g.Nodes = append(g.Nodes, SessionNode{
			ID:        id,
			ParentID:  parentCopy,
			AgentName: nameCopy,
			AgentPath: cpPath,
		})
	}

	addEdge := func(parent, child, callID string, path []string) {
		if parent == "" || child == "" {
			return
		}
		edgeKey := parent + "\x00" + child + "\x00" + CompositeCallKey(path, callID)
		if _, ok := seenEdges[edgeKey]; ok {
			return
		}
		seenEdges[edgeKey] = struct{}{}
		g.Edges = append(g.Edges, SessionEdge{
			ParentSessionID: parent,
			ChildSessionID:  child,
			CallID:          callID,
			AgentPath:       append([]string{}, path...),
		})
	}

	for i := range events {
		ev := &events[i]
		if ev.Kind.Type == EventSubagentSpawned && ev.Kind.ThreadID != "" {
			parent := ev.Kind.ParentThreadID
			if parent == "" {
				parent = rootID
			}
			ensureNode(parent, nil, nil, nil)
			ensureNode(ev.Kind.ThreadID, &parent, ev.Kind.AgentName, ev.AgentPath)
			callID := ""
			if len(ev.AgentPath) > 0 {
				callID = ev.AgentPath[len(ev.AgentPath)-1]
			}
			addEdge(parent, ev.Kind.ThreadID, callID, ev.AgentPath)
		}
	}
	return g
}

// GraphOfRecords folds VoyageRecords (including `child_session` markers and subagent events) into a SessionGraph.
func GraphOfRecords(rootID string, records []VoyageRecord) SessionGraph {
	var allEvents []Event
	for i := range records {
		allEvents = append(allEvents, records[i].NativeEvents...)
	}
	g := GraphOfEvents(rootID, allEvents)
	seenNodes := make(map[string]int, len(g.Nodes))
	for i, n := range g.Nodes {
		seenNodes[n.ID] = i
	}
	seenEdges := make(map[string]struct{}, len(g.Edges))
	for _, e := range g.Edges {
		seenEdges[e.ParentSessionID+"\x00"+e.ChildSessionID] = struct{}{}
	}

	for i := range records {
		rec := &records[i]
		for _, rawEv := range rec.Events {
			obj := decodeJSONObj(rawEv)
			kind, _ := getStringField(obj, "kind")
			if kind != "child_session" {
				continue
			}
			parent, _ := getStringField(obj, "parentSessionId")
			child, _ := getStringField(obj, "childSessionId")
			if parent == "" {
				parent = rootID
			}
			if child == "" {
				continue
			}
			if _, ok := seenNodes[child]; !ok {
				p := parent
				seenNodes[child] = len(g.Nodes)
				g.Nodes = append(g.Nodes, SessionNode{
					ID:        child,
					ParentID:  &p,
					AgentPath: append([]string{}, rec.AgentPath...),
				})
			}
			if _, ok := seenEdges[parent+"\x00"+child]; !ok {
				seenEdges[parent+"\x00"+child] = struct{}{}
				var callID string
				if len(rec.AgentPath) > 0 {
					callID = rec.AgentPath[len(rec.AgentPath)-1]
				}
				g.Edges = append(g.Edges, SessionEdge{
					ParentSessionID: parent,
					ChildSessionID:  child,
					CallID:          callID,
					AgentPath:       append([]string{}, rec.AgentPath...),
				})
			}
		}
	}
	return g
}

// SessionResources reports live host memory (RSS in bytes) and process count for a runtime session's process tree.
type SessionResources struct {
	RSSBytes  uint64 `json:"rss"`
	Processes int    `json:"processes"`
}

// ReadSessionResources inspects the OS process table (zero CGO) for sess.ProcessGroupID() and its descendants.
// Returns (nil, nil) when the session runs in-process, has already exited, or runs on an unsupported OS.
func ReadSessionResources(ctx context.Context, sess Session) (*SessionResources, error) {
	if sess == nil || runtime.GOOS == "windows" {
		return nil, nil
	}
	pgidPtr := sess.ProcessGroupID()
	if pgidPtr == nil || *pgidPtr == 0 {
		return nil, nil
	}
	target := int(*pgidPtr)

	out, err := exec.CommandContext(ctx, "ps", "-axo", "pid=,ppid=,pgid=,rss=").Output()
	if err != nil {
		return nil, nil
	}
	type procRow struct {
		pid  int
		ppid int
		pgid int
		rssK uint64
	}
	var rows []procRow
	inTree := map[int]bool{}
	for line := range strings.SplitSeq(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		ppid, err2 := strconv.Atoi(fields[1])
		pgid, err3 := strconv.Atoi(fields[2])
		rssK, err4 := strconv.ParseUint(fields[3], 10, 64)
		if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
			continue
		}
		rows = append(rows, procRow{pid: pid, ppid: ppid, pgid: pgid, rssK: rssK})
		if pid == target || pgid == target {
			inTree[pid] = true
		}
	}
	if len(inTree) == 0 {
		return nil, nil
	}
	// Propagate descendant membership across child process groups.
	for changed := true; changed; {
		changed = false
		for _, r := range rows {
			if !inTree[r.pid] && inTree[r.ppid] {
				inTree[r.pid] = true
				changed = true
			}
		}
	}
	var totalRSS uint64
	count := 0
	for _, r := range rows {
		if inTree[r.pid] {
			count++
			totalRSS = satAdd(totalRSS, r.rssK*1024)
		}
	}
	if count == 0 {
		return nil, nil
	}
	return &SessionResources{
		RSSBytes:  totalRSS,
		Processes: count,
	}, nil
}

// SuggestedVersionEntry records the recommended minimum CLI version for current flagship models.
type SuggestedVersionEntry struct {
	RuntimeID  string `json:"runtimeId"`
	MinVersion string `json:"minVersion"`
	Reason     string `json:"reason"`
}

// SuggestedVersionReport summarizes whether an installed runtime meets the recommended version floor.
type SuggestedVersionReport struct {
	RuntimeID        string  `json:"runtimeId"`
	InstalledVersion *string `json:"installedVersion,omitempty"`
	SuggestedVersion string  `json:"suggestedVersion,omitempty"`
	MeetsSuggestion  bool    `json:"meetsSuggestion"`
	UpgradeSuggested bool    `json:"upgradeSuggested"`
	Reason           string  `json:"reason,omitempty"`
}

var builtinSuggestedVersions = []SuggestedVersionEntry{
	{RuntimeID: "antigravity", MinVersion: "1.5.0", Reason: "ACP session handshake, model options, and swarm artifacts"},
	{RuntimeID: "claude", MinVersion: "2.1.280", Reason: "stream-json partial input deltas, subagent attribution, and latest flagship model catalog"},
	{RuntimeID: "codex", MinVersion: "0.149.0", Reason: "app-server child-thread attribution, priority service tier, and thread/fork"},
	{RuntimeID: "opencode", MinVersion: "2.3.0", Reason: "OpenCode v2 background child updates and ACP steering"},
	{RuntimeID: "kimi", MinVersion: "2.7.3", Reason: "KAP WebSocket multi-agent attribution, steering, and stopTask"},
	{RuntimeID: "minimax-code", MinVersion: "0.8.8", Reason: "ACP session handshake, per-model thinking effort options, and quota endpoint"},
	{RuntimeID: "pi", MinVersion: "1.9.0", Reason: "RPC thinking levels, extension command dispositions, and compaction"},
	{RuntimeID: "qwen", MinVersion: "0.27.0", Reason: "SDK stream-json channel and context usage readback"},
}

// SuggestedVersions returns a copy of the built-in per-runtime recommended minimum versions.
func SuggestedVersions() []SuggestedVersionEntry {
	return slices.Clone(builtinSuggestedVersions)
}

// ParseSuggestedVersions decodes a JSON map or array of suggested minimum versions.
func ParseSuggestedVersions(data []byte) ([]SuggestedVersionEntry, error) {
	var arr []SuggestedVersionEntry
	if err := json.Unmarshal(data, &arr); err == nil {
		return arr, nil
	}
	var m map[string]struct {
		MinVersion string `json:"minVersion"`
		Reason     string `json:"reason"`
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	out := make([]SuggestedVersionEntry, 0, len(m))
	for k, v := range m {
		out = append(out, SuggestedVersionEntry{RuntimeID: k, MinVersion: v.MinVersion, Reason: v.Reason})
	}
	slices.SortFunc(out, func(a, b SuggestedVersionEntry) int {
		return strings.Compare(a.RuntimeID, b.RuntimeID)
	})
	return out, nil
}

// CheckSuggestedVersion compares an Installation against the built-in suggested version floor.
// It never blocks execution: it only advises when an installed version is older than recommended.
func CheckSuggestedVersion(runtimeID string, inst Installation) SuggestedVersionReport {
	bare := strings.TrimPrefix(runtimeID, "acp:")
	var entry *SuggestedVersionEntry
	for i := range builtinSuggestedVersions {
		if builtinSuggestedVersions[i].RuntimeID == bare {
			entry = &builtinSuggestedVersions[i]
			break
		}
	}
	if entry == nil {
		return SuggestedVersionReport{
			RuntimeID:        bare,
			InstalledVersion: inst.Version,
			MeetsSuggestion:  true,
		}
	}
	rep := SuggestedVersionReport{
		RuntimeID:        bare,
		InstalledVersion: inst.Version,
		SuggestedVersion: entry.MinVersion,
	}
	if inst.Kind != InstallAvailable || inst.Version == nil {
		rep.MeetsSuggestion = false
		return rep
	}
	gotVer, okGot := parseLooseSemver(*inst.Version)
	minVer, okMin := parseLooseSemver(entry.MinVersion)
	if !okGot || !okMin {
		rep.MeetsSuggestion = true
		return rep
	}
	if compareSemverTuple(gotVer, minVer) < 0 {
		rep.MeetsSuggestion = false
		rep.UpgradeSuggested = true
		rep.Reason = entry.Reason
		return rep
	}
	rep.MeetsSuggestion = true
	return rep
}

func parseLooseSemver(raw string) ([3]uint64, bool) {
	for tok := range strings.FieldsSeq(raw) {
		tok = strings.Trim(tok, ",;()[]")
		tok = strings.TrimLeft(tok, "vV")
		if idx := strings.IndexAny(tok, "-+"); idx >= 0 {
			tok = tok[:idx]
		}
		parts := strings.Split(tok, ".")
		if len(parts) < 2 || len(parts) > 3 {
			continue
		}
		maj, err1 := strconv.ParseUint(parts[0], 10, 64)
		minV, err2 := strconv.ParseUint(parts[1], 10, 64)
		var pat uint64
		var err3 error
		if len(parts) == 3 {
			pat, err3 = strconv.ParseUint(parts[2], 10, 64)
		}
		if err1 == nil && err2 == nil && err3 == nil {
			return [3]uint64{maj, minV, pat}, true
		}
	}
	return [3]uint64{}, false
}

func compareSemverTuple(a, b [3]uint64) int {
	for i := range 3 {
		if a[i] < b[i] {
			return -1
		}
		if a[i] > b[i] {
			return 1
		}
	}
	return 0
}
