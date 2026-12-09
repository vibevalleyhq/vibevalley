package videoeditor

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/kit/dolly"
)

// SceneTrack represents one video scene clip on the timeline.
type SceneTrack struct {
	ID           string
	Label        string
	File         string
	StartSecs    float64
	DurationSecs float64
}

// AudioTrack represents an audio track with normalized gain.
type AudioTrack struct {
	ID    string
	Label string
	Gain  float64
}

// KeyframeItem is a strictly comparable keyframe entry on the timeline.
type KeyframeItem struct {
	ID       string
	Track    string // e.g. "camera.zoom" | "camera.x" | "scene.opacity"
	TimeSecs float64
	Value    float64
}

// TimelineState holds pure, UI- and IO-agnostic Dolly timeline & keyframe state.
type TimelineState struct {
	CurrentTime     float64
	DurationSecs    float64
	FPS             int
	Playing         bool
	SelectedSceneID string
	SelectedKFID    string
	NextKFSeq       int
	Scenes          []SceneTrack
	AudioTracks     []AudioTrack
	Keyframes       []KeyframeItem
}

// Seek clamps the playhead to [0, DurationSecs].
func (t *TimelineState) Seek(secs float64) float64 {
	if secs < 0 {
		secs = 0
	}
	if t.DurationSecs > 0 && secs > t.DurationSecs {
		secs = t.DurationSecs
	}
	t.CurrentTime = math.Round(secs*1000) / 1000
	return t.CurrentTime
}

// StepFrame advances or rewinds the playhead by delta frames.
func (t *TimelineState) StepFrame(delta int) float64 {
	fps := t.FPS
	if fps <= 0 {
		fps = 30
	}
	return t.Seek(t.CurrentTime + float64(delta)/float64(fps))
}

// AddKeyframe inserts a sorted keyframe at CurrentTime and selects it.
func (t *TimelineState) AddKeyframe(track string, value float64) KeyframeItem {
	if t.NextKFSeq <= 0 {
		t.NextKFSeq = 1
	}
	if track == "" {
		track = "camera.zoom"
	}
	id := fmt.Sprintf("kf-%d", t.NextKFSeq)
	t.NextKFSeq++
	kf := KeyframeItem{
		ID:       id,
		Track:    track,
		TimeSecs: math.Round(t.CurrentTime*100) / 100,
		Value:    value,
	}
	t.Keyframes = append(t.Keyframes, kf)
	SortKeyframes(t.Keyframes)
	t.SelectedKFID = id
	return kf
}

// NudgeSelectedKeyframe adjusts the selected keyframe's value by delta (min 0.1).
func (t *TimelineState) NudgeSelectedKeyframe(delta float64) bool {
	return NudgeKeyframe(t.Keyframes, t.SelectedKFID, delta)
}

// RemoveSelectedKeyframe removes the currently selected keyframe if present.
func (t *TimelineState) RemoveSelectedKeyframe() bool {
	if t.SelectedKFID == "" {
		return false
	}
	for i := range t.Keyframes {
		if t.Keyframes[i].ID == t.SelectedKFID {
			t.Keyframes = append(t.Keyframes[:i], t.Keyframes[i+1:]...)
			t.SelectedKFID = ""
			return true
		}
	}
	return false
}

// SyncDollyTracks projects Keyframes onto spec's root scale track.
func (t *TimelineState) SyncDollyTracks(spec *dolly.DollySceneSpec) {
	SyncDollyScaleTrack(spec, t.Keyframes)
}

// SortKeyframes orders keyframes deterministically by (TimeSecs, ID).
func SortKeyframes(kfs []KeyframeItem) {
	slices.SortFunc(kfs, func(a, b KeyframeItem) int {
		if a.TimeSecs < b.TimeSecs {
			return -1
		}
		if a.TimeSecs > b.TimeSecs {
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
}

// NudgeKeyframe adjusts the keyframe matching id by delta (clamped >= 0.1).
func NudgeKeyframe(kfs []KeyframeItem, id string, delta float64) bool {
	for i := range kfs {
		if kfs[i].ID == id {
			kfs[i].Value = math.Max(0.1, math.Round((kfs[i].Value+delta)*100)/100)
			return true
		}
	}
	return false
}

// SyncDollyScaleTrack writes sorted Keyframes onto spec.Tracks as a cubic scale track.
func SyncDollyScaleTrack(spec *dolly.DollySceneSpec, items []KeyframeItem) {
	if spec == nil {
		return
	}
	kfs := make([]dolly.Keyframe, 0, len(items))
	for _, k := range items {
		kfs = append(kfs, dolly.Keyframe{T: k.TimeSecs, Value: k.Value, Ease: dolly.EaseEaseInOutCubic})
	}
	spec.Tracks = []dolly.DollyTrack{{
		Target:    spec.Root.ID,
		Property:  "scale",
		Keyframes: kfs,
	}}
}
