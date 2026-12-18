package compat_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/core"
	"vibevalley.dev/vibevalley/internal/game"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func decodeJSONWithNumbers(t *testing.T, raw []byte) any {
	t.Helper()
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		t.Fatalf("decode JSON: %v", err)
	}
	return v
}

func jsonPointerLookup(root any, pointer string) (any, bool) {
	if pointer == "" || pointer == "/" {
		return root, true
	}
	parts := strings.Split(strings.TrimPrefix(pointer, "/"), "/")
	cur := root
	for _, p := range parts {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		v, exists := m[p]
		if !exists {
			return nil, false
		}
		cur = v
	}
	return cur, true
}

func mustMarshalValue(t *testing.T, v any) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal %T: %v", v, err)
	}
	return decodeJSONWithNumbers(t, b)
}

// TestCompatCoreSixSliceProjectionGoldens mirrors crates/core/tests/projection.rs
// against the frozen M0 golden projection fixtures (all 5 scenarios, every fold + all 6 slices).
func TestCompatCoreSixSliceProjectionGoldens(t *testing.T) {
	frameParts := []struct {
		wantPtr  string
		gotPtr   string
		optional bool
	}{
		{"/seq", "/seq", false},
		{"/state/issues", "/board/issues", false},
		{"/state/commits", "/board/commits", true},
		{"/state/sessions", "/sessions/sessions", false},
		{"/state/machines", "/sessions/machines", false},
		{"/state/chat", "/collab/chat", true},
		{"/state/connectors", "/collab/connectors", false},
		{"/inbox", "/inbox/items", false},
		{"/state/call", "/inbox/call", false},
		{"/state/callReason", "/inbox/callReason", false},
		{"/state/crons", "/ops/crons", false},
		{"/state/media", "/ops/media", true},
		{"/state/progress", "/farm/progress", true},
		{"/effects", "/farm/effects", false},
	}

	scenarios := []string{
		"board",
		"sessions_and_farm",
		"chat_crons_and_rest",
		"families",
		"reviewed_and_answers",
	}

	for _, name := range scenarios {
		t.Run(name, func(t *testing.T) {
			raw := loadFixtureBytes(t, "protocol", "projection", name+".json")
			goldenAny := decodeJSONWithNumbers(t, raw)
			goldenObj := goldenAny.(map[string]any)
			folds := goldenObj["folds"].([]any)

			state := core.EmptySpaceState()
			var seq int64
			var allEffects []protocol.GameEffect
			var problems []string

			farmHooks := &core.FarmHooks{
				OnSessionPhase: func(st *protocol.SpaceState, f *protocol.FactSessionPhaseChanged, wasWorking bool) {
					if st.Plays == nil {
						m := map[string]protocol.SessionPlay{}
						st.Plays = &m
					}
					prev := game.PlayOf(st.Plays, f.Id)
					play := prev
					if f.Phase.Tag == protocol.PhaseKindWorking && f.Phase.Working != nil {
						if wasWorking {
							play = game.PlayedDoing(prev, f.At, f.Phase.Working.Doing.Action, f.Phase.Working.Doing.Label)
						} else {
							play = game.PlayedRun(prev, f.At)
						}
					}
					(*st.Plays)[f.Id] = play
				},
				OnSessionUpsert: func(st *protocol.SpaceState, f *protocol.FactSessionChanged, existed bool) {
					var play protocol.SessionPlay
					if existed {
						play = game.PlayOf(st.Plays, f.Session.Id)
					} else {
						others := make([]*protocol.Session, len(st.Sessions))
						for j := range st.Sessions {
							others[j] = &st.Sessions[j]
						}
						station := game.FreeStation(st.Plays, others, core.FarmOf(f.Session), nil)
						play = game.EmptyPlay()
						play.Station = station
					}
					if st.Plays == nil {
						m := map[string]protocol.SessionPlay{}
						st.Plays = &m
					}
					(*st.Plays)[f.Session.Id] = play
				},
				OnStation: game.Stationed,
				EffectsOf: game.GameEffectsOf,
			}

			for i, fRaw := range folds {
				fold := fRaw.(map[string]any)
				factBytes, err := json.Marshal(fold["fact"])
				if err != nil {
					t.Fatalf("marshal fact %d: %v", i, err)
				}
				var fact protocol.Fact
				if err := json.Unmarshal(factBytes, &fact); err != nil {
					t.Fatalf("unmarshal fact %d: %v", i, err)
				}
				// Deep-clone before state via JSON to guarantee zero aliasing
				beforeBytes, _ := json.Marshal(&state)
				var before protocol.SpaceState
				_ = json.Unmarshal(beforeBytes, &before)

				changed := core.ReduceWith(&state, &fact, farmHooks) != 0
				var effects []protocol.GameEffect
				if changed {
					effects = game.GameEffectsOf(&before, &fact)
				}
				if effects == nil {
					effects = []protocol.GameEffect{}
				}
				if changed {
					seq++
					allEffects = append(allEffects, effects...)
				}

				factKind := fmt.Sprint(fold["fact"].(map[string]any)["type"])
				diffJSON(fmt.Sprintf("fact %d (%s) changed", i, factKind), fold["changed"], changed, &problems)
				diffJSON(fmt.Sprintf("fact %d (%s) effects", i, factKind), fold["effects"], mustMarshalValue(t, effects), &problems)
				diffJSON(fmt.Sprintf("fact %d (%s) state", i, factKind), fold["state"], mustMarshalValue(t, &state), &problems)
			}

			if allEffects == nil {
				allEffects = []protocol.GameEffect{}
			}
			var farmProgress *protocol.Progress
			if state.Progress != nil {
				cp := core.CloneProgress(*state.Progress)
				farmProgress = &cp
			}
			bundle := protocol.SliceBundle{
				Seq:      seq,
				Board:    core.BoardSliceOf(&state, seq),
				Sessions: core.SessionsSliceOf(&state, seq),
				Collab:   core.CollabSliceOf(&state, seq),
				Inbox:    core.InboxSliceOf(&state, seq),
				Ops:      core.OpsSliceOf(&state, seq),
				Farm: protocol.FarmFrame{
					Seq:      seq,
					View:     game.ViewOfState(&state),
					Progress: farmProgress,
					Effects:  allEffects,
				},
			}
			bundleAny := mustMarshalValue(t, &bundle)

			wantFrame := goldenObj["frame"]
			for _, fp := range frameParts {
				wantVal, wantOk := jsonPointerLookup(wantFrame, fp.wantPtr)
				if !wantOk {
					wantVal = nil
				}
				gotVal, gotOk := jsonPointerLookup(bundleAny, fp.gotPtr)
				if !gotOk || (fp.optional && gotVal == nil) {
					gotVal = nil
				}
				diffJSON(fp.wantPtr, wantVal, gotVal, &problems)
			}

			// Verify farm view + achievements standings
			gotView := bundleAny.(map[string]any)["farm"].(map[string]any)["view"].(map[string]any)
			standings := game.StandingsOf(state.Progress)
			if standings == nil {
				standings = []game.AchievementStanding{}
			}
			gotView["achievements"] = mustMarshalValue(t, standings)
			wantView := wantFrame.(map[string]any)["view"]
			diffJSON("view", wantView, gotView, &problems)

			if len(problems) > 0 {
				limit := min(len(problems), 20)
				t.Fatalf("%s: %d differences (showing first %d):\n%s", name, len(problems), limit, strings.Join(problems[:limit], "\n"))
			}
		})
	}
}
