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
	audioGraceWindow     = 340 * time.Millisecond
	maxInMemoryWAVBytes  = 12 << 20 // <= ~64s 48kHz stereo 16-bit WAV -> <10ms decode, zero stream starvation
	maxInMemoryMP3Bytes  = 2 << 20
	audioSeekToleranceS  = 0.03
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

func (st *Page) closeAudioLocked() {
	if st.audioPlayer != nil {
		st.audioPlayer.Stop()
		st.audioPlayer.Close()
		st.audioPlayer = nil
	}
	if st.audioFile != nil {
		_ = st.audioFile.Close()
		st.audioFile = nil
	}
	st.audioClipStart = 0
	st.audioClipDur = 0
	st.audioGraceUntil = time.Time{}
}

func (st *Page) applyAudioPlayerSettingsLocked() {
	if st.audioPlayer == nil {
		return
	}
	// AdvancePlaybackTick is the sole loop authority (covers work-area ranges & shorter audio tracks).
	st.audioPlayer.SetLoop(false)
	if st.Muted {
		st.audioPlayer.SetVolume(0)
	} else {
		st.audioPlayer.SetVolume(1)
	}
	rate := st.PlaybackRate
	if rate <= 0 {
		rate = 1.0
	}
	st.audioPlayer.SetSpeed(rate)
	st.audioPlayer.SetPreservesPitch(math.Abs(rate-1.0) > 1e-3)
}

func (st *Page) audioTargetSecsLocked(timelineSecs float64) (audioSecs float64, inRange bool) {
	rel := timelineSecs - st.audioClipStart
	if rel < 0 {
		return 0, false
	}
	dur := st.audioClipDur
	if st.audioPlayer != nil {
		if pd := st.audioPlayer.Duration().Seconds(); pd > 0 && (dur <= 0 || pd < dur) {
			dur = pd
		}
	}
	if dur > 0 && rel >= dur {
		return dur, false
	}
	return rel, true
}

func (st *Page) seekAudioToTimelineLocked(timelineSecs float64) {
	if st.audioPlayer == nil {
		return
	}
	target, inRange := st.audioTargetSecsLocked(timelineSecs)
	if !inRange {
		if st.audioPlayer.Playing() {
			st.audioPlayer.Pause()
		}
		if timelineSecs < st.audioClipStart {
			st.audioPlayer.Seek(0)
		}
		return
	}
	st.audioPlayer.Seek(time.Duration(target * float64(time.Second)))
}

func (st *Page) prewarmAudioLocked(proj *motionCatalogEntry, startSecs float64) {
	if st.audioPlayer != nil || proj == nil {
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
	st.audioFile, st.audioPlayer = f, pl
	st.audioClipStart = clipStart
	st.audioClipDur = clipDur
	st.applyAudioPlayerSettingsLocked()
	if target, inRange := st.audioTargetSecsLocked(startSecs); inRange && target > 0 {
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
	if st.ActiveProjectID != proj.ID || st.audioPrewarmGen != gen || st.audioPlayer != nil {
		st.mu.Unlock()
		pl.Close()
		if f != nil {
			_ = f.Close()
		}
		return
	}
	st.audioFile, st.audioPlayer = f, pl
	st.audioClipStart = clipStart
	st.audioClipDur = clipDur
	st.applyAudioPlayerSettingsLocked()
	if st.Playing {
		st.syncAudioLocked(proj)
	} else if target, inRange := st.audioTargetSecsLocked(startSecs); inRange && target > 0 {
		pl.Seek(time.Duration(target * float64(time.Second)))
	}
	st.mu.Unlock()
}

func (st *Page) syncAudioLocked(proj *motionCatalogEntry) {
	if !st.Playing {
		if st.audioPlayer != nil {
			st.audioPlayer.Pause()
		}
		return
	}
	now := time.Now()
	st.lastPlayTick = now
	if st.audioPlayer == nil && proj != nil && proj.motionProject() != nil {
		st.prewarmAudioLocked(proj, st.CurrentTime)
	}
	if st.audioPlayer == nil {
		return
	}
	st.applyAudioPlayerSettingsLocked()
	target, inRange := st.audioTargetSecsLocked(st.CurrentTime)
	if !inRange {
		if st.audioPlayer.Playing() {
			st.audioPlayer.Pause()
		}
		return
	}
	// Preserve prewarmed / paused decode ring if already positioned within 30ms.
	if math.Abs(st.audioPlayer.Position().Seconds()-target) > audioSeekToleranceS {
		st.audioPlayer.Seek(time.Duration(target * float64(time.Second)))
	}
	st.audioGraceUntil = now.Add(audioGraceWindow)
	st.audioPlayer.Play()
}
