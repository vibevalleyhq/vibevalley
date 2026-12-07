package voice

import (
	"context"
	"encoding/base64"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/media"
)

// SpeechAudioPhase represents the playback phase of streamed TTS audio.
type SpeechAudioPhase string

const (
	SpeechAudioPhaseIdle     SpeechAudioPhase = "idle"
	SpeechAudioPhasePlaying  SpeechAudioPhase = "playing"
	SpeechAudioPhaseDraining SpeechAudioPhase = "draining"
	SpeechAudioPhaseStopping SpeechAudioPhase = "stopping"
)

// SpeechAudioState is the observable state of a streamed speech playback session.
type SpeechAudioState struct {
	Phase   SpeechAudioPhase `json:"phase"`
	Problem *string          `json:"problem,omitempty"`
}

func defaultSpeechState() SpeechAudioState {
	return SpeechAudioState{Phase: SpeechAudioPhaseIdle}
}

func cloneSpeechState(s SpeechAudioState) SpeechAudioState {
	if s.Problem != nil {
		p := *s.Problem
		s.Problem = &p
	}
	return s
}

var (
	speechSlotOnce sync.Once
	speechSlotInst *OwnerSlot[SpeechAudioState]
)

func speechSlot() *OwnerSlot[SpeechAudioState] {
	speechSlotOnce.Do(func() {
		speechSlotInst = NewOwnerSlot(defaultSpeechState, cloneSpeechState)
	})
	return speechSlotInst
}

// SpeechState returns the current speech playback state for owner.
func SpeechState(owner string) SpeechAudioState {
	return speechSlot().State(owner)
}

// StartSpeech claims a streamed speech job and plays it with 5-second backpressure and 100ms slicing.
func StartSpeech(streams media.SpeechStreams, id string) (SpeechAudioState, error) {
	var claimed *media.SpeechClaim
	return speechSlot().TryStart(
		"voice.speech.play",
		id,
		"speech playback is already active",
		func(s *SpeechAudioState) bool { return s.Phase == SpeechAudioPhaseIdle },
		func() SpeechAudioState {
			c, err := streams.Claim(id)
			if err == nil {
				claimed = c
			}
			return SpeechAudioState{Phase: SpeechAudioPhasePlaying}
		},
		func(pair CancelPair) error {
			if claimed == nil {
				c, err := streams.Claim(id)
				if err != nil {
					return &VoiceSessionError{Kind: ErrKindHost, Cause: err}
				}
				claimed = c
			}
			defer func() {
				if claimed != nil && claimed.Gone != nil {
					claimed.Gone()
				}
			}()
			host, err := InstalledAudioHost()
			if err != nil {
				return &VoiceSessionError{Kind: ErrKindAudio, Cause: err}
			}
			lease, err := host.ReserveOutput()
			if err != nil {
				return &VoiceSessionError{Kind: ErrKindAudio, Cause: err}
			}
			defer lease.Release()
			out := &nativeSpeechOutput{host: host}
			return playSpeechStream(pair.AbortCtx, claimed, out, func() {
				speechSlot().WithState(func(s *SpeechAudioState) { s.Phase = SpeechAudioPhaseDraining })
			})
		},
		func(s *SpeechAudioState, err error) {
			s.Phase = SpeechAudioPhaseIdle
			if err != nil {
				msg := err.Error()
				s.Problem = &msg
			} else {
				s.Problem = nil
			}
		},
	)
}

// StopSpeech stops active streamed TTS playback.
func StopSpeech(owner *string) SpeechAudioState {
	if owner == nil {
		return speechSlot().Stop("", false, func(s *SpeechAudioState) { s.Phase = SpeechAudioPhaseStopping })
	}
	return speechSlot().Stop(*owner, true, func(s *SpeechAudioState) { s.Phase = SpeechAudioPhaseStopping })
}

// PreemptSpeechForCall cancels any background TTS playback and waits for output lease release.
func PreemptSpeechForCall(ctx context.Context) {
	if speechSlot().IsIdle(func(s *SpeechAudioState) bool { return s.Phase == SpeechAudioPhaseIdle }) {
		return
	}
	StopSpeech(nil)
	speechSlot().WaitIdle(ctx, time.Second,
		func(s *SpeechAudioState) bool { return s.Phase == SpeechAudioPhaseIdle },
		func() bool { return !outputReserved() },
	)
}

type speechOutput interface {
	format(rate, channels uint32) error
	queuedSeconds() (float64, error)
	appendBytes(pcm []byte) error
}

type nativeSpeechOutput struct {
	host VoiceAudioHost
}

func (n *nativeSpeechOutput) format(rate, channels uint32) error {
	return n.host.StartPCM(PcmFormat{SampleRate: rate, Channels: channels})
}

func (n *nativeSpeechOutput) queuedSeconds() (float64, error) {
	sec := n.host.QueuedSeconds()
	if sec < 0 {
		return 0, &AudioDeviceError{Kind: AudioDeviceErrorOutputStopped}
	}
	return sec, nil
}

func (n *nativeSpeechOutput) appendBytes(pcm []byte) error {
	return n.host.AppendBytes(pcm)
}

func waitSpeechCapacity(ctx context.Context, out speechOutput, seconds float64) (bool, error) {
	for {
		q, err := out.queuedSeconds()
		if err != nil {
			return false, err
		}
		if q+seconds <= 5.0 {
			return ctx.Err() == nil, nil
		}
		timer := time.NewTimer(20 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return false, nil
		case <-timer.C:
		}
	}
}

func playSpeechStream(ctx context.Context, claim *media.SpeechClaim, out speechOutput, onDraining func()) error {
	defer func() {
		if claim != nil && claim.Gone != nil {
			claim.Gone()
		}
	}()
	var (
		hasFmt   bool
		rate     uint32
		channels uint32
		sequence int64
	)
	for {
		if ctx.Err() != nil {
			return nil
		}
		var ev media.SpeechStreamEventPayload
		select {
		case <-ctx.Done():
			return nil
		case e, ok := <-claim.Events:
			if !ok {
				if ctx.Err() != nil {
					return nil
				}
				return &VoiceSessionError{Kind: ErrKindSpeechStreamEnded}
			}
			ev = e
		}

		switch ev.Type {
		case "format":
			if hasFmt || ev.BitDepth != 16 || ev.SampleRate <= 0 || ev.Channels <= 0 {
				return &VoiceSessionError{Kind: ErrKindInvalidSpeechFormat}
			}
			f := PcmFormat{SampleRate: uint32(ev.SampleRate), Channels: uint32(ev.Channels)}
			if err := ValidatePcmFormat(f); err != nil {
				return &VoiceSessionError{Kind: ErrKindAudio, Cause: err}
			}
			if err := out.format(f.SampleRate, f.Channels); err != nil {
				return &VoiceSessionError{Kind: ErrKindAudio, Cause: err}
			}
			rate, channels, hasFmt = f.SampleRate, f.Channels, true

		case "audio":
			if !hasFmt {
				return &VoiceSessionError{Kind: ErrKindAudioBeforeFormat}
			}
			if ev.Sequence != sequence || len(ev.Audio) > 2<<20 {
				return &VoiceSessionError{Kind: ErrKindInvalidSpeechAudio}
			}
			sequence++
			pcm, err := base64.StdEncoding.DecodeString(ev.Audio)
			if err != nil {
				return &VoiceSessionError{Kind: ErrKindInvalidSpeechAudio, Cause: err}
			}
			block := int(channels) * 2
			if len(pcm) == 0 || len(pcm)%block != 0 {
				return &VoiceSessionError{Kind: ErrKindIncompleteSampleFrame}
			}
			// Feed in <=100 ms pieces so backpressure respects the 5-second hardware window.
			pieceSize := (int(rate) / 10) * block
			if pieceSize < block {
				pieceSize = block
			}
			for off := 0; off < len(pcm); off += pieceSize {
				end := off + pieceSize
				if end > len(pcm) {
					end = len(pcm)
				}
				piece := pcm[off:end]
				sec := float64(len(piece)) / (float64(rate) * float64(block))
				ok, err := waitSpeechCapacity(ctx, out, sec)
				if err != nil {
					return &VoiceSessionError{Kind: ErrKindAudio, Cause: err}
				}
				if !ok {
					return nil
				}
				if err := out.appendBytes(piece); err != nil {
					return &VoiceSessionError{Kind: ErrKindAudio, Cause: err}
				}
			}

		case "done":
			if !hasFmt {
				return &VoiceSessionError{Kind: ErrKindSpeechDoneWithoutFormat}
			}
			if onDraining != nil {
				onDraining()
			}
			for {
				q, err := out.queuedSeconds()
				if err != nil {
					return &VoiceSessionError{Kind: ErrKindAudio, Cause: err}
				}
				if q <= 0 {
					return nil
				}
				timer := time.NewTimer(20 * time.Millisecond)
				select {
				case <-ctx.Done():
					timer.Stop()
					return nil
				case <-timer.C:
				}
			}

		case "failed":
			return &VoiceSessionError{Kind: ErrKindSpeechGenerationFailed}
		default:
			return &VoiceSessionError{Kind: ErrKindInvalidSpeechAudio}
		}
	}
}
