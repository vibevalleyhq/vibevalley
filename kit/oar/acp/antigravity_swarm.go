package acp

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/oar/core"
)

const (
	TranscriptByteCap = 256 * 1024
	StepTextCap       = 4_000
	MaxTranscriptStep = 30
	BoardWindowCap    = 200

	toolSummaryCap  = 200
	boardReadCap    = 4 * 1024 * 1024
	worktreeDiffTTL = 5 * time.Second
)

type diffCacheEntry struct {
	refreshedAt *time.Time
	inflight    bool
	hasStats    bool
	added       uint64
	removed     uint64
}

func readWorktreeDiffStats(workspace string) (uint64, uint64, bool) {
	info, err := os.Stat(workspace)
	if err != nil || !info.IsDir() {
		return 0, 0, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.Command("git", "-C", workspace, "diff", "--numstat", "HEAD")
	out, err := core.RunOutputWithTimeout(ctx, cmd, 3*time.Second, 512*1024)
	if err != nil || out.TimedOut || !out.Success() {
		// Fallback for repos without HEAD commit yet.
		cmd2 := exec.Command("git", "-C", workspace, "diff", "--numstat")
		out2, err2 := core.RunOutputWithTimeout(ctx, cmd2, 3*time.Second, 512*1024)
		if err2 != nil || out2.TimedOut || !out2.Success() {
			return 0, 0, false
		}
		out = out2
	}
	var added, removed uint64
	for _, line := range strings.Split(out.StdoutLossy(), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		if a, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
			added += a
		}
		if r, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
			removed += r
		}
	}
	return added, removed, true
}

type fileStamp struct {
	modTime int64
	size    int64
}

func getFileStamp(path string) (fileStamp, bool) {
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return fileStamp{}, false
	}
	return fileStamp{
		modTime: info.ModTime().UnixNano(),
		size:    info.Size(),
	}, true
}

func clampText(raw string, maxRunes int) *string {
	cleaned := stripInlineDataImages(raw)
	trimmed := strings.TrimSpace(cleaned)
	if trimmed == "" {
		return nil
	}
	clamped := clampRunes(trimmed, maxRunes)
	return &clamped
}

func valueToText(raw json.RawMessage, maxRunes int) *string {
	if isJSONNull(raw) {
		return nil
	}
	if s, ok := decodeJSONString(raw); ok {
		return clampText(s, maxRunes)
	}
	if obj := decodeJSONObj(raw); obj != nil {
		if msg, ok := getObjString(obj, "message"); ok {
			return clampText(msg, maxRunes)
		}
		return clampText(string(bytes.TrimSpace(raw)), maxRunes)
	}
	return clampText(string(bytes.TrimSpace(raw)), maxRunes)
}

func summarizeToolArgs(args json.RawMessage) *string {
	if isJSONNull(args) {
		return nil
	}
	if s, ok := decodeJSONString(args); ok {
		return clampText(s, toolSummaryCap)
	}
	if obj := decodeJSONObj(args); obj != nil {
		for _, key := range []string{
			"CommandLine",
			"command",
			"Path",
			"path",
			"Query",
			"query",
			"text",
			"brief",
			"action",
			"name",
			"prompt",
		} {
			if val, ok := getObjString(obj, key); ok {
				if s := clampText(val, toolSummaryCap); s != nil {
					return s
				}
			}
		}
		if len(obj) == 0 {
			return nil
		}
		return clampText(string(bytes.TrimSpace(args)), toolSummaryCap)
	}
	return clampText(string(bytes.TrimSpace(args)), toolSummaryCap)
}

type rawTranscriptToolCall struct {
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

type rawTranscriptLine struct {
	StepIndex       uint64                  `json:"step_index"`
	Source          string                  `json:"source"`
	Kind            string                  `json:"type"`
	Status          *string                 `json:"status"`
	CreatedAt       *string                 `json:"created_at"`
	Model           *string                 `json:"model"`
	InputTokens     *uint64                 `json:"input_tokens"`
	CacheReadTokens *uint64                 `json:"cache_read_tokens"`
	OutputTokens    *uint64                 `json:"output_tokens"`
	Thinking        json.RawMessage         `json:"thinking"`
	Content         json.RawMessage         `json:"content"`
	Error           json.RawMessage         `json:"error"`
	ToolCalls       []rawTranscriptToolCall `json:"tool_calls"`
}

func nonEmptyPtr(opt *string) *string {
	if opt == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*opt)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

// ReadChildTranscript reads up to `min(limit, MaxTranscriptStep)` recent steps from
// `<base>/brain/<conversationID>/.system_generated/logs/transcript.jsonl`.
//
// Tail-seeks to at most TranscriptByteCap (256 KiB), drops any partial first line after
// seeking, clamps text fields to StepTextCap (4,000 runes), rejects symlinks and traversal
// segments, and silently ignores malformed lines.
func ReadChildTranscript(base, conversationID string, limit int) []core.ChildTranscriptStep {
	if !IsSafeSegment(conversationID) {
		return nil
	}
	path, ok := CheckNonSymlinkChain(base, []string{"brain", conversationID, ".system_generated", "logs", "transcript.jsonl"}, true)
	if !ok {
		return nil
	}
	beforeInfo, err := os.Lstat(path)
	if err != nil {
		return nil
	}
	beforeID, okBefore := identityFromFileInfo(beforeInfo)
	if !okBefore {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	openInfo, err := f.Stat()
	if err != nil {
		return nil
	}
	openID, okOpen := identityFromFileInfo(openInfo)
	if !okOpen || beforeID != openID {
		return nil
	}

	size := openInfo.Size()
	truncatedHead := size > TranscriptByteCap
	if truncatedHead {
		if _, err := f.Seek(size-TranscriptByteCap, io.SeekStart); err != nil {
			return nil
		}
	}
	buf, err := io.ReadAll(io.LimitReader(f, TranscriptByteCap))
	if err != nil {
		return nil
	}
	slice := buf
	if truncatedHead {
		nl := bytes.IndexByte(buf, '\n')
		if nl < 0 {
			return nil
		}
		slice = buf[nl+1:]
	}

	capVal := limit
	if capVal <= 0 || capVal > MaxTranscriptStep {
		capVal = MaxTranscriptStep
	}
	ring := make([]core.ChildTranscriptStep, 0, capVal)
	for _, line := range strings.Split(string(slice), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		var raw rawTranscriptLine
		if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
			continue
		}
		toolCalls := make([]core.ChildToolCall, 0, len(raw.ToolCalls))
		for _, tc := range raw.ToolCalls {
			name := strings.TrimSpace(tc.Name)
			if name == "" {
				continue
			}
			toolCalls = append(toolCalls, core.ChildToolCall{
				Name:    name,
				Summary: summarizeToolArgs(tc.Args),
			})
		}
		step := core.ChildTranscriptStep{
			StepIndex:       raw.StepIndex,
			Source:          raw.Source,
			Kind:            raw.Kind,
			Status:          nonEmptyPtr(raw.Status),
			CreatedAt:       nonEmptyPtr(raw.CreatedAt),
			Model:           nonEmptyPtr(raw.Model),
			InputTokens:     raw.InputTokens,
			CacheReadTokens: raw.CacheReadTokens,
			OutputTokens:    raw.OutputTokens,
			Thinking:        valueToText(raw.Thinking, StepTextCap),
			Content:         valueToText(raw.Content, StepTextCap),
			Error:           valueToText(raw.Error, StepTextCap),
			ToolCalls:       toolCalls,
		}
		if len(ring) == capVal {
			copy(ring, ring[1:])
			ring[capVal-1] = step
		} else {
			ring = append(ring, step)
		}
	}
	return ring
}

// ---- Native `/swarm` directory reader ---------------------------------------

type rawSwarmMeta struct {
	SwarmID   *string `json:"swarm_id"`
	CreatedAt *string `json:"created_at"`
}

type rawMembersFile struct {
	Title   *string              `json:"title"`
	Members map[string]rawMember `json:"members"`
}

type rawMember struct {
	ConversationID string  `json:"conversation_id"`
	Role           string  `json:"role"`
	Phase          string  `json:"phase"`
	WakeMode       *string `json:"wake_mode"`
	WaitSince      *uint64 `json:"wait_since"`
	LastReadSeq    *uint64 `json:"last_read_seq"`
	Killed         bool    `json:"killed"`
	Model          *string `json:"model"`
	DesiredModel   *string `json:"desired_model"`
	AppliedModel   *string `json:"applied_model"`
	WorkspaceMode  *string `json:"workspace_mode"`
	Workspace      *string `json:"workspace"`
}

type rawPlanGoal struct {
	Title *string `json:"title"`
	Line  *string `json:"line"`
}

type rawPlanThread struct {
	ID    string   `json:"id"`
	Title string   `json:"title"`
	Goal  *string  `json:"goal"`
	Tasks []string `json:"tasks"`
}

type rawPlanFile struct {
	Goal    *rawPlanGoal      `json:"goal"`
	Tasks   map[string]string `json:"tasks"`
	Threads []rawPlanThread   `json:"threads"`
}

type rawBoardLine struct {
	Seq   uint64  `json:"seq"`
	Agent string  `json:"agent"`
	Text  string  `json:"text"`
	Time  string  `json:"time"`
	Kind  *string `json:"kind"`
}

func deriveMemberState(raw rawMember) core.SwarmMemberState {
	if raw.Killed || strings.EqualFold(raw.Phase, "KILLED") {
		return core.SwarmKilled
	}
	if !strings.EqualFold(raw.Phase, "RUNNING") {
		return core.SwarmStopped
	}
	if raw.WakeMode != nil && *raw.WakeMode == "working" {
		return core.SwarmWorking
	}
	return core.SwarmWaiting
}

// SwarmReader incrementally reads Antigravity native `/swarm` sidecar files
// (`swarm.json`, `members.json`, `plan.json`, `board.jsonl`) into `core.SwarmSnapshot`.
type SwarmReader struct {
	baseDir       string
	sessionID     string
	swarmID       *string
	createdAt     *string
	swarmStamp    *fileStamp
	membersStamp  *fileStamp
	planStamp     *fileStamp
	title         *string
	members       []core.SwarmMember
	plan          *core.SwarmPlan
	boardOffset   int64
	boardIdentity *fileIdentity
	boardHead     []byte
	boardMessages []core.SwarmMessage
	boardTotal    uint64
	diffCacheMu   *sync.Mutex
	diffCache     map[string]diffCacheEntry
	diffTasks     *kitcore.TaskGroup
}

// NewSwarmReader constructs a SwarmReader for `<baseDir>/brain/<sessionID>/.system_generated/swarm`.
func NewSwarmReader(baseDir, sessionID string) *SwarmReader {
	return &SwarmReader{
		baseDir:     baseDir,
		sessionID:   sessionID,
		diffCacheMu: &sync.Mutex{},
		diffCache:   make(map[string]diffCacheEntry),
		diffTasks:   kitcore.NewTaskGroup(context.Background()),
	}
}

func (r *SwarmReader) resetBoard() {
	r.boardOffset = 0
	r.boardIdentity = nil
	r.boardHead = nil
	r.boardMessages = nil
	r.boardTotal = 0
}

func (r *SwarmReader) swarmFile(name string) (string, bool) {
	return CheckNonSymlinkChain(r.baseDir, []string{"brain", r.sessionID, ".system_generated", "swarm", name}, true)
}

// HasSwarmFile reports whether `swarm.json` exists under the session's swarm directory.
func (r *SwarmReader) HasSwarmFile() bool {
	_, ok := r.swarmFile("swarm.json")
	return ok
}

func (r *SwarmReader) refreshMeta(path string) {
	stamp, ok := getFileStamp(path)
	if !ok {
		return
	}
	if r.swarmStamp != nil && *r.swarmStamp == stamp {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var parsed rawSwarmMeta
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return
	}
	r.swarmID = nonEmptyPtr(parsed.SwarmID)
	r.createdAt = nonEmptyPtr(parsed.CreatedAt)
	r.swarmStamp = &stamp
}

func (r *SwarmReader) refreshMembers() {
	path, ok := r.swarmFile("members.json")
	if !ok {
		r.members = nil
		r.title = nil
		r.membersStamp = nil
		return
	}
	stamp, ok := getFileStamp(path)
	if !ok {
		return
	}
	if r.membersStamp != nil && *r.membersStamp == stamp {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var parsed rawMembersFile
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return
	}
	list := make([]core.SwarmMember, 0, len(parsed.Members))
	for name, m := range parsed.Members {
		state := deriveMemberState(m)
		model := nonEmptyPtr(m.AppliedModel)
		if model == nil {
			model = nonEmptyPtr(m.Model)
		}
		if model == nil {
			model = nonEmptyPtr(m.DesiredModel)
		}
		role := strings.TrimSpace(m.Role)
		if role == "" {
			if name == "coordinator" {
				role = "coordinator"
			} else {
				role = "worker"
			}
		}
		list = append(list, core.SwarmMember{
			Name:           name,
			ConversationID: m.ConversationID,
			Role:           role,
			State:          state,
			WakeMode:       nonEmptyPtr(m.WakeMode),
			WaitSince:      m.WaitSince,
			LastReadSeq:    m.LastReadSeq,
			Model:          model,
			WorkspaceMode:  nonEmptyPtr(m.WorkspaceMode),
			Workspace:      nonEmptyPtr(m.Workspace),
		})
	}
	slices.SortFunc(list, func(a, b core.SwarmMember) int {
		aCoord := a.Role == "coordinator"
		bCoord := b.Role == "coordinator"
		if aCoord != bCoord {
			if aCoord {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	r.title = nonEmptyPtr(parsed.Title)
	r.members = list
	r.membersStamp = &stamp
}

func (r *SwarmReader) refreshPlan() {
	path, ok := r.swarmFile("plan.json")
	if !ok {
		r.plan = nil
		r.planStamp = nil
		return
	}
	stamp, ok := getFileStamp(path)
	if !ok {
		return
	}
	if r.planStamp != nil && *r.planStamp == stamp {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return
	}
	var parsed rawPlanFile
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return
	}
	var goalTitle, goalLine *string
	if parsed.Goal != nil {
		goalTitle = nonEmptyPtr(parsed.Goal.Title)
		goalLine = nonEmptyPtr(parsed.Goal.Line)
	}
	tasks := make(map[string]string, len(parsed.Tasks))
	for k, v := range parsed.Tasks {
		if clamped := clampText(v, StepTextCap); clamped != nil {
			tasks[k] = *clamped
		}
	}
	threads := make([]core.SwarmPlanThread, 0, len(parsed.Threads))
	for _, t := range parsed.Threads {
		tTasks := t.Tasks
		if tTasks == nil {
			tTasks = []string{}
		}
		threads = append(threads, core.SwarmPlanThread{
			ID:    t.ID,
			Title: t.Title,
			Goal:  nonEmptyPtr(t.Goal),
			Tasks: tTasks,
		})
	}
	r.plan = &core.SwarmPlan{
		GoalTitle: goalTitle,
		GoalLine:  goalLine,
		Tasks:     tasks,
		Threads:   threads,
	}
	r.planStamp = &stamp
}

func (r *SwarmReader) refreshBoard() {
	path, ok := r.swarmFile("board.jsonl")
	if !ok {
		r.resetBoard()
		return
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return
	}
	id, okID := identityFromFileInfo(info)
	if !okID {
		return
	}
	size := info.Size()
	if (r.boardIdentity != nil && *r.boardIdentity != id) || size < r.boardOffset {
		r.resetBoard()
	}
	if size == r.boardOffset && r.boardIdentity != nil && *r.boardIdentity == id {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	openInfo, err := f.Stat()
	if err != nil {
		return
	}
	openID, okOpen := identityFromFileInfo(openInfo)
	if !okOpen || openID != id {
		return
	}
	if len(r.boardHead) > 0 {
		probe := make([]byte, len(r.boardHead))
		if _, err := io.ReadFull(f, probe); err != nil || !bytes.Equal(probe, r.boardHead) {
			r.resetBoard()
		}
	}
	if _, err := f.Seek(r.boardOffset, io.SeekStart); err != nil {
		return
	}
	buf, err := io.ReadAll(io.LimitReader(f, boardReadCap))
	if err != nil {
		return
	}
	if r.boardOffset == 0 {
		headLen := len(buf)
		if headLen > 64 {
			headLen = 64
		}
		r.boardHead = append([]byte(nil), buf[:headLen]...)
	}
	idCopy := id
	r.boardIdentity = &idCopy

	pos := 0
	for pos < len(buf) {
		relNL := bytes.IndexByte(buf[pos:], '\n')
		if relNL >= 0 {
			lineSlice := buf[pos : pos+relNL]
			pos += relNL + 1
			r.absorbBoardLine(lineSlice)
		} else {
			tail := buf[pos:]
			if r.absorbBoardLine(tail) {
				pos = len(buf)
			}
			break
		}
	}
	r.boardOffset += int64(pos)
}

func (r *SwarmReader) absorbBoardLine(line []byte) bool {
	trimmed := strings.TrimSpace(string(line))
	if trimmed == "" {
		return true
	}
	var raw rawBoardLine
	if err := json.Unmarshal([]byte(trimmed), &raw); err != nil {
		return false
	}
	text := ""
	if clamped := clampText(raw.Text, StepTextCap); clamped != nil {
		text = *clamped
	}
	msg := core.SwarmMessage{
		Seq:   raw.Seq,
		Agent: raw.Agent,
		Text:  text,
		Time:  raw.Time,
		Kind:  nonEmptyPtr(raw.Kind),
	}
	r.boardTotal++
	if len(r.boardMessages) == BoardWindowCap {
		copy(r.boardMessages, r.boardMessages[1:])
		r.boardMessages[BoardWindowCap-1] = msg
	} else {
		r.boardMessages = append(r.boardMessages, msg)
	}
	return true
}

// PollSnapshot refreshes all sidecar files and returns the current SwarmSnapshot,
// or nil if `swarm.json` is not present.
func (r *SwarmReader) PollSnapshot() *core.SwarmSnapshot {
	metaPath, ok := r.swarmFile("swarm.json")
	if !ok {
		return nil
	}
	r.refreshMeta(metaPath)
	r.refreshMembers()
	r.refreshPlan()
	r.refreshBoard()

	members := make([]core.SwarmMember, len(r.members))
	copy(members, r.members)
	if r.plan != nil {
		for i := range members {
			if task, ok := r.plan.Tasks[members[i].Name]; ok {
				t := task
				members[i].Task = &t
			}
		}
	}

	now := time.Now()
	for i := range members {
		m := &members[i]
		isolated := m.WorkspaceMode != nil && *m.WorkspaceMode != "inherit"
		if !isolated || m.Workspace == nil {
			continue
		}
		ws := *m.Workspace
		r.diffCacheMu.Lock()
		entry := r.diffCache[ws]
		fresh := entry.refreshedAt != nil && now.Sub(*entry.refreshedAt) < worktreeDiffTTL
		shouldRefresh := !fresh && !entry.inflight
		if shouldRefresh {
			entry.inflight = true
			r.diffCache[ws] = entry
		}
		hasStats := entry.hasStats
		added, removed := entry.added, entry.removed
		r.diffCacheMu.Unlock()

		if shouldRefresh {
			mu := r.diffCacheMu
			cache := r.diffCache
			wsCopy := ws
			if r.diffTasks == nil {
				r.diffTasks = kitcore.NewTaskGroup(context.Background())
			}
			r.diffTasks.Go("oar.acp_swarm_diff", func(_ context.Context) {
				a, rem, okStats := readWorktreeDiffStats(wsCopy)
				ts := time.Now()
				mu.Lock()
				cache[wsCopy] = diffCacheEntry{
					refreshedAt: &ts,
					inflight:    false,
					hasStats:    okStats,
					added:       a,
					removed:     rem,
				}
				mu.Unlock()
			})
		}
		if hasStats {
			a, rem := added, removed
			m.DiffAdded = &a
			m.DiffRemoved = &rem
		}
	}

	var workingCount, waitingCount, stoppedCount, killedCount uint32
	for _, m := range members {
		switch m.State {
		case core.SwarmWorking:
			workingCount++
		case core.SwarmWaiting:
			waitingCount++
		case core.SwarmStopped:
			stoppedCount++
		case core.SwarmKilled:
			killedCount++
		}
	}

	swarmID := r.sessionID
	if r.swarmID != nil {
		swarmID = *r.swarmID
	}
	var planCopy *core.SwarmPlan
	if r.plan != nil {
		tasksCopy := make(map[string]string, len(r.plan.Tasks))
		for k, v := range r.plan.Tasks {
			tasksCopy[k] = v
		}
		threadsCopy := make([]core.SwarmPlanThread, len(r.plan.Threads))
		copy(threadsCopy, r.plan.Threads)
		planCopy = &core.SwarmPlan{
			GoalTitle: r.plan.GoalTitle,
			GoalLine:  r.plan.GoalLine,
			Tasks:     tasksCopy,
			Threads:   threadsCopy,
		}
	}
	msgs := make([]core.SwarmMessage, len(r.boardMessages))
	copy(msgs, r.boardMessages)

	return &core.SwarmSnapshot{
		SwarmID:       swarmID,
		Title:         r.title,
		CreatedAt:     r.createdAt,
		Members:       members,
		WorkingCount:  workingCount,
		WaitingCount:  waitingCount,
		StoppedCount:  stoppedCount,
		KilledCount:   killedCount,
		Plan:          planCopy,
		Messages:      msgs,
		TotalMessages: r.boardTotal,
	}
}
