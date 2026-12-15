package acp

import (
	"context"
	"encoding/json"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/pkg/oar/core"
)

const (
	// OpencodeChildUpdatesCap is declared in clientCapabilities._meta on OpenCode >= 2.3.0.
	OpencodeChildUpdatesCap = "opencode/child-session-updates"
	// OpencodeChildUpdateMethod is the ACP extension notification emitted for background children on OpenCode >= 2.3.0.
	OpencodeChildUpdateMethod = "opencode/session/child_update"
	// OpencodeSteeringMethod is OpenCode v2's mid-turn steering JSON-RPC request method (2.2.7+).
	OpencodeSteeringMethod = "_session/steering"
)

// OpencodeRelease represents a parsed `opencode --version` release line (`major` 1 or 2).
type OpencodeRelease struct {
	Major      int
	Minor      int
	Patch      int
	Prerelease bool
	Version    string
}

// IsOpencodeRuntime reports whether runtimeID identifies OpenCode (`opencode` or `acp:opencode`).
func IsOpencodeRuntime(runtimeID string) bool {
	switch strings.ToLower(strings.TrimSpace(runtimeID)) {
	case "opencode", "acp:opencode":
		return true
	default:
		return false
	}
}

// ParseOpencodeRelease parses an `opencode --version` stdout line (`1.18.30`, `opencode v2.3.0`, `2.2.0-beta`).
func ParseOpencodeRelease(raw string) (*OpencodeRelease, bool) {
	line := strings.TrimSpace(raw)
	if idx := strings.IndexByte(line, '\n'); idx >= 0 {
		line = strings.TrimSpace(line[:idx])
	}
	lower := strings.ToLower(line)
	if strings.HasPrefix(lower, "opencode") {
		line = strings.TrimSpace(line[len("opencode"):])
	}
	line = strings.TrimPrefix(strings.TrimPrefix(line, "v"), "V")
	if line == "" {
		return nil, false
	}
	// Strip whitespace tail if any
	if fields := strings.Fields(line); len(fields) > 0 {
		line = fields[0]
	}
	base := line
	prerelease := false
	if dash := strings.IndexAny(base, "-+"); dash >= 0 {
		if base[dash] == '-' {
			prerelease = true
		}
		base = base[:dash]
	}
	parts := strings.Split(base, ".")
	if len(parts) != 3 {
		return nil, false
	}
	maj, err1 := strconv.Atoi(parts[0])
	minV, err2 := strconv.Atoi(parts[1])
	pat, err3 := strconv.Atoi(parts[2])
	if err1 != nil || err2 != nil || err3 != nil || (maj != 1 && maj != 2) || minV < 0 || pat < 0 {
		return nil, false
	}
	return &OpencodeRelease{
		Major:      maj,
		Minor:      minV,
		Patch:      pat,
		Prerelease: prerelease,
		Version:    line,
	}, true
}

// AtLeastV2 reports whether rel is OpenCode v2 at or above (minor, patch), treating a prerelease of the floor itself as below floor.
func (r *OpencodeRelease) AtLeastV2(minor, patch int) bool {
	if r == nil || r.Major != 2 {
		return false
	}
	if r.Minor != minor {
		return r.Minor > minor
	}
	if r.Patch != patch {
		return r.Patch > patch
	}
	return !r.Prerelease
}

// HasOpencodeBackgroundChildUpdates reports whether rel is OpenCode >= 2.3.0 (non-prerelease).
func HasOpencodeBackgroundChildUpdates(rel *OpencodeRelease) bool {
	return rel.AtLeastV2(3, 0)
}

func probeOpencodeRelease(ctx context.Context, binary string) *OpencodeRelease {
	pCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(pCtx, binary, "--version").Output()
	if err != nil {
		return nil
	}
	rel, ok := ParseOpencodeRelease(string(out))
	if !ok {
		return nil
	}
	return rel
}

// OpencodeSteeringAdvertised checks whether an ACP `initialize` reply advertises `_meta.steering.supported === true`.
func OpencodeSteeringAdvertised(initReply json.RawMessage) bool {
	v, ok := jsonPointer(initReply, "/_meta/steering/supported")
	if !ok {
		return false
	}
	b, isBool := decodeJSONBool(v)
	return isBool && b
}

func (s *acpShared) linkOpencodeSpawnedChild(update json.RawMessage) {
	if !IsOpencodeRuntime(s.runtimeID) {
		return
	}
	su, _ := strOf(update, "sessionUpdate")
	if su != "tool_call" && su != "tool_call_update" {
		return
	}
	rawChild, ok := jsonPointer(update, "/rawOutput/metadata/sessionID")
	if !ok {
		return
	}
	childID, okStr := decodeJSONString(rawChild)
	if !okStr || childID == "" {
		return
	}
	root := s.getAcpSessionID()
	if root == "" || childID == root {
		return
	}
	s.childrenMu.Lock()
	_, exists := s.children[childID]
	if !exists {
		path := []string{childID}
		s.children[childID] = path
		if sc := s.corePtr.Load(); sc != nil {
			sc.ChildSession(root, childID, path)
		}
	}
	s.childrenMu.Unlock()
}

func (s *acpShared) onOpencodeChildUpdate(ctx context.Context, rawLine string, params json.RawMessage) {
	childID, okC := strOf(params, "childSessionId")
	parentID, okP := strOf(params, "parentSessionId")
	if !okC || !okP || childID == "" || parentID == "" || childID == parentID {
		return
	}
	s.childrenMu.Lock()
	var childPath []string
	if existing, ok := s.children[childID]; ok {
		childPath = append([]string(nil), existing...)
	} else {
		root := s.getAcpSessionID()
		if pPath, okParent := s.children[parentID]; okParent {
			childPath = append(append([]string(nil), pPath...), childID)
		} else if parentID != root && parentID != "" {
			childPath = []string{parentID, childID}
		} else {
			childPath = []string{childID}
		}
		s.children[childID] = childPath
		if sc := s.corePtr.Load(); sc != nil {
			sc.ChildSession(parentID, childID, childPath)
		}
	}
	s.childrenMu.Unlock()

	msgType, _ := strOf(params, "type")
	switch msgType {
	case "update":
		pObj := decodeJSONObj(params)
		if pObj == nil || isJSONNull(pObj["update"]) {
			return
		}
		synth := mustMarshalJSON(struct {
			SessionID string          `json:"sessionId"`
			Update    json.RawMessage `json:"update"`
		}{
			SessionID: childID,
			Update:    pObj["update"],
		})
		s.onUpdate(ctx, rawLine, synth)
	case "status":
		sc := s.corePtr.Load()
		if sc == nil {
			return
		}
		statusStr, _ := strOf(params, "status")
		titleStr, hasTitle := strOf(params, "title")
		frame := sc.RecordRaw(OpencodeChildUpdateMethod+"/status", childPath, rawLine, params)
		switch statusStr {
		case "created":
			var taskPtr *string
			if hasTitle && strings.TrimSpace(titleStr) != "" {
				t := strings.TrimSpace(titleStr)
				taskPtr = &t
			}
			frame.Emit(childPath, core.EventKind{
				Type:           core.EventSubagentSpawned,
				ParentThreadID: parentID,
				ThreadID:       childID,
				Task:           taskPtr,
			})
		case "running":
			frame.Emit(childPath, core.EventKind{
				Type:     core.EventSubagentStatusChanged,
				ThreadID: childID,
				Status:   core.SubagentRunning,
			})
		case "completed":
			frame.Emit(childPath, core.EventKind{
				Type:     core.EventSubagentStatusChanged,
				ThreadID: childID,
				Status:   core.SubagentCompleted,
			})
		case "failed":
			frame.Emit(childPath, core.EventKind{
				Type:     core.EventSubagentStatusChanged,
				ThreadID: childID,
				Status:   core.SubagentErrored,
			})
		case "interrupted":
			frame.Emit(childPath, core.EventKind{
				Type:     core.EventSubagentStatusChanged,
				ThreadID: childID,
				Status:   core.SubagentInterrupted,
			})
		}
		frame.Close()
	}
}

func dispatchOpencodeV2Steer(ctx context.Context, conn *jsonRPCConn, sessionID string, blocks []json.RawMessage) error {
	steerCtx, cancel := context.WithTimeout(ctx, configTimeout)
	defer cancel()
	params := mustMarshalJSON(struct {
		SessionID string            `json:"sessionId"`
		Prompt    []json.RawMessage `json:"prompt"`
	}{
		SessionID: sessionID,
		Prompt:    blocks,
	})
	res, rErr, ioErr := conn.sendRequest(steerCtx, OpencodeSteeringMethod, params)
	if ioErr != nil {
		return ioErr
	}
	if rErr != nil {
		return core.Rejected(core.RejectionRuntimeRefused, acpError(OpencodeSteeringMethod, rErr))
	}
	outcome, _ := strOf(res, "outcome")
	switch outcome {
	case "injected":
		return nil
	case "promptRequired", "noRunningTurn":
		return core.Rejected(core.RejectionNoActiveTurn, "no running turn to steer")
	default:
		if outcome == "" {
			return nil
		}
		return core.Rejected(core.RejectionRuntimeRefused, "opencode steering answered outcome: "+outcome)
	}
}
