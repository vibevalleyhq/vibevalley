package dictation

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"time"
	"unicode"

	"vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/voiceio"
)

// Phase represents the dictation lifecycle state machine.
type Phase string

const (
	PhaseIdle       Phase = "idle"
	PhaseConnecting Phase = "connecting"
	PhaseListening  Phase = "listening"
	PhaseFinishing  Phase = "finishing"
)

// EventKind enumerates the semantic events emitted by any dictation Engine.
type EventKind uint8

const (
	EventListening EventKind = iota // engine ready and capturing speech
	EventLevel                      // calibrated mic RMS level in [0, 1]
	EventPartial                    // volatile interim transcript replacing previous partial
	EventSegment                    // committed transcript segment appended with CJK/ASCII spacing
	EventReplace                    // full transcript replacement (e.g. engine-level revision)
	EventFinishing                  // capture stopped, draining tail audio
)

// Event is a single semantic update emitted by an Engine during Run.
type Event struct {
	Kind     EventKind
	Text     string
	MicLevel float64
}

// Snapshot is an immutable point-in-time view of the active dictation state.
type Snapshot struct {
	Phase    Phase   `json:"phase"`
	Owner    string  `json:"owner,omitempty"`
	Engine   string  `json:"engine,omitempty"`
	Text     string  `json:"text,omitempty"`
	Partial  string  `json:"partial,omitempty"`
	MicLevel float64 `json:"micLevel,omitempty"`
	Problem  string  `json:"problem,omitempty"`
}

// Active reports whether a dictation session is currently running.
func (s Snapshot) Active() bool {
	return s.Phase != "" && s.Phase != PhaseIdle
}

// DisplayText joins committed Text and volatile Partial with CJK/ASCII-aware spacing.
func (s Snapshot) DisplayText() string {
	return AppendSegment(s.Text, s.Partial)
}

// AudioSource delivers 16 kHz mono signed 16-bit little-endian PCM capture chunks.
// Read returns (nil, nil) when no complete capture frame is ready yet.
type AudioSource interface {
	ReadPCM() ([]byte, error)
}

// Engine is the single C4 seam for all dictation backends (streaming WebSocket ASR,
// VAD-chunked batch HTTP transcription, local offline models, or OS-native recognizers).
//
// Run blocks until stopCtx is canceled (graceful finish: flush tail and emit remaining
// segments), abortCtx is canceled (immediate abort), or a fatal error occurs.
type Engine interface {
	Name() string
	// NeedsCapture reports whether Controller should open and read from AudioHost.
	// Engines managing OS capture themselves (e.g. SFSpeechRecognizer) return false;
	// Controller still acquires the exclusive capture lease so dictation never races
	// with a full-duplex voice call.
	NeedsCapture() bool
	Run(stopCtx, abortCtx context.Context, src AudioSource, emit func(Event)) error
}

// AudioHost abstracts the process-wide microphone capture & lease manager (backed by *voiceio.Engine).
type AudioHost interface {
	ReserveCapture() (func(), error)
	CaptureStart() error
	CaptureRead() ([]byte, error)
	CaptureStop()
	CaptureReserved() bool
}

// VoiceIOHost adapts a *voiceio.Engine to AudioHost.
func VoiceIOHost(eng *voiceio.Engine) AudioHost {
	if eng == nil {
		eng = voiceio.NewEngine(nil)
	}
	return voiceIOHostAdapter{eng: eng}
}

type voiceIOHostAdapter struct {
	eng *voiceio.Engine
}

func (a voiceIOHostAdapter) ReserveCapture() (func(), error) {
	lease, err := a.eng.ReserveCapture()
	if err != nil {
		return nil, err
	}
	return lease.Release, nil
}

func (a voiceIOHostAdapter) CaptureStart() error          { return a.eng.CaptureStart() }
func (a voiceIOHostAdapter) CaptureRead() ([]byte, error) { return a.eng.CaptureRead() }
func (a voiceIOHostAdapter) CaptureStop()                 { a.eng.CaptureStop() }
func (a voiceIOHostAdapter) CaptureReserved() bool        { return a.eng.CaptureReserved() }

// Sentinel errors returned by Controller.
var (
	ErrAlreadyActive = errors.New("dictation is already active")
	ErrInvalidOwner  = errors.New("dictation requires a non-empty owner ID")
	ErrNoEngine      = errors.New("dictation engine is required")
	ErrNoAudioHost   = errors.New("audio capture host is unavailable")
)

type captureSourceFunc func() ([]byte, error)

func (f captureSourceFunc) ReadPCM() ([]byte, error) { return f() }

// Controller coordinates single-owner dictation lifecycle, audio lease reservation,
// two-stage stop/abort, and subscriber notifications.
type Controller struct {
	mu          sync.Mutex
	host        AudioHost
	snap        Snapshot
	stopCancel  context.CancelFunc
	abortCancel context.CancelFunc
	stopCalled  bool
	doneCh      chan struct{}
	nextSubID   uint64
	subs        map[uint64]func(Snapshot)
}

// NewController constructs an idle dictation Controller using host for microphone leases.
func NewController(host AudioHost) *Controller {
	return &Controller{
		host: host,
		snap: Snapshot{Phase: PhaseIdle},
		subs: make(map[uint64]func(Snapshot)),
	}
}

// SetAudioHost swaps the AudioHost (useful when wiring a shared voiceio.Engine after startup).
func (c *Controller) SetAudioHost(host AudioHost) {
	c.mu.Lock()
	c.host = host
	c.mu.Unlock()
}

// Snapshot returns a thread-safe value copy of the current dictation state.
func (c *Controller) Snapshot() Snapshot {
	if c == nil {
		return Snapshot{Phase: PhaseIdle}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snap
}

// Subscribe registers fn to receive Snapshot updates. Returns an unsubscribe closure.
func (c *Controller) Subscribe(fn func(Snapshot)) func() {
	if c == nil || fn == nil {
		return func() {}
	}
	c.mu.Lock()
	c.nextSubID++
	id := c.nextSubID
	c.subs[id] = fn
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		delete(c.subs, id)
		c.mu.Unlock()
	}
}

func (c *Controller) notify(snap Snapshot) {
	c.mu.Lock()
	fns := make([]func(Snapshot), 0, len(c.subs))
	for _, fn := range c.subs {
		fns = append(fns, fn)
	}
	c.mu.Unlock()
	for _, fn := range fns {
		fn(snap)
	}
}

// Start begins a dictation session owned by owner using engine.
// Any exclusive microphone lease is acquired synchronously before returning.
func (c *Controller) Start(owner string, engine Engine) (Snapshot, error) {
	owner = strings.TrimSpace(owner)
	if owner == "" || len(owner) > 128 {
		return Snapshot{Phase: PhaseIdle}, ErrInvalidOwner
	}
	if engine == nil {
		return Snapshot{Phase: PhaseIdle}, ErrNoEngine
	}

	c.mu.Lock()
	if c.snap.Active() {
		cur := c.snap
		c.mu.Unlock()
		return cur, ErrAlreadyActive
	}
	host := c.host
	if host == nil {
		c.mu.Unlock()
		return Snapshot{Phase: PhaseIdle}, ErrNoAudioHost
	}
	releaseLease, err := host.ReserveCapture()
	if err != nil {
		c.mu.Unlock()
		return Snapshot{Phase: PhaseIdle}, err
	}

	abortCtx, abortCancel := context.WithCancel(context.Background())
	stopCtx, stopCancel := context.WithCancel(abortCtx)
	doneCh := make(chan struct{})
	c.stopCancel = stopCancel
	c.abortCancel = abortCancel
	c.stopCalled = false
	c.doneCh = doneCh
	c.snap = Snapshot{
		Phase:  PhaseConnecting,
		Owner:  owner,
		Engine: engine.Name(),
	}
	initial := c.snap
	c.mu.Unlock()

	c.notify(initial)

	tg := core.NewTaskGroup(abortCtx)
	tg.Go("dictation.session", func(_ context.Context) {
		c.runSession(host, releaseLease, engine, stopCtx, abortCtx, stopCancel, abortCancel, doneCh)
	})
	return initial, nil
}

func (c *Controller) runSession(
	host AudioHost,
	releaseLease func(),
	engine Engine,
	stopCtx, abortCtx context.Context,
	stopCancel, abortCancel context.CancelFunc,
	doneCh chan struct{},
) {
	defer func() {
		if engine.NeedsCapture() {
			host.CaptureStop()
		}
		if releaseLease != nil {
			releaseLease()
		}
		stopCancel()
		abortCancel()
		close(doneCh)
	}()

	var src AudioSource
	if engine.NeedsCapture() {
		if err := host.CaptureStart(); err != nil {
			c.finish(err)
			return
		}
		src = captureSourceFunc(host.CaptureRead)
	}

	emit := func(ev Event) {
		c.applyEvent(ev)
	}
	err := engine.Run(stopCtx, abortCtx, src, emit)
	c.finish(err)
}

func (c *Controller) applyEvent(ev Event) {
	c.mu.Lock()
	if !c.snap.Active() {
		c.mu.Unlock()
		return
	}
	switch ev.Kind {
	case EventListening:
		if c.snap.Phase == PhaseConnecting {
			c.snap.Phase = PhaseListening
		}
	case EventLevel:
		if c.snap.Phase == PhaseListening || c.snap.Phase == PhaseConnecting {
			c.snap.MicLevel = SmoothMicLevel(c.snap.MicLevel, ev.MicLevel)
		}
	case EventPartial:
		c.snap.Partial = strings.TrimSpace(ev.Text)
	case EventSegment:
		c.snap.Text = AppendSegment(c.snap.Text, ev.Text)
		c.snap.Partial = ""
	case EventReplace:
		c.snap.Text = strings.TrimSpace(ev.Text)
		c.snap.Partial = ""
	case EventFinishing:
		c.snap.Phase = PhaseFinishing
		c.snap.MicLevel = 0
	}
	snap := c.snap
	c.mu.Unlock()
	c.notify(snap)
}

func (c *Controller) finish(runErr error) {
	c.mu.Lock()
	if c.snap.Partial != "" {
		c.snap.Text = AppendSegment(c.snap.Text, c.snap.Partial)
		c.snap.Partial = ""
	}
	c.snap.Phase = PhaseIdle
	c.snap.MicLevel = 0
	if runErr != nil && !errors.Is(runErr, context.Canceled) {
		c.snap.Problem = runErr.Error()
	} else {
		c.snap.Problem = ""
	}
	c.stopCancel = nil
	c.abortCancel = nil
	c.stopCalled = false
	snap := c.snap
	c.mu.Unlock()
	c.notify(snap)
}

// Stop implements two-stage stop for owner:
//   - First call requests graceful finish (cancels stopCtx so the engine flushes tail audio).
//   - Second call while already Finishing immediately aborts (cancels abortCtx).
//
// If owner is non-empty and does not match the active owner, Stop is a no-op.
func (c *Controller) Stop(owner string) Snapshot {
	c.mu.Lock()
	if !c.snap.Active() {
		snap := c.snap
		c.mu.Unlock()
		return snap
	}
	if owner != "" && c.snap.Owner != owner {
		snap := c.snap
		c.mu.Unlock()
		return snap
	}
	var cancelFn context.CancelFunc
	if !c.stopCalled {
		c.stopCalled = true
		c.snap.Phase = PhaseFinishing
		c.snap.MicLevel = 0
		cancelFn = c.stopCancel
	} else {
		cancelFn = c.abortCancel
	}
	snap := c.snap
	c.mu.Unlock()

	if cancelFn != nil {
		cancelFn()
	}
	c.notify(snap)
	return snap
}

// Abort immediately cancels any active dictation session regardless of owner.
func (c *Controller) Abort() Snapshot {
	c.mu.Lock()
	if !c.snap.Active() {
		snap := c.snap
		c.mu.Unlock()
		return snap
	}
	c.stopCalled = true
	c.snap.Phase = PhaseFinishing
	c.snap.MicLevel = 0
	cancelFn := c.abortCancel
	snap := c.snap
	c.mu.Unlock()

	if cancelFn != nil {
		cancelFn()
	}
	c.notify(snap)
	return snap
}

// WaitIdle blocks until the active dictation goroutine finishes and releases its capture lease,
// or until ctx expires. Returns true if idle was reached.
func (c *Controller) WaitIdle(ctx context.Context) bool {
	if c == nil {
		return true
	}
	c.mu.Lock()
	done := c.doneCh
	active := c.snap.Active()
	c.mu.Unlock()
	if !active && done == nil {
		return true
	}
	if done == nil {
		return true
	}
	select {
	case <-done:
		return true
	case <-ctx.Done():
		return false
	}
}

// AppendSegment joins transcript segments using ASCII word spacing and no extra space for CJK.
func AppendSegment(target, segment string) string {
	piece := strings.TrimSpace(segment)
	if piece == "" {
		return target
	}
	if target == "" {
		return piece
	}
	var lastRune rune
	for _, r := range target {
		lastRune = r
	}
	var firstRune rune
	for _, r := range piece {
		firstRune = r
		break
	}
	isASCIIAlnum := func(r rune) bool {
		return r <= unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r))
	}
	if isASCIIAlnum(lastRune) && isASCIIAlnum(firstRune) {
		return target + " " + piece
	}
	return target + piece
}

// SmoothMicLevel applies fast-attack / moderate-decay smoothing for UI level meters.
func SmoothMicLevel(prev, rawLevel float64) float64 {
	clamped := rawLevel
	if math.IsNaN(clamped) || math.IsInf(clamped, 0) || clamped < 0 {
		clamped = 0
	} else if clamped > 1 {
		clamped = 1
	}
	if clamped <= 0 {
		decayed := prev * 0.6
		if decayed < 0.015 {
			return 0
		}
		return decayed
	}
	alpha := 0.4
	if clamped > prev {
		alpha = 0.75
	}
	next := clamped
	if prev > 0.001 {
		next = prev*(1.0-alpha) + clamped*alpha
	}
	if next < 0.01 {
		return 0
	}
	if next > 1 {
		return 1
	}
	return next
}

// NonRetryableError wraps a permanent error (e.g. 401/403/invalid input) so ChunkedEngine
// fails fast instead of retrying.
type NonRetryableError struct{ Err error }

func (e NonRetryableError) Error() string {
	if e.Err == nil {
		return "non-retryable error"
	}
	return e.Err.Error()
}

func (e NonRetryableError) Unwrap() error { return e.Err }

func isRetryable(err error) bool {
	var nr NonRetryableError
	return !errors.As(err, &nr)
}

const (
	defaultSampleRate uint32 = 16_000
	pcmBytesPerMs            = 32
	defaultTick              = 20 * time.Millisecond
)
