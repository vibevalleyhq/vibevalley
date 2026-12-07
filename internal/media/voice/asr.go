package voice

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"vibevalley.dev/vibevalley/internal/media"
	"vibevalley.dev/vibevalley/internal/media/moss"
	"vibevalley.dev/vibevalley/kit/core"
)

const (
	asrPCMSampleRate       uint32  = 16_000
	asrPCMBytesPerMs               = 32
	asrMinPauseCutBytes            = asrPCMBytesPerMs * 1_200
	asrMaxChunkBytes               = asrPCMBytesPerMs * 4_500
	asrMinFlushBytes               = asrPCMBytesPerMs * 200
	asrMinQuietFlushBytes          = asrPCMBytesPerMs * 400
	asrSilencePrerollBytes         = asrPCMBytesPerMs * 160
	asrMaxDictationBytes           = int(asrPCMSampleRate) * 2 * 600
	asrVADSpeechRMS        float64 = 0.15
	asrVADPauseMs          uint64  = 450
	asrMaxChunkRetries             = 2
	asrChunkRetryBaseMs    uint64  = 150
	asrMaxConcurrentChunks         = 2
)

// ASRPhase represents the dictation runtime phase.
type ASRPhase string

const (
	ASRPhaseIdle       ASRPhase = "idle"
	ASRPhaseConnecting ASRPhase = "connecting"
	ASRPhaseListening  ASRPhase = "listening"
	ASRPhaseFinishing  ASRPhase = "finishing"
	ASRPhasePolishing  ASRPhase = "polishing"
)

// ASRState is the observable dictation state.
type ASRState struct {
	Phase    ASRPhase `json:"phase"`
	Text     string   `json:"text"`
	Partial  string   `json:"partial"`
	RawText  *string  `json:"rawText,omitempty"`
	MicLevel float64  `json:"micLevel"`
	Problem  *string  `json:"problem,omitempty"`
}

func defaultASRState() ASRState { return ASRState{Phase: ASRPhaseIdle} }

func cloneASRState(s ASRState) ASRState {
	if s.RawText != nil {
		v := *s.RawText
		s.RawText = &v
	}
	if s.Problem != nil {
		v := *s.Problem
		s.Problem = &v
	}
	return s
}

var (
	asrSlotOnce sync.Once
	asrSlotInst *OwnerSlot[ASRState]
)

func asrSlot() *OwnerSlot[ASRState] {
	asrSlotOnce.Do(func() {
		asrSlotInst = NewOwnerSlot(defaultASRState, cloneASRState)
	})
	return asrSlotInst
}

// ASRStateOf returns the current dictation state for owner.
func ASRStateOf(owner string) ASRState {
	return asrSlot().State(owner)
}

// StartASR begins composer dictation, preferring dedicated transcription (chunked)
// and falling back to MOSS Live streaming when no transcription model is bound.
func StartASR(port LiveVoicePort, owner string) (ASRState, error) {
	if owner == "" || len(owner) > 128 {
		return ASRState{}, &VoiceSessionError{Kind: ErrKindInvalidOwner, Message: "dictation requires an owner ID"}
	}
	return asrSlot().TryStart(
		"voice.asr.run",
		owner,
		"speech dictation is already active",
		func(s *ASRState) bool { return s.Phase == ASRPhaseIdle },
		func() ASRState { return ASRState{Phase: ASRPhaseConnecting} },
		func(pair CancelPair) error {
			return runASR(port, pair.StopCtx, pair.AbortCtx)
		},
		func(s *ASRState, err error) {
			if s.Partial != "" {
				s.Text = AppendSegment(s.Text, s.Partial)
				s.Partial = ""
			}
			s.Phase = ASRPhaseIdle
			s.MicLevel = 0
			if err != nil {
				msg := err.Error()
				s.Problem = &msg
			} else {
				s.Problem = nil
			}
		},
	)
}

// StopASR requests graceful finish on first call for owner, or immediate abort on second/forced stop.
func StopASR(owner *string) ASRState {
	if owner == nil {
		return asrSlot().StopStaged("", false,
			func(s *ASRState) bool { return s.Phase == ASRPhaseIdle },
			func(s *ASRState) { s.Phase = ASRPhaseFinishing; s.MicLevel = 0 },
			func(s *ASRState) { s.Phase = ASRPhaseFinishing },
		)
	}
	return asrSlot().StopStaged(*owner, true,
		func(s *ASRState) bool { return s.Phase == ASRPhaseIdle },
		func(s *ASRState) { s.Phase = ASRPhaseFinishing; s.MicLevel = 0 },
		func(s *ASRState) { s.Phase = ASRPhaseFinishing },
	)
}

// PreemptASRForCall aborts any active dictation session and waits for capture lease release.
func PreemptASRForCall(ctx context.Context) {
	if asrSlot().IsIdle(func(s *ASRState) bool { return s.Phase == ASRPhaseIdle }) {
		return
	}
	StopASR(nil)
	asrSlot().WaitIdle(ctx, time.Second,
		func(s *ASRState) bool { return s.Phase == ASRPhaseIdle },
		func() bool { return !captureReserved() },
	)
}

// AppendSegment joins transcript pieces with ASCII-word spacing (no extra space for CJK).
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

func updateASRMicLevel(rawLevel float64) {
	asrSlot().WithState(func(s *ASRState) {
		if s.Phase != ASRPhaseListening && s.Phase != ASRPhaseConnecting {
			s.MicLevel = 0
			return
		}
		s.MicLevel = SmoothMicLevel(s.MicLevel, rawLevel)
	})
}

// ChunkSegmenter segments continuous 16 kHz mono PCM16 capture on VAD pauses and max-window caps.
type ChunkSegmenter struct {
	buf       []byte
	hasAudio  bool
	hasSpeech bool
	silenceMs uint64
}

func (c *ChunkSegmenter) takeChunk() []byte {
	c.hasAudio = false
	c.hasSpeech = false
	c.silenceMs = 0
	out := c.buf
	c.buf = nil
	return out
}

// Push appends captured PCM bytes and returns a completed chunk when a VAD pause or max window triggers.
func (c *ChunkSegmenter) Push(pcm []byte, rms float64, tickMs uint64) []byte {
	if len(pcm) == 0 {
		if c.hasSpeech {
			c.silenceMs += tickMs
			if len(c.buf) >= asrMinPauseCutBytes && c.silenceMs >= asrVADPauseMs {
				return c.takeChunk()
			}
		}
		return nil
	}
	c.buf = append(c.buf, pcm...)
	if rms > 0 {
		c.hasAudio = true
	} else {
		for _, b := range pcm {
			if b != 0 {
				c.hasAudio = true
				break
			}
		}
	}
	frameMs := uint64(len(pcm) / asrPCMBytesPerMs)
	if frameMs < tickMs {
		frameMs = tickMs
	}
	if rms >= asrVADSpeechRMS {
		c.hasSpeech = true
		c.silenceMs = 0
	} else if c.hasSpeech {
		c.silenceMs += frameMs
	}
	if len(c.buf) >= asrMaxChunkBytes {
		if c.hasSpeech {
			return c.takeChunk()
		}
		if len(c.buf) > asrSilencePrerollBytes {
			c.buf = append([]byte(nil), c.buf[len(c.buf)-asrSilencePrerollBytes:]...)
		}
		c.silenceMs = 0
		return nil
	}
	if c.hasSpeech && len(c.buf) >= asrMinPauseCutBytes && c.silenceMs >= asrVADPauseMs {
		return c.takeChunk()
	}
	return nil
}

// Flush emits any remaining voiced or quiet-enough audio at capture stop.
func (c *ChunkSegmenter) Flush() []byte {
	enough := (c.hasSpeech && len(c.buf) >= asrMinFlushBytes) || (c.hasAudio && len(c.buf) >= asrMinQuietFlushBytes)
	if enough {
		return c.takeChunk()
	}
	c.buf = nil
	c.hasAudio = false
	c.hasSpeech = false
	c.silenceMs = 0
	return nil
}

// ChunkAggregator joins asynchronously transcribed chunks strictly in capture order
// while surfacing ahead completions as Partial.
type ChunkAggregator struct {
	nextSeq   int
	completed map[int]*string
	committed string
	lastErr   error
}

// NewChunkAggregator constructs an empty ChunkAggregator.
func NewChunkAggregator() *ChunkAggregator {
	return &ChunkAggregator{completed: make(map[int]*string)}
}

// Record records the outcome of chunk seq and returns (committed, partial).
func (a *ChunkAggregator) Record(seq int, text string, err error) (string, string) {
	if err != nil {
		a.lastErr = err
		a.completed[seq] = nil
	} else {
		clean := strings.TrimSpace(text)
		if clean == "" {
			a.completed[seq] = nil
		} else {
			a.completed[seq] = &clean
		}
	}
	for {
		entry, ok := a.completed[a.nextSeq]
		if !ok {
			break
		}
		delete(a.completed, a.nextSeq)
		a.nextSeq++
		if entry != nil {
			a.committed = AppendSegment(a.committed, *entry)
		}
	}
	keys := make([]int, 0, len(a.completed))
	for k := range a.completed {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	var ahead string
	for _, k := range keys {
		if entry := a.completed[k]; entry != nil {
			ahead = AppendSegment(ahead, *entry)
		}
	}
	return a.committed, ahead
}

// Finish drains any remaining out-of-order entries and returns the committed transcript or lastErr.
func (a *ChunkAggregator) Finish() (string, error) {
	keys := make([]int, 0, len(a.completed))
	for k := range a.completed {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	for _, k := range keys {
		if entry := a.completed[k]; entry != nil {
			a.committed = AppendSegment(a.committed, *entry)
		}
	}
	a.completed = make(map[int]*string)
	if strings.TrimSpace(a.committed) == "" && a.lastErr != nil {
		return "", a.lastErr
	}
	return a.committed, nil
}

type captureAudio interface {
	Start() error
	Microphone() ([]byte, error)
	Stop()
}

type nativeCaptureAudio struct {
	host  VoiceAudioHost
	lease AudioLease
}

func (n *nativeCaptureAudio) Start() error                 { return n.host.CaptureStart() }
func (n *nativeCaptureAudio) Microphone() ([]byte, error)  { return n.host.CaptureRead() }
func (n *nativeCaptureAudio) Stop() {
	n.host.CaptureStop()
	if n.lease != nil {
		n.lease.Release()
		n.lease = nil
	}
}

type asrBackend interface {
	TranscribeWAV(ctx context.Context, wav []byte) (string, error)
	PolishTranscript(ctx context.Context, raw string) (string, error)
}

type chunkHooks interface {
	OnPhase(phase ASRPhase)
	OnMicLevel(level float64)
	OnTranscript(committed, partial string)
	OnPolished(raw, polished string)
}

type sharedASRHooks struct{}

func (sharedASRHooks) OnPhase(phase ASRPhase) {
	asrSlot().WithState(func(s *ASRState) {
		if phase == ASRPhaseListening && s.Phase != ASRPhaseConnecting {
			return
		}
		s.Phase = phase
		if phase != ASRPhaseListening {
			s.MicLevel = 0
		}
	})
}

func (sharedASRHooks) OnMicLevel(level float64) { updateASRMicLevel(level) }

func (sharedASRHooks) OnTranscript(committed, partial string) {
	asrSlot().WithState(func(s *ASRState) {
		s.Text = committed
		s.Partial = partial
	})
}

func (sharedASRHooks) OnPolished(raw, polished string) {
	asrSlot().WithState(func(s *ASRState) {
		r := raw
		s.RawText = &r
		s.Text = polished
		s.Partial = ""
	})
}

func isRetryableASRError(err error) bool {
	var apiErr *media.ApiError
	if errors.As(err, &apiErr) {
		return apiErr.Code != media.BizCodeMediaRefused && apiErr.Code != media.BizCodeProviderRefused
	}
	return true
}

func transcribeChunkWithRetry(ctx context.Context, backend asrBackend, wav []byte, retryBaseMs uint64) (string, error) {
	delay := time.Duration(retryBaseMs) * time.Millisecond
	for attempt := 0; ; attempt++ {
		if ctx.Err() != nil {
			return "", &VoiceSessionError{Kind: ErrKindAborted}
		}
		text, err := backend.TranscribeWAV(ctx, wav)
		if err == nil {
			return text, nil
		}
		if ctx.Err() != nil {
			return "", &VoiceSessionError{Kind: ErrKindAborted}
		}
		if !isRetryableASRError(err) || attempt >= asrMaxChunkRetries {
			return "", &VoiceSessionError{Kind: ErrKindHost, Cause: err}
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", &VoiceSessionError{Kind: ErrKindAborted}
		case <-timer.C:
		}
		delay *= 2
	}
}

func polishWithFallback(ctx context.Context, backend asrBackend, raw string) (string, string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || ctx.Err() != nil {
		return "", "", false
	}
	polished, err := backend.PolishTranscript(ctx, trimmed)
	if ctx.Err() != nil {
		return "", "", false
	}
	if err != nil || strings.TrimSpace(polished) == "" {
		return trimmed, trimmed, true
	}
	return trimmed, strings.TrimSpace(polished), true
}

type chunkRunOptions struct {
	tickInterval time.Duration
	retryBaseMs  uint64
}

type chunkOutcome struct {
	seq  int
	text string
	err  error
}

func runChunkedASR(
	stopCtx, abortCtx context.Context,
	audio captureAudio,
	backend asrBackend,
	opts chunkRunOptions,
	hooks chunkHooks,
) error {
	defer audio.Stop()
	if err := audio.Start(); err != nil {
		return &VoiceSessionError{Kind: ErrKindAudio, Cause: err}
	}
	hooks.OnPhase(ASRPhaseListening)

	if opts.tickInterval <= 0 {
		opts.tickInterval = 20 * time.Millisecond
	}
	tickMs := uint64(opts.tickInterval.Milliseconds())
	if tickMs == 0 {
		tickMs = 1
	}

	tg := core.NewTaskGroup(abortCtx)
	defer tg.Shutdown(500 * time.Millisecond)

	sem := make(chan struct{}, asrMaxConcurrentChunks)
	results := make(chan chunkOutcome, 32)
	var (
		segmenter ChunkSegmenter
		agg       = NewChunkAggregator()
		nextSeq   = 0
		inFlight  = 0
		totalPCM  = 0
	)

	spawnChunk := func(seq int, pcm []byte) {
		inFlight++
		tg.Go("voice.asr.chunk", func(cctx context.Context) {
			select {
			case <-cctx.Done():
				results <- chunkOutcome{seq: seq, err: &VoiceSessionError{Kind: ErrKindAborted}}
				return
			case sem <- struct{}{}:
			}
			defer func() { <-sem }()
			wav := moss.PCM16ToWAV(pcm, asrPCMSampleRate, 1)
			text, err := transcribeChunkWithRetry(cctx, backend, wav, opts.retryBaseMs)
			results <- chunkOutcome{seq: seq, text: text, err: err}
		})
	}

	ticker := time.NewTicker(opts.tickInterval)
	defer ticker.Stop()

captureLoop:
	for {
		select {
		case <-abortCtx.Done():
			return nil
		case <-stopCtx.Done():
			break captureLoop
		case res := <-results:
			inFlight--
			if res.err != nil {
				slog.Warn("MOSS ASR chunk transcription failed", "seq", res.seq, "error", res.err)
			}
			committed, partial := agg.Record(res.seq, res.text, res.err)
			hooks.OnTranscript(committed, partial)
		case <-ticker.C:
			pcm, err := audio.Microphone()
			if err != nil {
				return &VoiceSessionError{Kind: ErrKindAudio, Cause: err}
			}
			var rms float64
			if len(pcm) > 0 {
				rms = PCM16RMSLevel(pcm)
				hooks.OnMicLevel(rms)
				totalPCM += len(pcm)
			}
			if chunk := segmenter.Push(pcm, rms, tickMs); len(chunk) > 0 {
				spawnChunk(nextSeq, chunk)
				nextSeq++
			}
			if totalPCM >= asrMaxDictationBytes {
				break captureLoop
			}
		}
	}

	if tail, err := audio.Microphone(); err == nil && len(tail) > 0 {
		rms := PCM16RMSLevel(tail)
		if chunk := segmenter.Push(tail, rms, tickMs); len(chunk) > 0 {
			spawnChunk(nextSeq, chunk)
			nextSeq++
		}
	}
	audio.Stop()
	hooks.OnMicLevel(0)

	if tail := segmenter.Flush(); len(tail) > 0 {
		spawnChunk(nextSeq, tail)
		nextSeq++
	}

	if inFlight > 0 {
		hooks.OnPhase(ASRPhaseFinishing)
	}
	for inFlight > 0 {
		select {
		case <-abortCtx.Done():
			return nil
		case res := <-results:
			inFlight--
			if res.err != nil {
				slog.Warn("MOSS ASR chunk transcription failed", "seq", res.seq, "error", res.err)
			}
			committed, partial := agg.Record(res.seq, res.text, res.err)
			hooks.OnTranscript(committed, partial)
		}
	}

	raw, err := agg.Finish()
	if err != nil {
		return err
	}
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	hooks.OnPhase(ASRPhasePolishing)
	if rawText, polished, ok := polishWithFallback(abortCtx, backend, raw); ok {
		hooks.OnPolished(rawText, polished)
	}
	return nil
}

type asrStreamHandler struct {
	audio        captureAudio
	onReady      func()
	onMicLevel   func(float64)
	onPartial    func(string)
	onFinal      func(string)
}

func (h *asrStreamHandler) Label() string { return "MOSS ASR" }
func (h *asrStreamHandler) StopAudio()    { h.audio.Stop() }

func (h *asrStreamHandler) OnReady(_ string, _ *uint32) error {
	if err := h.audio.Start(); err != nil {
		return wireFailed(err.Error())
	}
	return nil
}

func (h *asrStreamHandler) AfterReady() {
	if h.onReady != nil {
		h.onReady()
	}
}

func (h *asrStreamHandler) OnEffect(effect moss.Effect) error {
	if effect.Kind == moss.EffectInputTranscript {
		if !effect.IsFinal {
			if effect.Text != "" && len(effect.Text) <= 16_000 && h.onPartial != nil {
				h.onPartial(effect.Text)
			}
		} else {
			if len(effect.Text) > 16_000 {
				return wireFailed("MOSS transcript is too large")
			}
			if h.onFinal != nil {
				h.onFinal(effect.Text)
			}
		}
	}
	return nil
}

func (h *asrStreamHandler) OnTick(_ *moss.Session) (MossTick, error) {
	pcm, err := h.audio.Microphone()
	if err != nil {
		return MossTick{}, wireFailed(err.Error())
	}
	if len(pcm) > 0 && h.onMicLevel != nil {
		h.onMicLevel(PCM16RMSLevel(pcm))
	}
	return MossTick{MicBytes: pcm}, nil
}

func (h *asrStreamHandler) BeforeText(_ *moss.Session) []moss.LiveFrame                      { return nil }
func (h *asrStreamHandler) OnAudio(_ *moss.Session, _ []byte) ([]moss.LiveFrame, error)       { return nil, nil }
func (h *asrStreamHandler) OnOutbound(_ *moss.Session, _ LiveVoiceOutbound) *moss.LiveFrame   { return nil }

func runASR(port LiveVoicePort, stopCtx, abortCtx context.Context) error {
	if stopCtx.Err() != nil || abortCtx.Err() != nil {
		return nil
	}
	host, err := InstalledAudioHost()
	if err != nil {
		return &VoiceSessionError{Kind: ErrKindAudio, Cause: err}
	}
	lease, err := host.ReserveCapture()
	if err != nil {
		return &VoiceSessionError{Kind: ErrKindAudio, Cause: err}
	}
	capAudio := &nativeCaptureAudio{host: host, lease: lease}
	if stopCtx.Err() != nil || abortCtx.Err() != nil {
		capAudio.Stop()
		return nil
	}

	if port.CanTranscribe() {
		slog.Info("MOSS ASR dictation routed to chunked /audio/transcriptions")
		return runChunkedASR(stopCtx, abortCtx, capAudio, port, chunkRunOptions{
			tickInterval: 20 * time.Millisecond,
			retryBaseMs:  asrChunkRetryBaseMs,
		}, sharedASRHooks{})
	}

	line, err := port.ASRLine()
	if err != nil {
		capAudio.Stop()
		return &VoiceSessionError{Kind: ErrKindHost, Cause: err}
	}
	slog.Info("MOSS ASR dictation routed to MOSS Live realtime stream")
	setup := line.Setup()
	sink, source, err := connectMoss(stopCtx, setup.URL(), line.BearerToken(), "MOSS ASR stream")
	if err != nil {
		capAudio.Stop()
		if isWireCancelled(err) {
			return nil
		}
		return &VoiceSessionError{Kind: ErrKindWire, Message: err.Error(), Cause: err}
	}

	handler := &asrStreamHandler{
		audio: capAudio,
		onReady: func() {
			asrSlot().WithState(func(s *ASRState) {
				if s.Phase == ASRPhaseConnecting {
					s.Phase = ASRPhaseListening
				}
			})
		},
		onMicLevel: updateASRMicLevel,
		onPartial: func(snap string) {
			asrSlot().WithState(func(s *ASRState) { s.Partial = snap })
		},
		onFinal: func(done string) {
			asrSlot().WithState(func(s *ASRState) {
				s.Text = AppendSegment(s.Text, done)
				s.Partial = ""
			})
		},
	}
	_, runErr := RunMossSession(stopCtx, sink, source, setup, nil, handler)
	capAudio.Stop()
	if runErr != nil && !isWireCancelled(runErr) {
		return &VoiceSessionError{Kind: ErrKindWire, Message: runErr.Error(), Cause: runErr}
	}

	var raw string
	asrSlot().WithState(func(s *ASRState) {
		if s.Partial != "" {
			s.Text = AppendSegment(s.Text, s.Partial)
			s.Partial = ""
		}
		raw = s.Text
	})
	if strings.TrimSpace(raw) != "" && abortCtx.Err() == nil {
		asrSlot().WithState(func(s *ASRState) { s.Phase = ASRPhasePolishing })
		if rawText, polished, ok := polishWithFallback(abortCtx, port, raw); ok {
			asrSlot().WithState(func(s *ASRState) {
				r := rawText
				s.RawText = &r
				s.Text = polished
			})
		}
	}
	return nil
}
