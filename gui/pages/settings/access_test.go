package settings

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
)

type remoteFixture struct {
	*settingsMockTransport
	status protocol.RemoteStatus
	pair   protocol.RemotePairCode
	refuse bool
}

func (r *remoteFixture) Call(ctx context.Context, op string, data json.RawMessage) (bridge.CallReply, error) {
	var value any
	switch op {
	case protocol.OpRemoteStatus.Op():
		value = r.status
	case protocol.OpRemoteEnable.Op(), protocol.OpRemoteDisable.Op():
		if r.refuse {
			return bridge.CallReply{}, errors.New("denied")
		}
		r.status.Enabled = op == protocol.OpRemoteEnable.Op()
		value = r.status
	case protocol.OpRemoteDeviceRevoke.Op():
		if r.refuse {
			return bridge.CallReply{}, errors.New("denied")
		}
		r.status.Devices = nil
	case protocol.OpRemotePairCreate.Op():
		value = r.pair
	default:
		return r.settingsMockTransport.Call(ctx, op, data)
	}
	payload, err := json.Marshal(value)
	return bridge.CallReply{Payload: payload}, err
}

func accessPage(t *testing.T, tab string) (*Page, *state.App, *remoteFixture, *myui.Tester) {
	t.Helper()
	tr := &remoteFixture{settingsMockTransport: newSettingsMockTransport()}
	tr.github = protocol.GitHubStatus{Installed: true}
	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(tr); err != nil {
		t.Fatal(err)
	}
	b.SetStatus(bridge.ConnReady, "")
	s := state.NewApp(b, false)
	s.Locale = protocol.LocaleZh
	pg := New()
	s.RouteView = func(*myui.Route) { pg.Render(s) }
	s.Navigate("/settings/" + tab)
	tt := myui.NewTester(s.View, 1440, 900)
	t.Cleanup(func() { tt.Close(); pg.Close(); s.Close(); b.Close() })
	if tab == "github" {
		waitForSettingsAsync(t, tt, func() bool {
			_, ok := tt.Find("settings-github-panel")
			return ok
		})
	} else {
		tt.Frame()
		tt.Frame()
	}
	return pg, s, tr, tt
}

func accessClick(t *testing.T, tt *myui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Frame()
}

func TestSettingsConnectorDraftIsolation(t *testing.T) {
	for _, names := range [][2]string{{"feishu", "qq"}, {"qq", "feishu"}} {
		t.Run(names[0], func(t *testing.T) {
			pg, _, tr, tt := accessPage(t, "connectors")
			from, to := names[0], names[1]
			accessClick(t, tt, "connector-appid-"+from)
			tt.Type("demo")
			accessClick(t, tt, "connector-secret-"+from)
			tt.Type("sample")
			tt.Frame()
			inp, ok := tt.AccessNamed("connector-secret-" + from)
			if !ok || !inp.Password || inp.Value != "" {
				t.Fatal("connector secret was not protected")
			}
			other := pg.extra.bots[protocol.ConnectorID(to)]
			if other.appID.Peek() != "" || other.secret.Peek() != "" {
				t.Fatal("draft crossed channels")
			}
			_ = tt.Click("connector-login-" + to)
			if _, ok := tr.lastPayload(protocol.OpConnectorLogin.Op()); ok {
				t.Fatal("empty form sent a request")
			}
			accessClick(t, tt, "connector-login-"+from)
			data, ok := tr.lastPayload(protocol.OpConnectorLogin.Op())
			var req protocol.ConnectorLoginInput
			if !ok || json.Unmarshal(data, &req) != nil || req.Id != from || req.Secret == nil || *req.Secret != "sample" {
				t.Fatal("valid connector was not submitted")
			}
			assertNoReactiveIssues(t, tt)
		})
	}
}

func TestSettingsRemoteConfirmedOnly(t *testing.T) {
	pg, _, tr, tt := accessPage(t, "remote")
	if pg.remote.pair.Code != "" || len(pg.remote.status.Devices) != 0 {
		t.Fatal("new remote state must be empty")
	}
	tr.refuse = true
	accessClick(t, tt, "remote-toggle")
	if !pg.remote.retryToggle || !pg.remote.failed || pg.remote.status.Enabled || pg.remote.pair.Code != "" {
		t.Fatal("enable failure changed state")
	}
	tr.refuse = false
	accessClick(t, tt, "remote-toggle")
	if !pg.remote.status.Enabled || pg.remote.failed || pg.remote.pair.Code != "" {
		t.Fatal("enable should not issue a code")
	}
	tr.pair = protocol.RemotePairCode{Code: "SAMPLE", ExpiresAt: time.Now().Add(5 * time.Minute).UnixMilli()}
	accessClick(t, tt, "remote-create-pair")
	if pg.remote.pair.Code != tr.pair.Code || pg.remote.pair.ExpiresAt != tr.pair.ExpiresAt || !strings.Contains(strings.Join(tt.Texts(), " "), "SAMPLE") {
		t.Fatal("missing issued code or expiry")
	}
	tr.refuse = true
	accessClick(t, tt, "remote-toggle")
	if !pg.remote.retryToggle || !pg.remote.failed || !pg.remote.status.Enabled || pg.remote.pair.Code != tr.pair.Code {
		t.Fatal("disable failure changed state")
	}
	tr.refuse = false
	accessClick(t, tt, "remote-toggle")
	if pg.remote.status.Enabled || pg.remote.pair.Code != "" {
		t.Fatal("successful disable should clear code")
	}
	assertNoReactiveIssues(t, tt)
}

func TestSettingsRemoteTokenRevealAndBlur(t *testing.T) {
	pg, _, _, tt := accessPage(t, "remote")
	check := func(hidden bool) {
		t.Helper()
		info, ok := tt.AccessNamed("remote-token")
		if !ok || info.Password != hidden || hidden && info.Value != "" {
			t.Errorf("password protection expected %v, got %v found %v", hidden, info.Password, ok)
		}
	}
	accessClick(t, tt, "remote-token")
	tt.Type("input")
	tt.SetClipboard("paste")
	tt.Key(myui.Cmd, myui.KeyV)
	tt.Frame()
	if pg.RemoteTokenInput.Peek() != "inputpaste" {
		t.Fatal("typed or pasted input lost")
	}
	check(true)
	accessClick(t, tt, "remote-reveal")
	check(false)
	accessClick(t, tt, "remote-url")
	check(true)
	assertNoReactiveIssues(t, tt)
}

func TestSettingsGitHubRefreshScoped(t *testing.T) {
	pg, s, tr, tt := accessPage(t, "github")
	if !strings.Contains(strings.Join(tt.Texts(), " "), "gh auth login") {
		t.Fatal("missing login instructions")
	}
	tr.github = protocol.GitHubStatus{Installed: true, LoggedIn: true, AuthMode: protocol.GitHubAuthModeGh}
	accessClick(t, tt, "github-refresh")
	waitForSettingsAsync(t, tt, func() bool {
		_, ok := tt.Find("github-mode-gh")
		return ok
	})
	if _, ok := tt.Find("github-mode-gh"); !ok {
		t.Fatal("refresh did not reflect login")
	}
	s.Navigate("/settings/connectors")
	tt.Frame()
	tt.Frame()
	if pg.extra.connectorNotice != "" || strings.Contains(strings.Join(tt.Texts(), " "), "GitHub 状态") {
		t.Fatal("github notice escaped its page")
	}
	assertNoReactiveIssues(t, tt)
}

func TestSettingsRemoteExpiryAndRevoke(t *testing.T) {
	pg, _, tr, tt := accessPage(t, "remote")
	tr.status = protocol.RemoteStatus{Enabled: true, Devices: []protocol.RemoteDeviceSummary{{Id: "test-device", Name: "Test", Platform: protocol.RemotePlatformIos}}}
	accessClick(t, tt, "remote-refresh-status")
	tr.pair = protocol.RemotePairCode{Code: "EXPIRES", ExpiresAt: time.Now().Add(time.Minute).UnixMilli()}
	accessClick(t, tt, "remote-create-pair")
	if !strings.Contains(strings.Join(tt.Texts(), " "), tr.pair.Code) {
		t.Fatal("missing valid code")
	}
	tt.Advance(61 * time.Second)
	tt.Frame()
	if pg.remote.pair.Code != "" || strings.Contains(strings.Join(tt.Texts(), " "), tr.pair.Code) {
		t.Fatal("expired code still visible")
	}
	tr.refuse = true
	accessClick(t, tt, "remote-revoke-test-device")
	if !pg.remote.failed || len(pg.remote.status.Devices) != 1 {
		t.Fatal("revoke failure hid device")
	}
	tr.refuse = false
	accessClick(t, tt, "remote-revoke-test-device")
	if len(pg.remote.status.Devices) != 0 {
		t.Fatal("revoked device retained")
	}
	assertNoReactiveIssues(t, tt)
}
