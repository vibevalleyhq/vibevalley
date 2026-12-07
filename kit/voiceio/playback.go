package voiceio

import "sync"

const defaultMaxTombstones = 256

// PCMOutputSink is the narrow playback sink driven by PlaybackScheduler.
type PCMOutputSink interface {
	AppendBytes(pcm []byte) error
	CompletedFrames() uint64
	StopOutput()
}

// PlaybackScheduler manages downlink PCM playback with:
//   - <=100 ms interrupt slicing so OS completion receipts stay accurate on barge-in
//   - 2-second hardware lookahead pacing + 60-second max pending buffer guard
//   - run tombstones so late audio chunks or done signals for interrupted runs are dropped
//   - played_audio_ms tracking derived from actual completed hardware frames
type PlaybackScheduler struct {
	mu              sync.Mutex
	format          PcmFormat
	activeRunID     string
	pending         [][]byte
	pendingBytes    int
	enqueuedFrames  uint64
	baseCompleted   uint64
	tombstones      map[string]struct{}
	tombstoneOrder  []string
	maxTombstones   int
}

// NewPlaybackScheduler creates a PlaybackScheduler configured for format.
func NewPlaybackScheduler(format PcmFormat) (*PlaybackScheduler, error) {
	if err := format.Validate(); err != nil {
		return nil, err
	}
	return &PlaybackScheduler{
		format:        format,
		tombstones:    make(map[string]struct{}),
		maxTombstones: defaultMaxTombstones,
	}, nil
}

// Format returns the scheduler's configured PCM format.
func (s *PlaybackScheduler) Format() PcmFormat {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.format
}

// Reset clears pending audio, run state, and frame counters while optionally
// preserving tombstones.
func (s *PlaybackScheduler) Reset(format PcmFormat, clearTombstones bool) error {
	if err := format.Validate(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.format = format
	s.activeRunID = ""
	s.pending = nil
	s.pendingBytes = 0
	s.enqueuedFrames = 0
	s.baseCompleted = 0
	if clearTombstones {
		s.tombstones = make(map[string]struct{})
		s.tombstoneOrder = nil
	}
	return nil
}

// BeginRun starts tracking a new assistant response runID (anchored at the
// sink's current completed frame count so played_audio_ms is relative to this run).
// Returns false if runID was already tombstoned (interrupted).
func (s *PlaybackScheduler) BeginRun(runID string, completedFrames uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if runID != "" {
		if _, dead := s.tombstones[runID]; dead {
			return false
		}
	}
	if s.activeRunID != runID {
		s.activeRunID = runID
		s.enqueuedFrames = 0
		s.baseCompleted = completedFrames
		s.pending = nil
		s.pendingBytes = 0
	}
	return true
}

// ActiveRunID returns the currently active playback run ID, if any.
func (s *PlaybackScheduler) ActiveRunID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activeRunID
}

// IsTombstoned reports whether runID was interrupted and must ignore late audio/done.
func (s *PlaybackScheduler) IsTombstoned(runID string) bool {
	if runID == "" {
		return false
	}
	s.mu.Lock()
	_, dead := s.tombstones[runID]
	s.mu.Unlock()
	return dead
}

// Enqueue validates and slices pcm into <=100 ms sub-chunks for runID.
// If runID is tombstoned, the chunk is silently dropped and Enqueue returns (false, nil).
// Otherwise returns (true, nil) on success.
func (s *PlaybackScheduler) Enqueue(runID string, pcm []byte, completedFrames uint64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if runID != "" {
		if _, dead := s.tombstones[runID]; dead {
			return false, nil
		}
		if s.activeRunID != runID {
			s.activeRunID = runID
			s.enqueuedFrames = 0
			s.baseCompleted = completedFrames
			s.pending = nil
			s.pendingBytes = 0
		}
	}
	if len(pcm) == 0 {
		return true, nil
	}
	bpf := s.format.BytesPerFrame()
	if len(pcm)%bpf != 0 {
		return false, ErrPartialSampleFrame
	}
	maxPendingBytes := s.format.BytesPerSecond() * MaxPendingPlaybackSeconds
	if s.pendingBytes+len(pcm) > maxPendingBytes {
		return false, ErrPendingBufferLimit
	}
	sliceBytes := s.format.SliceBytes()
	if len(pcm) <= sliceBytes {
		chunk := make([]byte, len(pcm))
		copy(chunk, pcm)
		s.pending = append(s.pending, chunk)
		s.pendingBytes += len(chunk)
		return true, nil
	}
	for off := 0; off < len(pcm); off += sliceBytes {
		end := off + sliceBytes
		if end > len(pcm) {
			end = len(pcm)
		}
		chunk := make([]byte, end-off)
		copy(chunk, pcm[off:end])
		s.pending = append(s.pending, chunk)
		s.pendingBytes += len(chunk)
	}
	return true, nil
}

// Drain feeds pending <=100 ms slices into sink while keeping hardware lookahead
// within MaxHardwareLookaheadSeconds (2 s).
func (s *PlaybackScheduler) Drain(sink PCMOutputSink) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sink == nil {
		return nil
	}
	maxLookahead := uint64(s.format.SampleRate) * MaxHardwareLookaheadSeconds
	for len(s.pending) > 0 {
		front := s.pending[0]
		chunkFrames := s.format.FramesFromBytes(len(front))
		completed := s.completedSinceBaseLocked(sink.CompletedFrames())
		var inFlight uint64
		if s.enqueuedFrames > completed {
			inFlight = s.enqueuedFrames - completed
		}
		if inFlight > 0 && inFlight+chunkFrames > maxLookahead {
			break
		}
		if err := sink.AppendBytes(front); err != nil {
			return err
		}
		s.pending = s.pending[1:]
		s.pendingBytes -= len(front)
		s.enqueuedFrames += chunkFrames
	}
	return nil
}

// PlayedAudioMs returns how many milliseconds of the current run have been
// played by hardware according to completedFrames (clamped to enqueuedFrames).
func (s *PlaybackScheduler) PlayedAudioMs(completedFrames uint64) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	played := s.completedSinceBaseLocked(completedFrames)
	if played > s.enqueuedFrames {
		played = s.enqueuedFrames
	}
	return s.format.MillisFromFrames(played)
}

// PendingChunks returns the number of unsent <=100 ms slices queued.
func (s *PlaybackScheduler) PendingChunks() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.pending)
}

// PendingBytes returns the total unsent bytes queued.
func (s *PlaybackScheduler) PendingBytes() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pendingBytes
}

// InFlightFrames returns the frames already handed to the OS sink but not yet completed.
func (s *PlaybackScheduler) InFlightFrames(completedFrames uint64) uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	completed := s.completedSinceBaseLocked(completedFrames)
	if s.enqueuedFrames <= completed {
		return 0
	}
	return s.enqueuedFrames - completed
}

// Interrupt immediately records a tombstone for runID (preventing late audio or
// done events from replaying), computes played_audio_ms from sink.CompletedFrames(),
// clears pending audio, and stops output on sink.
func (s *PlaybackScheduler) Interrupt(runID string, sink PCMOutputSink) uint64 {
	var completedFrames uint64
	if sink != nil {
		completedFrames = sink.CompletedFrames()
	}

	s.mu.Lock()
	var playedFrames uint64
	if runID == "" || s.activeRunID == runID {
		playedFrames = s.completedSinceBaseLocked(completedFrames)
		if playedFrames > s.enqueuedFrames {
			playedFrames = s.enqueuedFrames
		}
	}
	playedMs := s.format.MillisFromFrames(playedFrames)

	if runID != "" {
		s.addTombstoneLocked(runID)
	}
	if runID == "" || s.activeRunID == runID {
		s.pending = nil
		s.pendingBytes = 0
		s.enqueuedFrames = 0
		s.baseCompleted = 0
		s.activeRunID = ""
	}
	s.mu.Unlock()

	if sink != nil {
		sink.StopOutput()
	}
	return playedMs
}

// FinishRun marks runID complete if it is not tombstoned and matches activeRunID.
// Returns (accepted, playedMs). If runID was tombstoned, returns (false, 0).
func (s *PlaybackScheduler) FinishRun(runID string, completedFrames uint64) (bool, uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if runID != "" {
		if _, dead := s.tombstones[runID]; dead {
			return false, 0
		}
	}
	played := s.completedSinceBaseLocked(completedFrames)
	if played > s.enqueuedFrames {
		played = s.enqueuedFrames
	}
	playedMs := s.format.MillisFromFrames(played)
	if runID == "" || s.activeRunID == runID {
		s.activeRunID = ""
	}
	return true, playedMs
}

func (s *PlaybackScheduler) completedSinceBaseLocked(totalCompleted uint64) uint64 {
	if totalCompleted <= s.baseCompleted {
		return 0
	}
	return totalCompleted - s.baseCompleted
}

func (s *PlaybackScheduler) addTombstoneLocked(runID string) {
	if _, exists := s.tombstones[runID]; exists {
		return
	}
	if s.maxTombstones > 0 && len(s.tombstoneOrder) >= s.maxTombstones {
		oldest := s.tombstoneOrder[0]
		s.tombstoneOrder = s.tombstoneOrder[1:]
		delete(s.tombstones, oldest)
	}
	s.tombstones[runID] = struct{}{}
	s.tombstoneOrder = append(s.tombstoneOrder, runID)
}
