package videoeditor_test

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/biz/videoeditor"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/kit/dolly"
)

func TestTimelineStatePureKeyframeAndSeekOperations(t *testing.T) {
	st := &videoeditor.TimelineState{
		DurationSecs: 10.0,
		FPS:          30,
		NextKFSeq:    1,
	}

	if got := st.Seek(-2); got != 0 {
		t.Fatalf("expected Seek(-2) clamped to 0, got %v", got)
	}
	if got := st.Seek(12); got != 10 {
		t.Fatalf("expected Seek(12) clamped to 10, got %v", got)
	}
	st.Seek(2.5)
	st.StepFrame(15) // +0.5s at 30fps
	if st.CurrentTime != 3.0 {
		t.Fatalf("expected CurrentTime=3.0 after +15 frames, got %v", st.CurrentTime)
	}

	kf2 := st.AddKeyframe("camera.zoom", 1.2)
	st.Seek(1.0)
	kf1 := st.AddKeyframe("camera.zoom", 1.0)
	if len(st.Keyframes) != 2 || st.Keyframes[0].ID != kf1.ID || st.Keyframes[1].ID != kf2.ID {
		t.Fatalf("expected keyframes sorted by TimeSecs: %+v", st.Keyframes)
	}
	if !st.NudgeSelectedKeyframe(0.25) || st.Keyframes[0].Value != 1.25 {
		t.Fatalf("expected selected keyframe nudged to 1.25, got %+v", st.Keyframes[0])
	}

	spec := &dolly.DollySceneSpec{Root: dolly.DollyNode{ID: "root"}}
	st.SyncDollyTracks(spec)
	if len(spec.Tracks) != 1 || len(spec.Tracks[0].Keyframes) != 2 {
		t.Fatalf("expected SyncDollyTracks to populate 1 scale track with 2 keyframes, got %+v", spec.Tracks)
	}
	if !st.RemoveSelectedKeyframe() || len(st.Keyframes) != 1 {
		t.Fatalf("expected RemoveSelectedKeyframe to remove kf1")
	}
}

func TestPropStepperClickCallbacks(t *testing.T) {
	val := 10.0
	tester := myui.NewTester(func() {
		videoeditor.PropStepper(design.LightPalette, videoeditor.PropStepperProps{
			Label:     "Scale",
			ValueText: "10.0",
			BaseID:    "prop-scale",
			OnStep:    func(d float64) { val += d },
		})
	}, 320, 80)
	defer tester.Close()
	tester.Frame()

	if err := tester.Click("prop-scale-inc"); err != nil {
		t.Fatalf("click prop-scale-inc: %v", err)
	}
	if err := tester.Click("prop-scale-dec"); err != nil {
		t.Fatalf("click prop-scale-dec: %v", err)
	}
	if err := tester.Click("prop-scale-dec"); err != nil {
		t.Fatalf("click prop-scale-dec second time: %v", err)
	}
	if val != 9.0 {
		t.Fatalf("expected val=9.0 after +1 -1 -1, got %v", val)
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func TestTimelineBarTransportAndKeyframeControls(t *testing.T) {
	var playHits, stepDelta, zoomInHits, rateHits, loopHits, addKFHits int
	var selectedScene string
	var nudgeDelta float64

	tester := myui.NewTester(func() {
		videoeditor.TimelineBar(design.LightPalette, videoeditor.TimelineBarProps{
			CurrentTime:  1.0,
			DurationSecs: 8.0,
			FPS:          30,
			PlaybackRate: 1.0,
			TimelineZoom: 1.0,
			SelectedKFID: "kf-1",
			Scenes: []videoeditor.SceneTrack{
				{ID: "sc-1", Label: "Intro", StartSecs: 0, DurationSecs: 4},
				{ID: "sc-2", Label: "Demo", StartSecs: 4, DurationSecs: 4},
			},
			AudioTracks: []videoeditor.AudioTrack{
				{ID: "aud-1", Label: "BGM", Gain: 0.8},
			},
			Keyframes: []videoeditor.KeyframeItem{
				{ID: "kf-1", Track: "camera.zoom", TimeSecs: 1.0, Value: 1.0},
			},
			OnTogglePlay:      func() { playHits++ },
			OnStepFrame:       func(d int) { stepDelta += d },
			OnZoomIn:          func() { zoomInHits++ },
			OnCycleRate:       func() { rateHits++ },
			OnToggleLoop:      func() { loopHits++ },
			OnSelectScene:     func(sc videoeditor.SceneTrack) { selectedScene = sc.ID },
			OnAddKeyframe:     func() { addKFHits++ },
			OnNudgeSelectedKF: func(d float64) { nudgeDelta += d },
		})
	}, 1100, 260)
	defer tester.Close()
	tester.Frame()

	for _, lbl := range []string{
		"video-play-btn",
		"video-step-fwd-btn",
		"video-tl-zoom-in",
		"video-rate-btn",
		"video-loop-btn",
		"video-scene-sc-2",
		"video-add-keyframe",
		"video-kf-inc",
	} {
		if err := tester.Click(lbl); err != nil {
			t.Fatalf("click %s: %v", lbl, err)
		}
	}
	if playHits != 1 || stepDelta != 1 || zoomInHits != 1 || rateHits != 1 || loopHits != 1 || selectedScene != "sc-2" || addKFHits != 1 || nudgeDelta != 0.1 {
		t.Fatalf("unexpected callback results: play=%d step=%d zoom=%d rate=%d loop=%d scene=%q addKF=%d nudge=%v",
			playHits, stepDelta, zoomInHits, rateHits, loopHits, selectedScene, addKFHits, nudgeDelta)
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}
