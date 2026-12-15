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
