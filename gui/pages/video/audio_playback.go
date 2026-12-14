package video

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/audio"
	"vibevalley.dev/vibevalley/pkg/motion"
)

const (
	audioGraceWindow    = 340 * time.Millisecond
	maxInMemoryWAVBytes = 12 << 20 // <= ~64s 48kHz stereo 16-bit WAV -> <10ms decode, zero stream starvation
	maxInMemoryMP3Bytes = 2 << 20
	audioSeekToleranceS = 0.03
)

var audioLatencyOnce sync.Once

func ensurePlaybackAudioLatency() {
	audioLatencyOnce.Do(func() {
		audio.SetLatency(audio.LatencyPlayback)
	})
}

func openFilmAudioPlayer(audioPath string) (*audio.Player, *os.File, error) {
	ensurePlaybackAudioLatency()
	info, err := os.Stat(audioPath)
	if err != nil {
		return nil, nil, err
	}
	ext := strings.ToLower(filepath.Ext(audioPath))
	inMem := (ext == ".wav" && info.Size() <= maxInMemoryWAVBytes) ||
		(ext == ".mp3" && info.Size() <= maxInMemoryMP3Bytes)
	if inMem {
		if data, err := os.ReadFile(audioPath); err == nil {
			if snd, err := audio.DecodeSound(data); err == nil {
				return snd.NewPlayer(), nil, nil
			}
		}
	}
	f, err := os.Open(audioPath)
	if err != nil {
		return nil, nil, err
	}
	pl, err := audio.OpenStream(f)
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	return pl, f, nil
}

func (tc *TransportClock) closeAudioLocked() {
	if tc.audioPlayer != nil {
		tc.audioPlayer.Stop()
		tc.audioPlayer.Close()
		tc.audioPlayer = nil
	}
	if tc.audioFile != nil {
		_ = tc.audioFile.Close()
		tc.audioFile = nil
	}
	tc.audioClipStart = 0
	tc.audioClipDur = 0
	tc.audioGraceUntil = time.Time{}
}

func (tc *TransportClock) applyAudioPlayerSettingsLocked() {
	if tc.audioPlayer == nil {
		return
	}
	// AdvancePlaybackTick is the sole loop authority (covers work-area ranges & shorter audio tracks).
	tc.audioPlayer.SetLoop(false)
	if tc.Muted {
		tc.audioPlayer.SetVolume(0)
	} else {
		tc.audioPlayer.SetVolume(1)
	}
	rate := tc.PlaybackRate
	if rate <= 0 {
		rate = 1.0
	}
	tc.audioPlayer.SetSpeed(rate)
	tc.audioPlayer.SetPreservesPitch(math.Abs(rate-1.0) > 1e-3)
}

func (tc *TransportClock) audioTargetSecsLocked(timelineSecs float64) (audioSecs float64, inRange bool) {
	rel := timelineSecs - tc.audioClipStart
	if rel < 0 {
		return 0, false
	}
	dur := tc.audioClipDur
	if tc.audioPlayer != nil {
		if pd := tc.audioPlayer.Duration().Seconds(); pd > 0 && (dur <= 0 || pd < dur) {
			dur = pd
		}
	}
	if dur > 0 && rel >= dur {
		return dur, false
	}
	return rel, true
}

func (tc *TransportClock) seekAudioToTimelineLocked(timelineSecs float64) {
	if tc.audioPlayer == nil {
		return
	}
	target, inRange := tc.audioTargetSecsLocked(timelineSecs)
	if !inRange {
		if tc.audioPlayer.Playing() {
			tc.audioPlayer.Pause()
		}
		if timelineSecs < tc.audioClipStart {
			tc.audioPlayer.Seek(0)
		}
		return
	}
	tc.audioPlayer.Seek(time.Duration(target * float64(time.Second)))
}

func (tc *TransportClock) prewarmAudioLocked(proj *motionCatalogEntry, startSecs float64) {
	if tc.audioPlayer != nil || proj == nil {
		return
	}
	mp := proj.motionProject()
	if mp == nil {
		return
	}
	audioPath, clipStart, clipDur := mp.PrimaryAudioClip()
	if audioPath == "" {
		return
	}
	pl, f, err := openFilmAudioPlayer(audioPath)
	if err != nil {
		return
	}
	tc.audioFile, tc.audioPlayer = f, pl
	tc.audioClipStart = clipStart
	tc.audioClipDur = clipDur
	tc.applyAudioPlayerSettingsLocked()
	if target, inRange := tc.audioTargetSecsLocked(startSecs); inRange && target > 0 {
		pl.Seek(time.Duration(target * float64(time.Second)))
	}
}

func (st *Page) prewarmAudioOffThread(proj *motionCatalogEntry, mp *motion.Project, startSecs float64, gen uint64) {
	if st == nil || proj == nil || mp == nil {
		return
	}
	audioPath, clipStart, clipDur := mp.PrimaryAudioClip()
	if audioPath == "" {
		return
	}
	pl, f, err := openFilmAudioPlayer(audioPath)
	if err != nil {
		return
	}
	st.mu.Lock()
	stillActive := st.ActiveProjectID == proj.ID && st.audioPrewarmGen == gen
	st.mu.Unlock()
	if !stillActive {
		pl.Close()
		if f != nil {
			_ = f.Close()
		}
		return
	}
	st.transport.mu.Lock()
	if st.transport.audioPlayer != nil {
		st.transport.mu.Unlock()
		pl.Close()
		if f != nil {
			_ = f.Close()
		}
		return
	}
	st.transport.audioFile, st.transport.audioPlayer = f, pl
	st.transport.audioClipStart = clipStart
	st.transport.audioClipDur = clipDur
	st.transport.applyAudioPlayerSettingsLocked()
	if st.transport.playingLocked() {
		st.transport.syncAudioLocked(proj)
	} else if target, inRange := st.transport.audioTargetSecsLocked(startSecs); inRange && target > 0 {
		pl.Seek(time.Duration(target * float64(time.Second)))
	}
	st.transport.mu.Unlock()
}

func (tc *TransportClock) syncAudioLocked(proj *motionCatalogEntry) {
	if !tc.playingLocked() {
		if tc.audioPlayer != nil {
			tc.audioPlayer.Pause()
		}
		return
	}
	now := time.Now()
	tc.lastPlayTick = now
	if tc.audioPlayer == nil && proj != nil && proj.motionProject() != nil {
		tc.prewarmAudioLocked(proj, tc.CurrentTime)
	}
	if tc.audioPlayer == nil {
		return
	}
	tc.applyAudioPlayerSettingsLocked()
	target, inRange := tc.audioTargetSecsLocked(tc.CurrentTime)
	if !inRange {
		if tc.audioPlayer.Playing() {
			tc.audioPlayer.Pause()
		}
		return
	}
	// Preserve prewarmed / paused decode ring if already positioned within 30ms.
	if math.Abs(tc.audioPlayer.Position().Seconds()-target) > audioSeekToleranceS {
		tc.audioPlayer.Seek(time.Duration(target * float64(time.Second)))
	}
	tc.audioGraceUntil = now.Add(audioGraceWindow)
	tc.audioPlayer.Play()
}
