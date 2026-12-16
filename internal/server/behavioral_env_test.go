package server

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"vibevalley.dev/vibevalley/internal/server/servertest"
	svcagent "vibevalley.dev/vibevalley/internal/server/svc/agent"
	svcchannel "vibevalley.dev/vibevalley/internal/server/svc/channel"
	svcconnector "vibevalley.dev/vibevalley/internal/server/svc/connector"
	svcissue "vibevalley.dev/vibevalley/internal/server/svc/issue"
	svcmedia "vibevalley.dev/vibevalley/internal/server/svc/media"
	svcnote "vibevalley.dev/vibevalley/internal/server/svc/note"
	svcrepo "vibevalley.dev/vibevalley/internal/server/svc/repo"
	svcsetting "vibevalley.dev/vibevalley/internal/server/svc/setting"
	"vibevalley.dev/vibevalley/pkg/core"
)

type testEnv struct {
	ctx       context.Context
	app       *App
	store     *serverEnv
	setting   *svcsetting.Service
	repo      *svcrepo.Service
	issue     *svcissue.Service
	channel   *svcchannel.Service
	connector *svcconnector.Service
	agent     *svcagent.Service
	media     *svcmedia.Service
	note      *svcnote.Service
}

func TestMain(m *testing.M) {
	sharedHome, err := os.MkdirTemp("", "vv-server-test-home-*")
	if err == nil {
		_ = os.Setenv("HOME", sharedHome)
	}
	code := m.Run()
	if sharedHome != "" {
		_ = os.RemoveAll(sharedHome)
	}
	os.Exit(code)
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	ctx := context.Background()
	home := t.TempDir()
	workRoot := filepath.Join(home, "work")

	wxMock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/ilink/bot/get_bot_qrcode":
			_, _ = w.Write([]byte(`{"qrcode":"test-qr-code","qrcode_img_content":"https://liteapp.weixin.qq.com/q/test"}`))
		case "/ilink/bot/get_qrcode_status":
			select {
			case <-r.Context().Done():
			case <-time.After(100 * time.Millisecond):
				_, _ = w.Write([]byte(`{"status":"wait"}`))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(wxMock.Close)

	app, err := CreateAppWithOverrides(ctx, Config{
		Home:     home,
		WorkRoot: workRoot,
		Version:  "0.9.0-test",
		Channel:  "dev",
		FakeMode: true,
	}, TestOverrides{
		Clock:        core.NewManualClock(1_735_000_000_000),
		FakeRuntime:  servertest.NewFakeRuntime("deterministic assistant reply 1", "deterministic assistant reply 2"),
		SkipHomeLock: true,
		ConnectorOptions: &svcconnector.ConnectorOptions{
			WeixinBaseURL: wxMock.URL,
			Moment:        50 * time.Millisecond,
			Reconnect:     50 * time.Millisecond,
		},
	})
	if err != nil {
		t.Fatalf("CreateAppWithOverrides: %v", err)
	}
	t.Cleanup(func() { _ = app.Close(ctx) })

	return &testEnv{
		ctx:       ctx,
		app:       app,
		store:     app.store,
		setting:   app.router.d.setting,
		repo:      app.router.d.repo,
		issue:     app.router.d.issue,
		channel:   app.router.d.channel,
		connector: app.router.d.connector,
		agent:     app.router.d.agent,
		media:     app.router.d.media,
		note:      app.router.d.note,
	}
}

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{R: 0x3A, G: 0x7A, B: 0x5C, A: 0xFF})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
