package media

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"strings"
	"testing"
	"time"
)

func TestMossLive11ControlsStandbyImageAndCloseReceipt(t *testing.T) {
	if _, _, err := NewSession(CallSetup(DefaultLiveModel).WithReplyLanguage("zh-CN")); err == nil {
		t.Fatal("expected zh-CN reply_language to be rejected per MOSS-Live-1.1 spec")
	}

	setup := CallSetup(DefaultLiveModel).
		WithClientDelegation().
		WithReplyLanguage("zh").
		WithScenario(ScenarioCautious, "桌面自动操作期间过滤敲击噪声").
		WithIdleStandby(20, &WakePolicy{Type: WakePolicySpeech}).
		WithAudioProfile(AudioProfileStandard)

	if got := setup.URL(); got != "wss://api.mosi.cn/v1/realtime?model=moss-live-1.1" {
		t.Fatalf("setup.URL() = %q", got)
	}

	s, _, err := NewSession(setup)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	out := feedJSON(t, s, `{"action":"session_attached","data":{"session_id":"s-11","memory_scope":"session","delegation":"client"}}`)
	sf := sentFrames(out)
	if len(sf) != 1 || !strings.Contains(sf[0], `"reply_language":"zh"`) || !strings.Contains(sf[0], `"preset":"cautious"`) || !strings.Contains(sf[0], `"idle_timeout_s":20`) {
		t.Fatalf("unexpected session.update payload: %v", sf)
	}
	out = feedJSON(t, s, `{"action":"session.updated","data":{"error":"","reply_language":"zh"}}`)
	sf = sentFrames(out)
	if len(sf) != 1 || strings.Contains(sf[0], `"input_audio":{"format":"pcm16","sample_rate"`) || !strings.Contains(sf[0], `"profile":"standard"`) {
		t.Fatalf("unexpected media.configure payload: %v", sf)
	}
	feedJSON(t, s, `{"action":"media.configured","data":{"profile":"standard","output_audio":{"format":"pcm16","sample_rate":48000},"playback":"client"}}`)

	// Standby pause / resume lifecycle.
	paused := feedJSON(t, s, `{"action":"session.paused","data":{"reason":"idle_timeout","idle_timeout_s":20,"wake_policy":{"type":"speech"}}}`)
	if !s.IsPaused() || len(paused) != 1 || paused[0].Kind != EffectPaused {
		t.Fatalf("expected paused session, got %+v", paused)
	}
	resumed := feedJSON(t, s, `{"action":"session.resumed","data":{"reason":"speech","paused_ms":4200}}`)
	if s.IsPaused() || len(resumed) != 1 || resumed[0].Kind != EffectResumed || resumed[0].PausedMs != 4200 {
		t.Fatalf("expected resumed session, got %+v", resumed)
	}

	// Zero-encoder screenshot injection + speech response.
	imgFrame, err := s.CreateUserImageMessage("usr_img_1", "请描述当前画面", "data:image/jpeg;base64,/9j/4AAQ")
	if err != nil {
		t.Fatalf("CreateUserImageMessage: %v", err)
	}
	assertJSONEqual(t, imgFrame.ToJSON(), `{"action":"conversation.item.create","item":{"type":"message","id":"usr_img_1","role":"user","content":[{"type":"input_text","text":"请描述当前画面"},{"type":"input_image","image_url":"data:image/jpeg;base64,/9j/4AAQ"}]}}`)

	speechFrame, err := s.CreateSpeechResponse("ev-confirm-1", "准备点击终端窗口，请确认", true)
	if err != nil {
		t.Fatalf("CreateSpeechResponse: %v", err)
	}
	assertJSONEqual(t, speechFrame.ToJSON(), `{"action":"response.create","event_id":"ev-confirm-1","response":{"speech":"准备点击终端窗口，请确认","interrupt":true}}`)

	// input.completed + session.close -> session.closed billing usage receipt.
	ic := feedJSON(t, s, `{"action":"input.completed","data":{"outcome":"response","run_id":"r-9"}}`)
	if len(ic) != 1 || ic[0].Kind != EffectInputCompleted || ic[0].Outcome != "response" || ic[0].RunID != "r-9" {
		t.Fatalf("unexpected input.completed effect: %+v", ic)
	}
	assertJSONEqual(t, s.CloseSession().ToJSON(), `{"action":"session.close"}`)

	closedEff := feedJSON(t, s, `{"action":"session.closed","data":{"session_id":"s-11","usage":{"audio_duration_ms":1234,"video_duration_ms":0,"web_search_count":1}}}`)
	if s.IsLive() || len(closedEff) != 1 || closedEff[0].Kind != EffectClosed || closedEff[0].Usage == nil || closedEff[0].Usage.AudioDurationMs != 1234 {
		t.Fatalf("unexpected session.closed effect: %+v", closedEff)
	}
}

func TestLiveCloudMoss11HandshakeDelegationAndImageTurn(t *testing.T) {
	apiKey := strings.TrimSpace(os.Getenv("VV_LIVE_MOSS_TEST_KEY"))
	if apiKey == "" {
		t.Skip("VV_LIVE_MOSS_TEST_KEY not set; skipping live cloud MOSS-Live-1.1 probe")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	// 1. Verify ProbeAPIKey (used by voice.moss.verify).
	probedID, err := ProbeAPIKey(ctx, LiveURL, DefaultLiveModel, apiKey)
	if err != nil {
		t.Fatalf("ProbeAPIKey failed: %v", err)
	}
	if probedID == "" {
		t.Fatal("ProbeAPIKey returned empty session_id")
	}

	// 2. Verify full production CallSetup with delegation: {"type":"client"}, sync fast tools,
	//    cautious scenario, reply_language="zh", input_image screenshot injection, and session.close!
	setup, err := CallSetup(DefaultLiveModel).
		WithVoice(DefaultVoiceID).
		WithClientDelegation().
		WithPersona("小谷", "你是 VibeValley 实时语音助手").
		WithReplyLanguage("zh").
		WithScenario(ScenarioNormal, "桌面开发协作").
		WithTimeZone("Asia/Shanghai").
		WithAudioProfile(AudioProfileStandard).
		WithReadOnlySyncTool("get_screen_context", "获取当前前台窗口与浏览器标签上下文", json.RawMessage(`{"type":"object","properties":{}}`))
	if err != nil {
		t.Fatalf("build setup: %v", err)
	}

	sess, first, err := NewSession(setup)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	writer, reader, err := Connect(ctx, setup.URL(), apiKey)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	defer writer.Close()

	if err := writer.Send(ctx, first); err != nil {
		t.Fatalf("Send attach_session: %v", err)
	}

	ready := false
	for !ready {
		inc, rErr := reader.Recv(ctx)
		if rErr != nil {
			t.Fatalf("Recv during setup: %v", rErr)
		}
		if inc.Kind == IncomingClosed {
			t.Fatalf("closed during setup: %+v", inc.Closed)
		}
		if inc.Kind != IncomingText {
			continue
		}
		effs, sErr := sess.OnText(inc.Text)
		if sErr != nil {
			t.Fatalf("OnText(%s): %v", inc.Text, sErr)
		}
		for _, eff := range effs {
			switch eff.Kind {
			case EffectSend:
				if err := writer.Send(ctx, eff.Frame); err != nil {
					t.Fatalf("Send setup frame: %v", err)
				}
			case EffectReady:
				ready = true
			}
		}
	}

	// 3. Inject a 256x256 solid-color JPEG via conversation.item.create (input_image), wait for
	//    conversation.item.created, and trigger response.create!
	img := image.NewRGBA(image.Rect(0, 0, 256, 256))
	for y := 0; y < 256; y++ {
		for x := 0; x < 256; x++ {
			img.Set(x, y, color.RGBA{R: 34, G: 139, B: 34, A: 255})
		}
	}
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	dataURL := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(jpgBuf.Bytes())
	imgFrame, err := sess.CreateUserImageMessage("vv_screen_1", "我已经上传了一张纯绿色色块截图，请用三个字以内回答是什么颜色。", dataURL)
	if err != nil {
		t.Fatalf("CreateUserImageMessage: %v", err)
	}
	if err := writer.Send(ctx, imgFrame); err != nil {
		t.Fatalf("Send input_image: %v", err)
	}

	// Wait for conversation.item.created before requesting response.create.
	for {
		inc, rErr := reader.Recv(ctx)
		if rErr != nil {
			t.Fatalf("Recv waiting for item.created: %v", rErr)
		}
		if inc.Kind == IncomingText {
			t.Logf("wire(pre)<- %s", inc.Text)
			_, _ = sess.OnText(inc.Text)
			if strings.Contains(inc.Text, `"action":"conversation.item.created"`) {
				break
			}
		}
	}

	// Allow the cloud TTS/vision worker ~600ms after session_attached to finish binding before app-initiated response.create.
	for range 30 {
		for _, tagged := range sess.PushMic(make([]byte, 640)) {
			_ = writer.SendBinary(ctx, tagged)
		}
		time.Sleep(20 * time.Millisecond)
	}

	respFrame, err := sess.CreateInstructedResponse("img-check-1", "这张图片是什么颜色？", false)
	if err != nil {
		t.Fatalf("CreateInstructedResponse: %v", err)
	}
	if err := writer.Send(ctx, respFrame); err != nil {
		t.Fatalf("Send response.create: %v", err)
	}

	var gotTranscript string
	var gotAudioBytes int
	var played time.Duration
	turnEnded := false
	for !turnEnded {
		inc, rErr := reader.Recv(ctx)
		if rErr != nil {
			t.Fatalf("Recv during image turn (transcript=%q audio=%d): %v", gotTranscript, gotAudioBytes, rErr)
		}
		switch inc.Kind {
		case IncomingText:
			t.Logf("wire<- %s", inc.Text)
			effs, sErr := sess.OnText(inc.Text)
			if sErr != nil {
				t.Fatalf("OnText(%s): %v", inc.Text, sErr)
			}
			for _, eff := range effs {
				switch eff.Kind {
				case EffectSend:
					_ = writer.Send(ctx, eff.Frame)
				case EffectOutputTranscript:
					if eff.IsFinal || strings.TrimSpace(eff.Text) != "" {
						gotTranscript = eff.Text
					}
				case EffectResponseEnded:
					if gotAudioBytes == 0 {
						t.Fatalf("response ended without audio: %s", inc.Text)
					}
					turnEnded = true
				case EffectWarning:
					t.Fatalf("server returned error frame: code=%s msg=%s", eff.Code, eff.Message)
				}
			}
		case IncomingAudio:
			effs, sErr := sess.OnBinary(inc.Audio)
			if sErr != nil {
				t.Fatalf("OnBinary: %v", sErr)
			}
			for _, eff := range effs {
				if eff.Kind == EffectPlay {
					gotAudioBytes += len(eff.Audio)
					played += eff.Length
					for _, rec := range sess.OnPlayed(played) {
						_ = writer.Send(ctx, rec)
					}
				}
			}
		case IncomingClosed:
			t.Fatalf("unexpected close during image turn: %+v", inc.Closed)
		}
	}

	// 4. Graceful hangup via session.close -> verify session.closed usage receipt!
	if err := writer.Send(ctx, sess.CloseSession()); err != nil {
		t.Fatalf("Send session.close: %v", err)
	}
	var gotUsage *SessionUsage
	drainCtx, cancelDrain := context.WithTimeout(ctx, 5*time.Second)
	defer cancelDrain()
	for gotUsage == nil {
		inc, rErr := reader.Recv(drainCtx)
		if rErr != nil || inc.Kind == IncomingClosed {
			break
		}
		if inc.Kind == IncomingText {
			effs, _ := sess.OnText(inc.Text)
			for _, eff := range effs {
				if eff.Kind == EffectClosed {
					gotUsage = eff.Usage
				}
			}
		}
	}
	if gotUsage == nil {
		t.Fatal("did not receive session.closed usage receipt within 5s")
	}
	t.Logf("LIVE CLOUD MOSS-Live-1.1 OK: session_id=%s transcript=%q audio_bytes=%d usage=%+v",
		sess.SessionID(), gotTranscript, gotAudioBytes, *gotUsage)
}
