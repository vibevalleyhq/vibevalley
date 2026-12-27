package dictation

import (
	"context"
	"encoding/binary"
	"errors"
	"sort"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/pkg/audio"
	"vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/voiceio"
)

// BatchTranscriber is the 1-method seam for non-streaming WAV transcription backends
// (OpenAI /audio/transcriptions, MOSS Transcribe, Groq Whisper, local whisper.cpp, etc.).
type BatchTranscriber interface {
	Name() string
	TranscribeWAV(ctx context.Context, wav []byte, lang string) (string, error)
}

// ChunkedOptions configures VAD segmentation, concurrency, and retries for ChunkedEngine.
type ChunkedOptions struct {
	Lang             string
	TickInterval     time.Duration
	MinPauseCutBytes int
	MaxChunkBytes    int
	MinFlushBytes    int
	MinQuietBytes    int
	SilencePreroll   int
	MaxDictationSize int
	VADSpeechRMS     float64
	VADPauseMs       uint64
	MaxRetries       int
	RetryBase        time.Duration
	MaxConcurrent    int
}

func (o ChunkedOptions) withDefaults() ChunkedOptions {
	if o.TickInterval <= 0 {
		o.TickInterval = defaultTick
	}
	if o.MinPauseCutBytes <= 0 {
		o.MinPauseCutBytes = pcmBytesPerMs * 1_200
	}
	if o.MaxChunkBytes <= 0 {
		o.MaxChunkBytes = pcmBytesPerMs * 4_500
	}
	if o.MinFlushBytes <= 0 {
		o.MinFlushBytes = pcmBytesPerMs * 200
	}
	if o.MinQuietBytes <= 0 {
		o.MinQuietBytes = pcmBytesPerMs * 400
	}
	if o.SilencePreroll <= 0 {
		o.SilencePreroll = pcmBytesPerMs * 160
	}
	if o.MaxDictationSize <= 0 {
		o.MaxDictationSize = int(defaultSampleRate) * 2 * 600 // 10 minutes cap
	}
	if o.VADSpeechRMS <= 0 {
		o.VADSpeechRMS = 0.15
	}
	if o.VADPauseMs == 0 {
		o.VADPauseMs = 450
	}
	if o.MaxRetries <= 0 {
		o.MaxRetries = 2
	}
	if o.RetryBase <= 0 {
		o.RetryBase = 150 * time.Millisecond
	}
	if o.MaxConcurrent <= 0 {
		o.MaxConcurrent = 2
	}
	return o
}

type chunkedEngine struct {
	transcriber BatchTranscriber
	opts        ChunkedOptions
}

// NewChunkedEngine wraps any BatchTranscriber into a quasi-streaming dictation Engine
// with VAD pause segmentation, bounded concurrent transcription, retries, and ordered assembly.
func NewChunkedEngine(t BatchTranscriber, opts ChunkedOptions) Engine {
	return &chunkedEngine{
		transcriber: t,
		opts:        opts.withDefaults(),
	}
}

func (e *chunkedEngine) Name() string       { return e.transcriber.Name() }
func (e *chunkedEngine) NeedsCapture() bool { return true }

type chunkOutcome struct {
	seq  int
	text string
	err  error
}

func (e *chunkedEngine) Run(stopCtx, abortCtx context.Context, src AudioSource, emit func(Event)) error {
	if src == nil {
		return ErrNoAudioHost
	}
	emit(Event{Kind: EventListening})

	opts := e.opts
	tickMs := max(uint64(opts.TickInterval.Milliseconds()), 1)

	tg := core.NewTaskGroup(abortCtx)
	defer tg.Shutdown(500 * time.Millisecond)

	sem := make(chan struct{}, opts.MaxConcurrent)
	results := make(chan chunkOutcome, 32)
	seg := newChunkSegmenter(opts)
	agg := newChunkAggregator()
	nextSeq := 0
	inFlight := 0
	totalPCM := 0

	spawnChunk := func(seq int, pcm []byte) {
		inFlight++
		tg.Go("dictation.chunk", func(cctx context.Context) {
			select {
			case <-cctx.Done():
				results <- chunkOutcome{seq: seq, err: context.Canceled}
				return
			case sem <- struct{}{}:
			}
			defer func() { <-sem }()
			wav := encodePCM16WAV(pcm)
			text, err := e.transcribeWithRetry(cctx, wav)
			results <- chunkOutcome{seq: seq, text: text, err: err}
		})
	}

	applyOutcome := func(res chunkOutcome) {
		inFlight--
		committed, partial := agg.Record(res.seq, res.text, res.err)
		if committed != "" {
			emit(Event{Kind: EventReplace, Text: committed})
		}
		if partial != "" {
			emit(Event{Kind: EventPartial, Text: partial})
		}
	}

	ticker := time.NewTicker(opts.TickInterval)
	defer ticker.Stop()

captureLoop:
	for {
		select {
		case <-abortCtx.Done():
			return context.Canceled
		case <-stopCtx.Done():
			break captureLoop
		case res := <-results:
			applyOutcome(res)
		case <-ticker.C:
			pcm, err := src.ReadPCM()
			if err != nil {
				return err
			}
			var rms float64
			if len(pcm) > 0 {
				rms = voiceio.PCM16RMSLevel(pcm)
				emit(Event{Kind: EventLevel, MicLevel: rms})
				totalPCM += len(pcm)
			}
			if chunk := seg.Push(pcm, rms, tickMs); len(chunk) > 0 {
				spawnChunk(nextSeq, chunk)
				nextSeq++
			}
			if totalPCM >= opts.MaxDictationSize {
				break captureLoop
			}
		}
	}

	// Drain final audio buffered in capture ring before flushing segmenter.
	if tail, err := src.ReadPCM(); err == nil && len(tail) > 0 {
		rms := voiceio.PCM16RMSLevel(tail)
		if chunk := seg.Push(tail, rms, tickMs); len(chunk) > 0 {
			spawnChunk(nextSeq, chunk)
			nextSeq++
		}
	}
	if tail := seg.Flush(); len(tail) > 0 {
		spawnChunk(nextSeq, tail)
		nextSeq++
	}

	if inFlight > 0 {
		emit(Event{Kind: EventFinishing})
	}
	for inFlight > 0 {
		select {
		case <-abortCtx.Done():
			return context.Canceled
		case res := <-results:
			applyOutcome(res)
		}
	}

	finalText, err := agg.Finish()
	if err != nil {
		return err
	}
	if strings.TrimSpace(finalText) != "" {
		emit(Event{Kind: EventReplace, Text: finalText})
	}
	return nil
}

func (e *chunkedEngine) transcribeWithRetry(ctx context.Context, wav []byte) (string, error) {
	delay := e.opts.RetryBase
	for attempt := 0; ; attempt++ {
		if ctx.Err() != nil {
			return "", context.Canceled
		}
		text, err := e.transcriber.TranscribeWAV(ctx, wav, e.opts.Lang)
		if err == nil {
			return text, nil
		}
		if ctx.Err() != nil {
			return "", context.Canceled
		}
		if !isRetryable(err) || attempt >= e.opts.MaxRetries {
			return "", err
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", context.Canceled
		case <-timer.C:
		}
		delay *= 2
	}
}

func encodePCM16WAV(pcm []byte) []byte {
	n := len(pcm) / 2
	samples := make([]int16, n)
	for i := range n {
		samples[i] = int16(binary.LittleEndian.Uint16(pcm[i*2 : i*2+2]))
	}
	return audio.EncodeWavPCM16(defaultSampleRate, 1, samples)
}

type chunkSegmenter struct {
	opts      ChunkedOptions
	buf       []byte
	hasAudio  bool
	hasSpeech bool
	silenceMs uint64
}

func newChunkSegmenter(opts ChunkedOptions) *chunkSegmenter {
	return &chunkSegmenter{opts: opts}
}

func (c *chunkSegmenter) takeChunk() []byte {
	c.hasAudio = false
	c.hasSpeech = false
	c.silenceMs = 0
	out := c.buf
	c.buf = nil
	return out
}

func (c *chunkSegmenter) Push(pcm []byte, rms float64, tickMs uint64) []byte {
	if len(pcm) == 0 {
		if c.hasSpeech {
			c.silenceMs += tickMs
			if len(c.buf) >= c.opts.MinPauseCutBytes && c.silenceMs >= c.opts.VADPauseMs {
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
	frameMs := max(uint64(len(pcm)/pcmBytesPerMs), tickMs)
	if rms >= c.opts.VADSpeechRMS {
		c.hasSpeech = true
		c.silenceMs = 0
	} else if c.hasSpeech {
		c.silenceMs += frameMs
	}
	if len(c.buf) >= c.opts.MaxChunkBytes {
		if c.hasSpeech {
			return c.takeChunk()
		}
		if len(c.buf) > c.opts.SilencePreroll {
			c.buf = append([]byte(nil), c.buf[len(c.buf)-c.opts.SilencePreroll:]...)
		}
		c.silenceMs = 0
		return nil
	}
	if c.hasSpeech && len(c.buf) >= c.opts.MinPauseCutBytes && c.silenceMs >= c.opts.VADPauseMs {
		return c.takeChunk()
	}
	return nil
}

func (c *chunkSegmenter) Flush() []byte {
	enough := (c.hasSpeech && len(c.buf) >= c.opts.MinFlushBytes) ||
		(c.hasAudio && len(c.buf) >= c.opts.MinQuietBytes)
	if enough {
		return c.takeChunk()
	}
	c.buf = nil
	c.hasAudio = false
	c.hasSpeech = false
	c.silenceMs = 0
	return nil
}

type chunkAggregator struct {
	nextSeq   int
	completed map[int]*string
	committed string
	lastErr   error
}

func newChunkAggregator() *chunkAggregator {
	return &chunkAggregator{completed: make(map[int]*string)}
}

func (a *chunkAggregator) Record(seq int, text string, err error) (string, string) {
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			a.lastErr = err
		}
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

func (a *chunkAggregator) Finish() (string, error) {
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
