package video

import (
	"math"
	"os"
	"sync"
	"time"

	"github.com/egoist/mygo/audio"
	myui "github.com/egoist/mygo/ui"
)

// TransportPhase enumerates mutually exclusive playback transport states.
// Because Playing and Scrubbing are distinct phases, active scrub drags can never race
// against monotonic clock ticks or emit garbled audio bursts.
type TransportPhase uint8

const (
	TransportPaused TransportPhase = iota
	TransportPlaying
	TransportScrubbing
)

// TransportClock owns the 60Hz playback clock, viewport pan/zoom, work-area [In, Out] markers,
// CoreAudio player handle, and retained canvas element refs under a dedicated leaf mutex.
// Lock ordering invariant: Page.mu may acquire TransportClock.mu, never the reverse.
type TransportClock struct {
	mu               sync.Mutex
	Phase            TransportPhase
	resumeAfterScrub bool

	CurrentTime       float64
	PlaybackRate      float64
	Looping           bool
	Muted             bool
	TimelineZoom      float64 // 0.5 .. 16.0
	TimelineScroll    float32
	ZoomMode          string // "fit" | "fill" | "50%" | "100%" | "200%"
	ShowBoxes         bool
	ShowIDs           bool
	ShowSafe          bool
	ShowRemainingTime bool
	PanX, PanY        float32

	HasInPoint   bool
	InPointSecs  float64
	HasOutPoint  bool
	OutPointSecs float64

	audioPlayer      *audio.Player
	audioFile        *os.File
	audioClipStart   float64
	audioClipDur     float64
	audioGraceUntil  time.Time
	lastPlayTick     time.Time
	lastStageDrawDur time.Duration
	lastAudioSeek    time.Time
	lastAudioPLL     time.Time

	stageEl    myui.Element
	timelineEl myui.Element
	timecodeEl myui.Element
}

func defaultTransportClock() TransportClock {
	return TransportClock{
		PlaybackRate: 1.0,
		TimelineZoom: 1.0,
		ZoomMode:     "fit",
	}
}

func (tc *TransportClock) playingLocked() bool {
	return tc.Phase == TransportPlaying
}

func (tc *TransportClock) scrubbingLocked() bool {
	return tc.Phase == TransportScrubbing
}

func (tc *TransportClock) setPlayingLocked(on bool) {
	if on {
		tc.Phase = TransportPlaying
		tc.resumeAfterScrub = false
		return
	}
	tc.Phase = TransportPaused
	tc.resumeAfterScrub = false
}

func (tc *TransportClock) resetForProjectLocked(startSecs float64) {
	tc.closeAudioLocked()
	tc.CurrentTime = startSecs
	tc.setPlayingLocked(false)
	tc.lastStageDrawDur = 0
	tc.PanX, tc.PanY = 0, 0
	tc.TimelineScroll = 0
	tc.HasInPoint = false
	tc.InPointSecs = 0
	tc.HasOutPoint = false
	tc.OutPointSecs = 0
}

func (tc *TransportClock) workRangeLocked(dur float64) (inSecs, outSecs float64, active bool) {
	if !tc.HasInPoint && !tc.HasOutPoint {
		return 0, dur, false
	}
	in := 0.0
	if tc.HasInPoint {
		in = math.Max(0, math.Min(dur, tc.InPointSecs))
	}
	out := dur
	if tc.HasOutPoint {
		out = math.Max(0, math.Min(dur, tc.OutPointSecs))
	}
	if out < in+0.05 {
		if in+0.05 <= dur {
			out = in + 0.05
		} else {
			in = math.Max(0, out-0.05)
		}
	}
	return in, out, true
}

func (tc *TransportClock) repaintElements() {
	tc.mu.Lock()
	stage := tc.stageEl
	tl := tc.timelineEl
	timecode := tc.timecodeEl
	tc.mu.Unlock()
	if stage.Valid() {
		stage.Repaint()
	}
	if tl.Valid() {
		tl.Repaint()
	}
	if timecode.Valid() {
		timecode.Repaint()
	}
}
