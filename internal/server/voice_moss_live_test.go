package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	mediavoice "vibevalley.dev/vibevalley/internal/media/voice"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/servertest"
	"vibevalley.dev/vibevalley/pkg/computer"
	"vibevalley.dev/vibevalley/pkg/voiceio"
)

type noopVoiceAudioLease struct{}

func (noopVoiceAudioLease) Release() {}

type stubVoiceAudioHost struct {
	mu        sync.Mutex
	completed uint64
}

func (s *stubVoiceAudioHost) ReserveOutput() (mediavoice.AudioLease, error)  { return noopVoiceAudioLease{}, nil }
func (s *stubVoiceAudioHost) ReserveCapture() (mediavoice.AudioLease, error) { return noopVoiceAudioLease{}, nil }
func (s *stubVoiceAudioHost) ReserveForCall() (mediavoice.AudioLease, error) { return noopVoiceAudioLease{}, nil }
func (s *stubVoiceAudioHost) OutputReserved() bool                           { return false }
func (s *stubVoiceAudioHost) CaptureReserved() bool                          { return false }
func (s *stubVoiceAudioHost) StartPCM(voiceio.PcmFormat) error               { return nil }
func (s *stubVoiceAudioHost) StartCallDuplex(voiceio.PcmFormat) error        { return nil }
func (s *stubVoiceAudioHost) AppendBytes(pcm []byte) error {
	s.mu.Lock()
	s.completed += uint64(len(pcm) / 2)
	s.mu.Unlock()
	return nil
}
func (s *stubVoiceAudioHost) QueuedSeconds() float64 { return 0 }
func (s *stubVoiceAudioHost) CompletedFrames() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.completed
}
func (s *stubVoiceAudioHost) StopOutput()          {}
func (s *stubVoiceAudioHost) CaptureStart() error  { return nil }
func (s *stubVoiceAudioHost) CaptureRead() ([]byte, error) {
	time.Sleep(20 * time.Millisecond)
	return make([]byte, 640), nil
}
func (s *stubVoiceAudioHost) CaptureStop() {}

func TestMossLiveDualBrainFastToolsImageCaptureDelegationAndEmergencyStop(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	mediavoice.InstallAudioHost(&stubVoiceAudioHost{})

	var (
		receivedMu         sync.Mutex
		gotImageItem       bool
		gotScreenCtxOutput string
		gotDelegationDone  string
		gotStopToolOutput  string
		gotSessionClose    bool
	)
	doneCh := make(chan struct{}, 1)

	wsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		conn.SetReadLimit(4 * 1024 * 1024)
		defer conn.Close(websocket.StatusNormalClosure, "")

		readText := func() (string, map[string]any, bool) {
			for {
				typ, data, err := conn.Read(r.Context())
				if err != nil {
					return "", nil, false
				}
				if typ != websocket.MessageText {
					continue
				}
				var m map[string]any
				_ = json.Unmarshal(data, &m)
				act, _ := m["action"].(string)
				return act, m, true
			}
		}

		// 1. Handshake: attach_session -> change_voice -> session.update -> media.configure -> media.mode + mic_state.
		act, _, ok := readText()
		if !ok || act != "attach_session" {
			return
		}
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"action":"session_attached","data":{"session_id":"sess-e2e-1","memory_scope":"session","delegation":"client"}}`))

		for {
			act, _, ok = readText()
			if !ok {
				return
			}
			switch act {
			case "change_voice":
				_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"action":"voice_changed","data":{"name":"6c3152b1-1d4f-4e49-ade3-09f447712fec"}}`))
			case "session.update":
				_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"action":"session.updated","data":{"error":""}}`))
			case "media.configure":
				_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"action":"media.configured","data":{"profile":"standard","output_audio":{"format":"pcm16","sample_rate":48000},"playback":"client"}}`))
			case "mic_state":
				goto liveReady
			}
		}

	liveReady:
		// 2. Trigger fast tool get_screen_context + capture_screen_for_voice + slow-brain delegation + emergency stop!
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"action":"response.function_call_arguments.done","data":{"call_id":"c-ctx","name":"get_screen_context","arguments":"{}"}}`))
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"action":"response.function_call_arguments.done","data":{"call_id":"c-shot","name":"capture_screen_for_voice","arguments":"{\"question\":\"检查弹窗报错\"}"}}`))
		_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"action":"session.delegation.created","data":{"delegation":{"id":"del-459","target":"client"},"objective":"在浏览器打开 459 号 PR 检查 CI 状态","purpose":"task","context":[{"role":"user","content":"帮我看下 459 号 PR 过了没"}]}}`))

		for {
			act, m, ok := readText()
			if !ok {
				return
			}
			switch act {
			case "conversation.item.create":
				item, _ := m["item"].(map[string]any)
				itemType, _ := item["type"].(string)
				if itemType == "message" {
					rawBytes, _ := json.Marshal(item)
					if strings.Contains(string(rawBytes), `"input_image"`) {
						receivedMu.Lock()
						gotImageItem = true
						receivedMu.Unlock()
					}
					_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"action":"conversation.item.created","data":{"item":{"id":"vv_cap_1","type":"message"}}}`))
				} else if itemType == "function_call_output" {
					cid, _ := item["call_id"].(string)
					outStr, _ := item["output"].(string)
					receivedMu.Lock()
					if cid == "c-ctx" {
						gotScreenCtxOutput = outStr
					} else if cid == "c-stop" {
						gotStopToolOutput = outStr
					}
					receivedMu.Unlock()
					_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"action":"conversation.item.created","data":{"item":{"id":"item_out","type":"function_call_output","call_id":"`+cid+`"}}}`))
				}
			case "session.commentary.append":
				status, _ := m["status"].(string)
				content, _ := m["content"].(string)
				if status == "completed" {
					receivedMu.Lock()
					gotDelegationDone = content
					receivedMu.Unlock()
					// After delegation finishes, trigger voice emergency stop!
					_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"action":"response.function_call_arguments.done","data":{"call_id":"c-stop","name":"computer_emergency_stop","arguments":"{\"reason\":\"用户喊停\"}"}}`))
				}
			case "response.create":
				resp, _ := m["response"].(map[string]any)
				if cids, _ := resp["call_ids"].([]any); len(cids) == 1 && cids[0] == "c-stop" {
					receivedMu.Lock()
					ready := gotImageItem && gotScreenCtxOutput != "" && gotDelegationDone != "" && gotStopToolOutput != ""
					receivedMu.Unlock()
					if ready {
						select {
						case doneCh <- struct{}{}:
						default:
						}
					}
				} else if cids, _ := resp["call_ids"].([]any); len(cids) == 1 && cids[0] == "c-shot" {
					receivedMu.Lock()
					ready := gotImageItem && gotScreenCtxOutput != "" && gotDelegationDone != "" && gotStopToolOutput != ""
					receivedMu.Unlock()
					if ready {
						select {
						case doneCh <- struct{}{}:
						default:
						}
					}
				}
			case "session.close":
				receivedMu.Lock()
				gotSessionClose = true
				receivedMu.Unlock()
				_ = conn.Write(r.Context(), websocket.MessageText, []byte(`{"action":"session.closed","data":{"session_id":"sess-e2e-1","usage":{"audio_duration_ms":850,"video_duration_ms":0,"web_search_count":0}}}`))
				return
			}
		}
	}))
	defer wsSrv.Close()

	wsBase := "ws" + strings.TrimPrefix(wsSrv.URL, "http") + "/v1/realtime"
	home := t.TempDir()
	compDrv := &testComputerDriver{front: "VibeValley (dev.vibevalley.desktop)"}
	compEng := computer.NewEngine(computer.Options{
		Driver: compDrv,
		Policy: computer.Policy{RequirePermissions: true},
	})

	// Run production server wiring (FakeMode: false) pointed at our loopback MOSS-Live-1.1 server
	// with a deterministic FakeRuntime for slow-brain Vivian delegation.
	app, err := CreateAppWithOverrides(ctx, Config{
		Home:          home,
		WorkRoot:      home,
		Version:       "0.1.0-test",
		ProbeRuntimes: false,
		TickCrons:     false,
	}, TestOverrides{
		SkipHomeLock: true,
		Computer:     compEng,
		FakeRuntime:  servertest.NewFakeRuntime("459 号 PR 的全部 CI 检查均已绿灯通过。"),
	})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	// Configure loopback MOSS provider connection via provider.update.
	fakeKey := "sk-loopback-test"
	prevProv := callServerTyped[protocol.ProviderStatus](t, app, protocol.EndpointProviderGet, nil)
	_ = callServerTyped[protocol.ProviderStatus](t, app, protocol.EndpointProviderUpdate, protocol.ProviderUpdate{
		Revision: prevProv.Revision,
		Connections: []protocol.ProviderConnectionUpdate{{
			Id:      "moss",
			Name:    "MOSS",
			Adapter: protocol.ProviderConnectionAdapterMoss,
			Enabled: true,
			Key:     protocol.SetString(fakeKey),
			BaseUrl: protocol.SetString(wsBase),
		}},
		Live: &protocol.ProviderBinding{
			Connection: "moss",
			Model:      "moss-live-1.1",
		},
	})

	// Start full-duplex call with whiteboard context!
	startSt := callServerTyped[protocol.VoiceCallStatus](t, app, protocol.EndpointVoiceCallStart, protocol.VoiceCallStartInput{
		AgentId: "orchestrator",
		Context: "白板：MOSS Live 架构评审",
	})
	if startSt.State != protocol.CallStateConnecting && startSt.State != protocol.CallStateLive {
		t.Fatalf("unexpected start state: %+v", startSt)
	}

	select {
	case <-doneCh:
	case <-ctx.Done():
		t.Fatal("timed out waiting for fast tools, input_image screenshot, delegation, and emergency stop")
	}

	receivedMu.Lock()
	imgOK := gotImageItem
	ctxOut := gotScreenCtxOutput
	delOut := gotDelegationDone
	stopOut := gotStopToolOutput
	receivedMu.Unlock()

	if !imgOK {
		t.Fatal("expected capture_screen_for_voice to inject conversation.item.create with input_image")
	}
	if !strings.Contains(ctxOut, "白板：MOSS Live 架构评审") {
		t.Fatalf("expected get_screen_context to carry workbench context, got %s", ctxOut)
	}
	if !strings.Contains(delOut, "459 号 PR") {
		t.Fatalf("expected Vivian delegation completion commentary, got %q", delOut)
	}
	if !strings.Contains(stopOut, `"killSwitchTripped":true`) {
		t.Fatalf("expected computer_emergency_stop output, got %s", stopOut)
	}

	// Verify InboxSlice projects BOTH live VoiceCall and tripped ComputerTakeover!
	app.store.Feed.FlushSync(ctx, protocol.SliceMaskInbox)
	inbox := app.store.Feed.Inbox().Load()
	if inbox == nil || inbox.Data.VoiceCall == nil || inbox.Data.VoiceCall.State != protocol.CallStateLive {
		t.Fatalf("expected InboxSlice.VoiceCall live, got %+v", inbox)
	}
	if inbox.Data.ComputerTakeover == nil || !inbox.Data.ComputerTakeover.Tripped {
		t.Fatalf("expected InboxSlice.ComputerTakeover.Tripped=true after voice emergency stop, got %+v", inbox.Data.ComputerTakeover)
	}

	// Mute and then cleanly stop call -> verify session.close sent!
	muteSt := callServerTyped[protocol.VoiceCallStatus](t, app, protocol.EndpointVoiceCallMute, protocol.VoiceCallMuteInput{Muted: true})
	if !muteSt.Muted {
		t.Fatalf("expected muted=true, got %+v", muteSt)
	}
	stopSt := callServerTyped[protocol.VoiceCallStatus](t, app, protocol.EndpointVoiceCallStop, protocol.VoiceCallStopInput{Reason: "user hangup"})
	if stopSt.State != protocol.CallStateIdle {
		t.Fatalf("expected idle state after stop, got %+v", stopSt)
	}

	// Allow async session.close frame a brief moment to flush on loopback socket.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		receivedMu.Lock()
		closed := gotSessionClose
		receivedMu.Unlock()
		if closed {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	receivedMu.Lock()
	closedOK := gotSessionClose
	receivedMu.Unlock()
	if !closedOK {
		t.Fatal("expected graceful session.close frame on voice.call.stop")
	}
}
