package oar

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/oar/core"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

const (
	defaultCrewWaitTimeout = 30 * time.Second
	subagentDepthEnv       = "OAR_SUBAGENT_DEPTH"
)

// ParseDepth parses an OAR_SUBAGENT_DEPTH environment variable string.
func ParseDepth(text string) (int, error) {
	s := strings.TrimSpace(text)
	if s == "" {
		return 0, nil
	}
	v, err := strconv.Atoi(s)
	if err != nil || v < 0 {
		return 0, core.RejectedError(fmt.Sprintf("invalid_depth: invalid %s value", subagentDepthEnv))
	}
	return v, nil
}

// SpawnRefusalCode categorizes why a Crew refused to spawn a subagent.
type SpawnRefusalCode string

const (
	RefusedUnknownRuntime SpawnRefusalCode = "unknown_runtime"
	RefusedNotInstalled   SpawnRefusalCode = "not_installed"
	RefusedDepthLimit     SpawnRefusalCode = "depth_limit"
	RefusedRunningLimit   SpawnRefusalCode = "running_limit"
	RefusedOpenFailed     SpawnRefusalCode = "open_failed"
	RefusedRejected       SpawnRefusalCode = "rejected"
	RefusedClosed         SpawnRefusalCode = "closed"
)

// SpawnRefusal explains why a Crew spawn request was rejected before starting work.
type SpawnRefusal struct {
	Code   SpawnRefusalCode `json:"code"`
	Reason string           `json:"reason"`
}

// SpawnResult holds either the spawned ManagedSubagent or a typed SpawnRefusal.
type SpawnResult struct {
	Agent   *ManagedSubagent
	Refused *SpawnRefusal
}

// CrewOptions configures a multi-runtime subagent Crew.
type CrewOptions struct {
	Runtimes       *Registry
	MaxRunning     int
	MaxDepth       int
	CurrentDepth   *int
	Cwd            string
	LogDir         string
	Env            []core.EnvVar
	PermissionMode core.PermissionMode
}

// SpawnOptions configures a single subagent session inside a Crew.
type SpawnOptions struct {
	Runtime        string
	Task           string
	Images         []string
	Name           string
	Cwd            string
	Model          *string
	Effort         *string
	ServiceTier    *string
	Resume         *string
	Fork           *core.SessionFork
	Ephemeral      bool
	Env            []core.EnvVar
	PermissionMode *core.PermissionMode
}

// SendMode controls how Subagent.Send lands a message on a child session.
type SendMode string

const (
	SendFollowup SendMode = "followup"
	SendSteer    SendMode = "steer"
	SendQueue    SendMode = "queue"
)

// SendResult describes whether Subagent.Send was accepted and how it landed.
type SendResult struct {
	Accepted bool                    `json:"accepted"`
	Landed   core.DeliverDisposition `json:"landed,omitempty"`
	Code     string                  `json:"code,omitempty"`
	Reason   string                  `json:"reason,omitempty"`
}

// WaitOptions configures Crew.Wait.
type WaitOptions struct {
	IDs     []string
	Timeout time.Duration
}

// Crew coordinates child sessions across heterogeneous coding-agent runtimes,
// folding each child turn into a SubagentReport mailbox with depth and concurrency caps.
type Crew struct {
	registry   *Registry
	maxRunning int
	maxDepth   int
	curDepth   *int
	cwd        string
	logDir     string
	baseEnv    []core.EnvVar
	permMode   core.PermissionMode
	tasks      *kitcore.TaskGroup

	mu             sync.Mutex
	closed         bool
	starting       int
	order          []string
	agents         map[string]*ManagedSubagent
	reserved       map[string]int
	unread         []SubagentReport
	readers        map[uint64]chan struct{}
	nextReaderID   uint64
	reportHandlers map[uint64]func(SubagentReport)
	nextHandlerID  uint64
	changeHandlers map[uint64]func()
	nextChangeID   uint64
	unreadHandlers map[uint64]func()
	nextUnreadID   uint64
}

// NewCrew creates a Crew with safe defaults (DefaultRuntimes, MaxRunning 4, MaxDepth 1, Bypass permissions).
func NewCrew(opts CrewOptions) *Crew {
	reg := opts.Runtimes
	if reg == nil {
		reg = DefaultRuntimes()
	}
	maxRunning := opts.MaxRunning
	if maxRunning <= 0 {
		maxRunning = 4
	}
	maxDepth := opts.MaxDepth
	if maxDepth == 0 {
		maxDepth = 1
	} else if maxDepth < 0 {
		maxDepth = 0
	}
	var curDepth *int
	if opts.CurrentDepth != nil {
		v := *opts.CurrentDepth
		curDepth = &v
	}
	perm := opts.PermissionMode
	if perm == "" {
		perm = core.PermissionBypass
	}
	return &Crew{
		registry:       reg,
		maxRunning:     maxRunning,
		maxDepth:       maxDepth,
		curDepth:       curDepth,
		cwd:            opts.Cwd,
		logDir:         opts.LogDir,
		baseEnv:        slices.Clone(opts.Env),
		permMode:       perm,
		tasks:          kitcore.NewTaskGroup(context.Background()),
		agents:         make(map[string]*ManagedSubagent),
		reserved:       make(map[string]int),
		readers:        make(map[uint64]chan struct{}),
		reportHandlers: make(map[uint64]func(SubagentReport)),
	}
}

func (c *Crew) hostDepth(spawnEnv []core.EnvVar) (int, error) {
	if c.curDepth != nil {
		return *c.curDepth, nil
	}
	for _, kv := range slices.Backward(spawnEnv) {
		if kv.Key == subagentDepthEnv {
			return ParseDepth(kv.Value)
		}
	}
	for _, kv := range slices.Backward(c.baseEnv) {
		if kv.Key == subagentDepthEnv {
			return ParseDepth(kv.Value)
		}
	}
	return ParseDepth(os.Getenv(subagentDepthEnv))
}

func (c *Crew) runningLocked() int {
	n := c.starting
	for _, a := range c.agents {
		if a.stateAtomic() == SubagentStateRunning {
			n++
		}
	}
	return n
}

func (c *Crew) wakeLocked() {
	for _, ch := range c.readers {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

func (c *Crew) addReaderLocked() (uint64, <-chan struct{}) {
	c.nextReaderID++
	id := c.nextReaderID
	ch := make(chan struct{}, 1)
	c.readers[id] = ch
	return id, ch
}

func (c *Crew) removeReader(id uint64) {
	c.mu.Lock()
	delete(c.readers, id)
	c.mu.Unlock()
}

func (c *Crew) allocateIDLocked(name, runtimeID string) string {
	base := strings.TrimSpace(name)
	if base == "" {
		base = strings.TrimPrefix(runtimeID, "acp:")
	}
	if strings.TrimSpace(name) != "" {
		if _, exists := c.agents[base]; !exists {
			return base
		}
	}
	for n := 1; ; n++ {
		cand := fmt.Sprintf("%s-%d", base, n)
		if _, exists := c.agents[cand]; !exists {
			return cand
		}
	}
}

func sanitizeLogComponent(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "._")
	if out == "" {
		return "subagent"
	}
	return out
}

// Spawn launches an asynchronous child session on opts.Runtime and dispatches its initial task turn.
func (c *Crew) Spawn(ctx context.Context, opts SpawnOptions) SpawnResult {
	rt := resolveCrewRuntime(c.registry, opts.Runtime)
	if rt == nil {
		return SpawnResult{Refused: &SpawnRefusal{
			Code:   RefusedUnknownRuntime,
			Reason: fmt.Sprintf("unknown runtime: %s", opts.Runtime),
		}}
	}
	if strings.TrimSpace(opts.Task) == "" && len(opts.Images) == 0 {
		return SpawnResult{Refused: &SpawnRefusal{
			Code:   RefusedRejected,
			Reason: "subagent task cannot be empty",
		}}
	}
	depth, err := c.hostDepth(opts.Env)
	if err != nil {
		return SpawnResult{Refused: &SpawnRefusal{
			Code:   RefusedRejected,
			Reason: err.Error(),
		}}
	}
	if depth+1 > c.maxDepth {
		return SpawnResult{Refused: &SpawnRefusal{
			Code:   RefusedDepthLimit,
			Reason: fmt.Sprintf("subagents nest at most %d deep; do this task yourself", c.maxDepth),
		}}
	}

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return SpawnResult{Refused: &SpawnRefusal{
			Code:   RefusedClosed,
			Reason: "subagent crew is closed",
		}}
	}
	if c.runningLocked() >= c.maxRunning {
		c.mu.Unlock()
		return SpawnResult{Refused: &SpawnRefusal{
			Code:   RefusedRunningLimit,
			Reason: fmt.Sprintf("%d subagents are already running; wait for one to finish", c.maxRunning),
		}}
	}
	c.starting++
	c.mu.Unlock()

	counted := true
	releaseStarting := func() {
		if !counted {
			return
		}
		counted = false
		c.mu.Lock()
		c.starting--
		c.mu.Unlock()
	}
	defer releaseStarting()

	inst := rt.Installation(ctx)
	if inst.Kind != core.InstallAvailable {
		reason := string(inst.Kind)
		if inst.Reason != "" {
			reason = inst.Reason
		}
		return SpawnResult{Refused: &SpawnRefusal{
			Code:   RefusedNotInstalled,
			Reason: fmt.Sprintf("%s is not available (%s)", rt.ID(), reason),
		}}
	}

	cwd := strings.TrimSpace(opts.Cwd)
	if cwd == "" {
		cwd = c.cwd
	}
	if cwd == "" {
		cwd, _ = os.Getwd()
	}

	var mergedEnv []core.EnvVar
	for _, kv := range c.baseEnv {
		if kv.Key != subagentDepthEnv {
			mergedEnv = append(mergedEnv, kv)
		}
	}
	for _, kv := range opts.Env {
		if kv.Key != subagentDepthEnv {
			mergedEnv = append(mergedEnv, kv)
		}
	}
	mergedEnv = append(mergedEnv, core.EnvVar{Key: subagentDepthEnv, Value: strconv.Itoa(depth + 1)})

	perm := c.permMode
	if opts.PermissionMode != nil && *opts.PermissionMode != "" {
		perm = *opts.PermissionMode
	}

	var logPath string
	if c.logDir != "" {
		if mkErr := os.MkdirAll(c.logDir, 0o700); mkErr == nil {
			prefix := opts.Name
			if prefix == "" {
				prefix = rt.ID()
			}
			logPath = filepath.Join(c.logDir, fmt.Sprintf("%s-%d.jsonl", sanitizeLogComponent(prefix), core.NowMs()))
		}
	}

	sessOpts := core.SessionOptions{
		Cwd:            cwd,
		Model:          opts.Model,
		Effort:         opts.Effort,
		ServiceTier:    opts.ServiceTier,
		Resume:         opts.Resume,
		Fork:           opts.Fork,
		Ephemeral:      opts.Ephemeral,
		Env:            mergedEnv,
		RecordTo:       logPath,
		PermissionMode: perm,
	}
	sess, err := rt.Open(ctx, sessOpts)
	if err != nil {
		return SpawnResult{Refused: &SpawnRefusal{
			Code:   RefusedOpenFailed,
			Reason: err.Error(),
		}}
	}

	eventsRx := sess.Events()

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		sess.Dispose(ctx)
		return SpawnResult{Refused: &SpawnRefusal{
			Code:   RefusedClosed,
			Reason: "subagent crew closed during spawn",
		}}
	}
	id := c.allocateIDLocked(opts.Name, rt.ID())
	agent := newManagedSubagent(c, id, strings.TrimSpace(opts.Name), rt.ID(), logPath, sess)
	modelID := ""
	if opts.Model != nil {
		modelID = strings.TrimSpace(*opts.Model)
	}
	agent.obs = subagentObserveState{
		model:       modelID,
		task:        strings.TrimSpace(opts.Task),
		attribution: rt.Capabilities().Attribution,
		depth:       depth + 1,
		startedAtMs: core.NowMs(),
	}
	agent.recordPrompt(opts.Task)
	c.agents[id] = agent
	c.order = append(c.order, id)
	c.starting--
	counted = false
	c.mu.Unlock()

	c.tasks.Go("oar.crew_watch", func(context.Context) {
		agent.watchEvents(eventsRx)
	})

	blocks := buildSubagentBlocks(opts.Task, opts.Images)
	origin := core.InputOrigin{Kind: core.OriginSystem, Source: "crew_spawn"}
	if err := sess.PromptWith(ctx, blocks, core.TurnOptions{Origin: &origin}); err != nil {
		_ = agent.Close(ctx)
		c.mu.Lock()
		delete(c.agents, id)
		c.order = slices.DeleteFunc(c.order, func(x string) bool { return x == id })
		c.mu.Unlock()
		return SpawnResult{Refused: &SpawnRefusal{
			Code:   RefusedRejected,
			Reason: err.Error(),
		}}
	}
	c.notifyChange()
	return SpawnResult{Agent: agent}
}

func buildSubagentBlocks(task string, images []string) []core.ContentBlock {
	var blocks []core.ContentBlock
	if task != "" {
		blocks = append(blocks, core.TextBlock(task))
	}
	for _, img := range images {
		if strings.TrimSpace(img) != "" {
			blocks = append(blocks, core.ImageBlock(strings.TrimSpace(img)))
		}
	}
	return blocks
}

// Run spawns a subagent and blocks until its first turn produces a SubagentReport (or the child exits).
func (c *Crew) Run(ctx context.Context, opts SpawnOptions) (*SubagentReport, *SpawnRefusal, error) {
	res := c.Spawn(ctx, opts)
	if res.Refused != nil {
		return nil, res.Refused, nil
	}
	rep, err := c.Next(ctx, res.Agent.ID())
	return rep, nil, err
}

func (c *Crew) receiveReport(rep SubagentReport) {
	c.mu.Lock()
	isReserved := c.reserved[rep.ID] > 0
	var handlers []func(SubagentReport)
	if !isReserved && len(c.reportHandlers) > 0 {
		handlers = make([]func(SubagentReport), 0, len(c.reportHandlers))
		for _, h := range c.reportHandlers {
			handlers = append(handlers, h)
		}
	}
	c.mu.Unlock()

	if len(handlers) > 0 {
		handled := false
		for _, h := range handlers {
			func() {
				defer func() {
					if recover() == nil {
						handled = true
					}
				}()
				h(rep)
			}()
		}
		if handled {
			return
		}
	}

	c.mu.Lock()
	c.unread = append(c.unread, rep)
	c.wakeLocked()
	c.mu.Unlock()
	if !isReserved {
		c.notifyUnread()
	}
}

// Get looks up a spawned subagent by ID.
func (c *Crew) Get(id string) *ManagedSubagent {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.agents[id]
}

// List returns snapshots of all spawned subagents in spawn order.
func (c *Crew) List() []SubagentInfo {
	c.mu.Lock()
	agents := make([]*ManagedSubagent, 0, len(c.order))
	for _, id := range c.order {
		if a, ok := c.agents[id]; ok {
			agents = append(agents, a)
		}
	}
	c.mu.Unlock()
	out := make([]SubagentInfo, len(agents))
	for i, a := range agents {
		out[i] = a.Info()
	}
	return out
}

// Unread returns a non-destructive copy of all unconsumed SubagentReports.
func (c *Crew) Unread() []SubagentReport {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.unread)
}

// UnreadRefs lists `{id, turn}` pairs currently waiting in the unread mailbox without consuming them.
func (c *Crew) UnreadRefs() []UnreadReportRef {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]UnreadReportRef, len(c.unread))
	for i, r := range c.unread {
		out[i] = UnreadReportRef{ID: r.ID, Turn: r.Turn}
	}
	return out
}

func (c *Crew) takeUnreadLocked(ids []string) []SubagentReport {
	wants := func(r SubagentReport) bool {
		if len(ids) == 0 {
			return c.reserved[r.ID] == 0
		}
		return slices.Contains(ids, r.ID)
	}
	var taken, rem []SubagentReport
	for _, r := range c.unread {
		if wants(r) {
			taken = append(taken, r)
		} else {
			rem = append(rem, r)
		}
	}
	c.unread = rem
	return taken
}

// Wait consumes matching unread reports, waiting up to opts.Timeout (default 30s; <0 means immediate) if none are ready.
func (c *Crew) Wait(ctx context.Context, opts WaitOptions) ([]SubagentReport, error) {
	timeout := opts.Timeout
	if timeout == 0 {
		timeout = defaultCrewWaitTimeout
	}
	var timer *time.Timer
	var timerC <-chan time.Time
	if timeout > 0 {
		timer = time.NewTimer(timeout)
		defer timer.Stop()
		timerC = timer.C
	}

	c.mu.Lock()
	if taken := c.takeUnreadLocked(opts.IDs); len(taken) > 0 || timeout < 0 || c.closed {
		c.mu.Unlock()
		return taken, nil
	}
	readerID, wakeCh := c.addReaderLocked()
	c.mu.Unlock()
	defer c.removeReader(readerID)

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timerC:
			c.mu.Lock()
			taken := c.takeUnreadLocked(opts.IDs)
			c.mu.Unlock()
			return taken, nil
		case <-wakeCh:
			c.mu.Lock()
			taken := c.takeUnreadLocked(opts.IDs)
			closed := c.closed
			c.mu.Unlock()
			if len(taken) > 0 || closed {
				return taken, nil
			}
		}
	}
}

// Next reserves id's next report so unscoped Wait calls cannot steal it, waiting until the report arrives or id closes.
func (c *Crew) Next(ctx context.Context, id string) (*SubagentReport, error) {
	c.mu.Lock()
	c.reserved[id]++
	readerID, wakeCh := c.addReaderLocked()
	c.mu.Unlock()

	defer func() {
		c.removeReader(readerID)
		c.mu.Lock()
		if c.reserved[id] <= 1 {
			delete(c.reserved, id)
		} else {
			c.reserved[id]--
		}
		c.mu.Unlock()
	}()

	takeOneLocked := func() *SubagentReport {
		for i := range c.unread {
			if c.unread[i].ID == id {
				rep := c.unread[i]
				c.unread = append(c.unread[:i], c.unread[i+1:]...)
				return &rep
			}
		}
		return nil
	}

	for {
		c.mu.Lock()
		if rep := takeOneLocked(); rep != nil {
			c.mu.Unlock()
			return rep, nil
		}
		ag := c.agents[id]
		done := c.closed || ag == nil || ag.stateAtomic() == SubagentStateClosed
		if done {
			rep := takeOneLocked()
			c.mu.Unlock()
			return rep, nil
		}
		c.mu.Unlock()

		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-wakeCh:
		}
	}
}

// OnReport registers an application hook receiving every unreserved SubagentReport instead of queuing it in Unread.
// Returns an unsubscribe function.
func (c *Crew) OnReport(handler func(SubagentReport)) func() {
	if handler == nil {
		return func() {}
	}
	c.mu.Lock()
	c.nextHandlerID++
	id := c.nextHandlerID
	c.reportHandlers[id] = handler
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		delete(c.reportHandlers, id)
		c.mu.Unlock()
	}
}

// Close terminates all subagents in the Crew, refuses future spawns, and wakes pending Wait/Next calls.
func (c *Crew) Close(ctx context.Context) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	agents := make([]*ManagedSubagent, 0, len(c.agents))
	for _, a := range c.agents {
		agents = append(agents, a)
	}
	c.wakeLocked()
	c.mu.Unlock()

	var wg sync.WaitGroup
	for _, a := range agents {
		wg.Go(func() {
			_ = a.Close(ctx)
		})
	}
	wg.Wait()
	c.tasks.Shutdown(2 * time.Second)

	c.mu.Lock()
	c.wakeLocked()
	c.mu.Unlock()
}

// ManagedSubagent wraps one child Session inside a Crew.
type ManagedSubagent struct {
	crew      *Crew
	id        string
	name      string
	runtimeID string
	logPath   string
	session   core.Session

	mu        sync.Mutex
	state     SubagentState
	turns     int
	disposed  bool
	observers []chan *SubagentReport
	obs       subagentObserveState
}

func newManagedSubagent(crew *Crew, id, name, runtimeID, logPath string, sess core.Session) *ManagedSubagent {
	return &ManagedSubagent{
		crew:      crew,
		id:        id,
		name:      name,
		runtimeID: runtimeID,
		logPath:   logPath,
		session:   sess,
		state:     SubagentStateRunning,
	}
}

func (a *ManagedSubagent) ID() string            { return a.id }
func (a *ManagedSubagent) Name() string          { return a.name }
func (a *ManagedSubagent) Runtime() string       { return a.runtimeID }
func (a *ManagedSubagent) Session() core.Session { return a.session }

func (a *ManagedSubagent) stateAtomic() SubagentState {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.state
}

// Info returns a point-in-time summary of the subagent.
func (a *ManagedSubagent) Info() SubagentInfo {
	a.mu.Lock()
	defer a.mu.Unlock()
	return SubagentInfo{
		ID:        a.id,
		Name:      a.name,
		Runtime:   a.runtimeID,
		SessionID: a.session.ID(),
		State:     a.state,
		Turns:     a.turns,
		Log:       a.logPath,
	}
}

// NextReport observes the subagent's next finished turn report without consuming it from Crew.Unread().
func (a *ManagedSubagent) NextReport(ctx context.Context) (*SubagentReport, error) {
	a.mu.Lock()
	if a.state == SubagentStateClosed {
		a.mu.Unlock()
		return nil, nil
	}
	ch := make(chan *SubagentReport, 1)
	a.observers = append(a.observers, ch)
	a.mu.Unlock()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case rep := <-ch:
		return rep, nil
	}
}

// Send dispatches a follow-up, mid-turn steer, or queued message to the subagent.
func (a *ManagedSubagent) Send(ctx context.Context, message string, images []string, mode SendMode) (SendResult, error) {
	if mode == "" {
		mode = SendFollowup
	}
	blocks := buildSubagentBlocks(message, images)
	if len(blocks) == 0 {
		return SendResult{Accepted: false, Code: core.RejectionUnsupported, Reason: "empty subagent message"}, nil
	}

	a.crew.mu.Lock()
	if a.crew.closed {
		a.crew.mu.Unlock()
		return SendResult{Accepted: false, Code: "closed", Reason: "crew is closed"}, nil
	}
	st := a.stateAtomic()
	if st == SubagentStateClosed {
		a.crew.mu.Unlock()
		return SendResult{Accepted: false, Code: core.RejectionDisposed, Reason: "subagent is closed"}, nil
	}
	needsSlot := st == SubagentStateIdle && (mode == SendFollowup || mode == SendQueue)
	if needsSlot && a.crew.runningLocked() >= a.crew.maxRunning {
		a.crew.mu.Unlock()
		return SendResult{
			Accepted: false,
			Code:     string(RefusedRunningLimit),
			Reason:   fmt.Sprintf("%d subagents are already running; wait for one to finish", a.crew.maxRunning),
		}, nil
	}
	if needsSlot {
		a.mu.Lock()
		a.state = SubagentStateRunning
		a.mu.Unlock()
	}
	a.crew.mu.Unlock()

	var when core.DeliverWhen
	switch mode {
	case SendSteer:
		when = core.DeliverSteer
	case SendQueue:
		when = core.DeliverQueue
	default:
		when = core.DeliverAuto
	}
	origin := core.InputOrigin{Kind: core.OriginSystem, Source: "crew_send"}
	res, err := core.Deliver(ctx, a.session, blocks, core.DeliverOptions{
		When:   when,
		Origin: &origin,
	})
	if !res.Accepted {
		if needsSlot && a.session.Status() == core.StatusIdle {
			a.mu.Lock()
			if a.state != SubagentStateClosed {
				a.state = SubagentStateIdle
			}
			a.mu.Unlock()
		}
		code := res.Outcome.Code
		reason := res.Outcome.Reason
		if err != nil {
			if rc, ok := core.RejectionCodeOf(err); ok {
				code = rc
			} else if code == "" {
				code = "rejected"
			}
			if reason == "" {
				reason = err.Error()
			}
		}
		return SendResult{Accepted: false, Code: code, Reason: reason}, nil
	}
	a.recordPrompt(message)
	a.crew.notifyChange()
	return SendResult{Accepted: true, Landed: res.Landed}, nil
}

// Interrupt aborts the subagent's active turn.
func (a *ManagedSubagent) Interrupt(ctx context.Context) (core.ControlOutcome, error) {
	ins, ok := core.InspectSession(a.session)
	if !ok {
		return core.ControlOutcome{Action: core.ActionAbort, Status: core.ControlUnsupported}, a.session.Abort(ctx)
	}
	out, err := ins.Control(ctx, core.ActionAbort, "", "", "")
	a.crew.notifyChange()
	return out, err
}

// Close disposes the subagent session and transitions it to SubagentStateClosed.
func (a *ManagedSubagent) Close(ctx context.Context) error {
	a.mu.Lock()
	a.disposed = true
	a.mu.Unlock()
	a.session.Dispose(ctx)
	a.crew.notifyChange()
	return nil
}

func (a *ManagedSubagent) publishTurnLocked(_ SubagentReport) []chan *SubagentReport {
	obs := a.observers
	a.observers = nil
	return obs
}

func (a *ManagedSubagent) watchEvents(rx <-chan core.Event) {
	var (
		turnOpen    bool
		textBuf     strings.Builder
		thinkingBuf strings.Builder
		lastErr     string
	)

	emitReport := func(outcome TurnOutcome, usage core.Usage) {
		a.mu.Lock()
		a.turns++
		turnNum := a.turns
		if a.state != SubagentStateClosed {
			a.state = SubagentStateIdle
		}
		rep := SubagentReport{
			ID:        a.id,
			Name:      a.name,
			Runtime:   a.runtimeID,
			SessionID: a.session.ID(),
			Turn:      turnNum,
			Outcome:   outcome,
			Text:      textBuf.String(),
			Usage:     usage,
			Log:       a.logPath,
			EndedAt:   core.NowMs(),
		}
		a.recordTurnReportLocked(rep, thinkingBuf.String())
		obs := a.publishTurnLocked(rep)
		a.mu.Unlock()

		textBuf.Reset()
		thinkingBuf.Reset()
		lastErr = ""
		turnOpen = false

		for _, ch := range obs {
			cp := rep
			ch <- &cp
			close(ch)
		}
		a.crew.receiveReport(rep)
		a.crew.notifyChange()
	}

	for ev := range rx {
		if len(ev.AgentPath) != 0 {
			continue
		}
		switch ev.Kind.Type {
		case core.EventSessionStarted:
			if ev.Kind.Model != nil && strings.TrimSpace(*ev.Kind.Model) != "" {
				a.mu.Lock()
				a.obs.model = strings.TrimSpace(*ev.Kind.Model)
				a.mu.Unlock()
			}
		case core.EventTurnStarted:
			turnOpen = true
			textBuf.Reset()
			thinkingBuf.Reset()
			lastErr = ""
			a.mu.Lock()
			if a.state != SubagentStateClosed {
				a.state = SubagentStateRunning
			}
			a.mu.Unlock()
			a.crew.notifyChange()
		case core.EventThinkingDelta:
			thinkingBuf.WriteString(ev.Kind.Text)
		case core.EventToolCallStarted:
			a.recordToolCallStart(ev.Kind.Name, ev.Kind.Input)
		case core.EventTextDelta:
			if !turnOpen {
				turnOpen = true
			}
			textBuf.WriteString(ev.Kind.Text)
		case core.EventError:
			lastErr = ev.Kind.Message
		case core.EventTurnFinished:
			var outcome TurnOutcome
			switch ev.Kind.Reason {
			case core.StopCompleted, core.StopMaxTurns:
				outcome = TurnOutcome{Kind: OutcomeCompleted}
			case core.StopAborted:
				outcome = TurnOutcome{Kind: OutcomeAborted}
			default:
				reason := lastErr
				if reason == "" && ev.Kind.Failure != nil {
					reason = ev.Kind.Failure.Reason
				}
				if reason == "" {
					reason = "turn failed"
				}
				fd := core.ParseFailure(reason)
				if ev.Kind.Failure != nil {
					fd = *ev.Kind.Failure
				}
				outcome = TurnOutcome{Kind: OutcomeFailed, Reason: reason, Failure: &fd}
			}
			emitReport(outcome, ev.Kind.Usage)
		case core.EventSessionEnded:
			if turnOpen {
				a.mu.Lock()
				disposed := a.disposed
				a.mu.Unlock()
				if disposed {
					emitReport(TurnOutcome{Kind: OutcomeAborted}, core.Usage{})
				} else {
					reason := lastErr
					if reason == "" {
						reason = "runtime_exited"
					}
					fd := core.ParseFailure(reason)
					emitReport(TurnOutcome{Kind: OutcomeFailed, Reason: reason, Failure: &fd}, core.Usage{})
				}
			}
		}
	}

	if turnOpen {
		a.mu.Lock()
		disposed := a.disposed
		a.mu.Unlock()
		if disposed {
			emitReport(TurnOutcome{Kind: OutcomeAborted}, core.Usage{})
		} else {
			reason := lastErr
			if reason == "" {
				reason = "runtime_exited"
			}
			fd := core.ParseFailure(reason)
			emitReport(TurnOutcome{Kind: OutcomeFailed, Reason: reason, Failure: &fd}, core.Usage{})
		}
	}

	a.mu.Lock()
	a.state = SubagentStateClosed
	remObs := a.observers
	a.observers = nil
	a.mu.Unlock()
	for _, ch := range remObs {
		ch <- nil
		close(ch)
	}

	a.crew.mu.Lock()
	a.crew.wakeLocked()
	a.crew.mu.Unlock()
	a.crew.notifyChange()
}

// SubagentState describes the live execution state of a ManagedSubagent.
type SubagentState string

const (
	SubagentStateRunning SubagentState = "running"
	SubagentStateIdle    SubagentState = "idle"
	SubagentStateClosed  SubagentState = "closed"
)

// TurnOutcomeKind discriminates how a subagent turn ended.
type TurnOutcomeKind string

const (
	OutcomeCompleted TurnOutcomeKind = "completed"
	OutcomeAborted   TurnOutcomeKind = "aborted"
	OutcomeFailed    TurnOutcomeKind = "failed"
)

// TurnOutcome summarizes the terminal disposition of one subagent turn.
type TurnOutcome struct {
	Kind    TurnOutcomeKind     `json:"kind"`
	Reason  string              `json:"reason,omitempty"`
	Failure *core.FailureDetail `json:"failure,omitempty"`
}

// SubagentReport captures one finished root turn of a child runtime session.
type SubagentReport struct {
	ID        string      `json:"id"`
	Name      string      `json:"name,omitempty"`
	Runtime   string      `json:"runtime"`
	SessionID string      `json:"sessionId"`
	Turn      int         `json:"turn"`
	Outcome   TurnOutcome `json:"outcome"`
	Text      string      `json:"text"`
	Usage     core.Usage  `json:"usage"`
	Log       string      `json:"log,omitempty"`
	EndedAt   uint64      `json:"endedAt"`
}

// SubagentInfo summarizes the current state of a spawned subagent.
type SubagentInfo struct {
	ID        string        `json:"id"`
	Name      string        `json:"name,omitempty"`
	Runtime   string        `json:"runtime"`
	SessionID string        `json:"sessionId"`
	State     SubagentState `json:"state"`
	Turns     int           `json:"turns"`
	Log       string        `json:"log,omitempty"`
}

// UnreadReportRef identifies an unconsumed SubagentReport waiting in a Crew mailbox.
type UnreadReportRef struct {
	ID   string `json:"id"`
	Turn int    `json:"turn"`
}

// ParsedReport holds the structured fields decoded by ParseReport.
type ParsedReport struct {
	ID        string
	Name      string
	Runtime   string
	Turn      int
	Outcome   TurnOutcome
	SessionID string
	Body      string
}

// ToSessionModel converts an OAR SubagentReport into the strongly-typed sessionmodel.SubagentReport struct.
func (r SubagentReport) ToSessionModel() sessionmodel.SubagentReport {
	outcome := sessionmodel.SubagentOutcomeCompleted
	switch r.Outcome.Kind {
	case OutcomeAborted:
		outcome = sessionmodel.SubagentOutcomeAborted
	case OutcomeFailed:
		outcome = sessionmodel.SubagentOutcomeFailed
	}
	var reasonPtr *string
	if s := strings.TrimSpace(r.Outcome.Reason); s != "" {
		reasonPtr = &s
	}
	var inTok, outTok *int64
	if r.Usage.InputTokens != nil {
		v := int64(*r.Usage.InputTokens)
		inTok = &v
	}
	if r.Usage.OutputTokens != nil {
		v := int64(*r.Usage.OutputTokens)
		outTok = &v
	}
	return sessionmodel.SubagentReport{
		MemberID:       r.ID,
		Name:           r.Name,
		Runtime:        r.Runtime,
		ChildSessionID: r.SessionID,
		Turn:           r.Turn,
		Outcome:        outcome,
		Reason:         reasonPtr,
		Body:           r.Text,
		InputTokens:    inTok,
		OutputTokens:   outTok,
	}
}

// FormatReport renders a SubagentReport into the canonical 1-line header + body handoff format
// suitable for delivering straight into a parent session.
func FormatReport(r SubagentReport) string {
	return r.ToSessionModel().FormatWakeupPrompt()
}

// ParseReport parses a string produced by FormatReport back into its structured components.
func ParseReport(text string) (*ParsedReport, bool) {
	rep, ok := sessionmodel.ParseSubagentReportPrompt(text)
	if !ok {
		return nil, false
	}
	outcome := TurnOutcome{Kind: TurnOutcomeKind(rep.Outcome)}
	if rep.Outcome == sessionmodel.SubagentOutcomeFailed && rep.Reason != nil && *rep.Reason != "" {
		fd := core.ParseFailure(*rep.Reason)
		outcome.Reason = *rep.Reason
		outcome.Failure = &fd
	}
	return &ParsedReport{
		ID:        rep.MemberID,
		Name:      rep.Name,
		Runtime:   rep.Runtime,
		Turn:      rep.Turn,
		Outcome:   outcome,
		SessionID: rep.ChildSessionID,
		Body:      rep.Body,
	}, true
}

// ReportOrigin builds the InputOrigin tagging a parent wakeup from report r.
func ReportOrigin(r SubagentReport) core.InputOrigin {
	return core.InputOrigin{
		Kind:   core.OriginSubagent,
		Source: r.ID,
	}
}

// DeliverReportToParent formats r and delivers it into parent (prompting if idle, steering or queueing if busy).
func DeliverReportToParent(ctx context.Context, parent core.Session, r SubagentReport) (core.DeliverResult, error) {
	origin := ReportOrigin(r)
	return core.Deliver(ctx, parent, []core.ContentBlock{core.TextBlock(FormatReport(r))}, core.DeliverOptions{
		Origin: &origin,
	})
}

const maxSubagentRecordedSteps = 120

type subagentObserveState struct {
	model       string
	task        string
	attribution sessionmodel.AttributionTier
	depth       int
	startedAtMs uint64
	endedAtMs   uint64
	totalTokens int64
	lastOutcome TurnOutcomeKind
	lastSummary string
	steps       []core.ChildTranscriptStep
	nextStepIdx uint64
}

func resolveCrewRuntime(reg *Registry, rawID string) core.Runtime {
	trimmed := strings.TrimSpace(rawID)
	if trimmed == "" || reg == nil {
		return nil
	}
	if rt := reg.Get(trimmed); rt != nil {
		return rt
	}
	lower := strings.ToLower(strings.TrimPrefix(trimmed, "acp:"))
	switch lower {
	case "agy", "antigravity":
		lower = "antigravity"
	case "claude-code", "claudecode":
		lower = "claude"
	case "pi-agent", "pi-coding-agent":
		lower = "pi"
	case "deepseek", "deepseek-harness":
		lower = "dsh"
	case "mcode", "minimax":
		lower = "minimax-code"
	}
	if rt := reg.Get(lower); rt != nil {
		return rt
	}
	return reg.Get("acp:" + lower)
}

func (a *ManagedSubagent) appendStepLocked(kind, source string, content, thinking, errText *string, toolCalls []core.ChildToolCall, usage *core.Usage) {
	a.obs.nextStepIdx++
	var modelPtr *string
	if a.obs.model != "" {
		m := a.obs.model
		modelPtr = &m
	}
	step := core.ChildTranscriptStep{
		StepIndex: a.obs.nextStepIdx,
		Source:    source,
		Kind:      kind,
		Model:     modelPtr,
		Thinking:  thinking,
		Content:   content,
		Error:     errText,
		ToolCalls: toolCalls,
	}
	if step.ToolCalls == nil {
		step.ToolCalls = []core.ChildToolCall{}
	}
	if usage != nil {
		step.InputTokens = usage.InputTokens
		step.CacheReadTokens = usage.CacheReadTokens
		step.OutputTokens = usage.OutputTokens
	}
	a.obs.steps = append(a.obs.steps, step)
	if len(a.obs.steps) > maxSubagentRecordedSteps {
		a.obs.steps = slices.Clone(a.obs.steps[len(a.obs.steps)-maxSubagentRecordedSteps:])
	}
}

func (a *ManagedSubagent) recordPrompt(text string) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return
	}
	a.mu.Lock()
	if a.obs.task == "" {
		a.obs.task = trimmed
	}
	a.appendStepLocked("user", "user", &trimmed, nil, nil, nil, nil)
	a.mu.Unlock()
}

func (a *ManagedSubagent) recordToolCallStart(name string, rawInput []byte) {
	toolName := strings.TrimSpace(name)
	if toolName == "" {
		toolName = "tool"
	}
	var summaryPtr *string
	if s := strings.TrimSpace(string(rawInput)); s != "" && s != "null" && s != "{}" {
		if len(s) > 240 {
			s = s[:240] + "…"
		}
		summaryPtr = &s
	}
	a.mu.Lock()
	a.appendStepLocked("tool", "assistant", nil, nil, nil, []core.ChildToolCall{{
		Name:    toolName,
		Summary: summaryPtr,
	}}, nil)
	a.mu.Unlock()
	a.crew.notifyChange()
}

func (a *ManagedSubagent) recordTurnReportLocked(rep SubagentReport, thinking string) {
	now := rep.EndedAt
	if now == 0 {
		now = core.NowMs()
	}
	a.obs.endedAtMs = now
	a.obs.lastOutcome = rep.Outcome.Kind
	if rep.Usage.InputTokens != nil {
		a.obs.totalTokens += int64(*rep.Usage.InputTokens)
	}
	if rep.Usage.OutputTokens != nil {
		a.obs.totalTokens += int64(*rep.Usage.OutputTokens)
	}
	summary := strings.TrimSpace(rep.Text)
	if summary == "" && rep.Outcome.Reason != "" {
		summary = strings.TrimSpace(rep.Outcome.Reason)
	}
	if summary != "" {
		a.obs.lastSummary = summary
	}
	var contentPtr, thinkPtr, errPtr *string
	if s := strings.TrimSpace(rep.Text); s != "" {
		contentPtr = &s
	}
	if th := strings.TrimSpace(thinking); th != "" {
		thinkPtr = &th
	}
	if rep.Outcome.Kind == OutcomeFailed && strings.TrimSpace(rep.Outcome.Reason) != "" {
		r := strings.TrimSpace(rep.Outcome.Reason)
		errPtr = &r
	}
	if contentPtr != nil || thinkPtr != nil || errPtr != nil {
		a.appendStepLocked("assistant", "assistant", contentPtr, thinkPtr, errPtr, nil, &rep.Usage)
	}
}

func (a *ManagedSubagent) memberSnapshot() sessionmodel.CrewMemberItem {
	a.mu.Lock()
	defer a.mu.Unlock()
	status := sessionmodel.CrewStatusRunning
	switch a.state {
	case SubagentStateRunning:
		status = sessionmodel.CrewStatusRunning
	case SubagentStateIdle:
		switch a.obs.lastOutcome {
		case OutcomeFailed:
			status = sessionmodel.CrewStatusFailed
		case OutcomeAborted:
			status = sessionmodel.CrewStatusStopped
		default:
			status = sessionmodel.CrewStatusDone
		}
	case SubagentStateClosed:
		switch a.obs.lastOutcome {
		case OutcomeFailed:
			status = sessionmodel.CrewStatusFailed
		case OutcomeCompleted:
			status = sessionmodel.CrewStatusDone
		default:
			status = sessionmodel.CrewStatusStopped
		}
	}
	var durMs int64
	if a.obs.startedAtMs > 0 {
		end := a.obs.endedAtMs
		if a.state == SubagentStateRunning || end < a.obs.startedAtMs {
			end = core.NowMs()
		}
		if end >= a.obs.startedAtMs {
			durMs = int64(end - a.obs.startedAtMs)
		}
	}
	displayName := a.name
	if displayName == "" {
		displayName = a.id
	}
	summary := a.obs.lastSummary
	if summary == "" {
		summary = a.obs.task
	}
	childSID := ""
	if a.session != nil {
		childSID = a.session.ID()
	}
	return sessionmodel.CrewMemberItem{
		ID:          a.id,
		SessionID:   childSID,
		Name:        displayName,
		Role:        a.obs.task,
		Runtime:     a.runtimeID,
		Model:       a.obs.model,
		Attribution: a.obs.attribution,
		Status:      status,
		Depth:       a.obs.depth,
		Tokens:      a.obs.totalTokens,
		DurationMs:  durMs,
		Summary:     summary,
	}
}

func (a *ManagedSubagent) transcriptSnapshot(limit int) []core.ChildTranscriptStep {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.obs.steps) == 0 {
		return nil
	}
	steps := a.obs.steps
	if limit > 0 && len(steps) > limit {
		steps = steps[len(steps)-limit:]
	}
	return slices.Clone(steps)
}

// MaxRunning returns the configured maximum number of concurrently active subagent turns.
func (c *Crew) MaxRunning() int { return c.maxRunning }

// OnChange registers a non-consuming listener notified whenever Crew membership, status, or turn output changes.
func (c *Crew) OnChange(handler func()) func() {
	if handler == nil {
		return func() {}
	}
	c.mu.Lock()
	c.nextChangeID++
	id := c.nextChangeID
	if c.changeHandlers == nil {
		c.changeHandlers = make(map[uint64]func())
	}
	c.changeHandlers[id] = handler
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		delete(c.changeHandlers, id)
		c.mu.Unlock()
	}
}

// OnUnreadReport registers a non-consuming listener notified whenever a finished report lands in c.unread.
func (c *Crew) OnUnreadReport(handler func()) func() {
	if handler == nil {
		return func() {}
	}
	c.mu.Lock()
	c.nextUnreadID++
	id := c.nextUnreadID
	if c.unreadHandlers == nil {
		c.unreadHandlers = make(map[uint64]func())
	}
	c.unreadHandlers[id] = handler
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		delete(c.unreadHandlers, id)
		c.mu.Unlock()
	}
}

func (c *Crew) notifyChange() {
	c.mu.Lock()
	if len(c.changeHandlers) == 0 {
		c.mu.Unlock()
		return
	}
	fns := make([]func(), 0, len(c.changeHandlers))
	for _, fn := range c.changeHandlers {
		fns = append(fns, fn)
	}
	c.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

func (c *Crew) notifyUnread() {
	c.mu.Lock()
	if len(c.unreadHandlers) == 0 {
		c.mu.Unlock()
		return
	}
	fns := make([]func(), 0, len(c.unreadHandlers))
	for _, fn := range c.unreadHandlers {
		fns = append(fns, fn)
	}
	c.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

// MembersSnapshot returns live CrewMemberItem views in spawn order for UI projection.
func (c *Crew) MembersSnapshot() []sessionmodel.CrewMemberItem {
	c.mu.Lock()
	agents := make([]*ManagedSubagent, 0, len(c.order))
	for _, id := range c.order {
		if a, ok := c.agents[id]; ok {
			agents = append(agents, a)
		}
	}
	c.mu.Unlock()
	out := make([]sessionmodel.CrewMemberItem, len(agents))
	for i, a := range agents {
		out[i] = a.memberSnapshot()
	}
	return out
}

// ChildTranscript returns recorded child transcript steps for a Crew subagent matched by member ID or native session ID.
func (c *Crew) ChildTranscript(idOrSessionID string, limit int) []core.ChildTranscriptStep {
	needle := strings.TrimSpace(idOrSessionID)
	if needle == "" {
		return nil
	}
	c.mu.Lock()
	var target *ManagedSubagent
	if a, ok := c.agents[needle]; ok {
		target = a
	} else {
		for _, id := range c.order {
			if a := c.agents[id]; a != nil && a.session.ID() == needle {
				target = a
				break
			}
		}
	}
	c.mu.Unlock()
	if target == nil {
		return nil
	}
	if steps := target.transcriptSnapshot(limit); len(steps) > 0 {
		return steps
	}
	if ins, ok := core.InspectSession(target.session); ok {
		return ins.ReadChildTranscript(needle, limit)
	}
	return nil
}
