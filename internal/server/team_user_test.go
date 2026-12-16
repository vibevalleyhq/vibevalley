package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server"
)

func httpCallRPC(t *testing.T, ts *httptest.Server, bearer, op string, body any) (int, protocol.Envelope) {
	t.Helper()
	var payload []byte
	if body == nil {
		payload = []byte("{}")
	} else {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal %s: %v", op, err)
		}
	}
	path := "/api/v1/" + strings.ReplaceAll(op, ".", "/")
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, ts.URL+path, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("new req %s: %v", op, err)
	}
	req.Header.Set("Content-Type", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("do %s: %v", op, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s: %v", op, err)
	}
	var env protocol.Envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("unmarshal envelope %s (status=%d raw=%s): %v", op, resp.StatusCode, string(raw), err)
	}
	return resp.StatusCode, env
}

func httpGetSlice[T any](t *testing.T, ts *httptest.Server, bearer, slice string) T {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, ts.URL+"/api/v1/slice/"+slice+"?once=1", nil)
	if err != nil {
		t.Fatalf("new slice req: %v", err)
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("get slice %s: %v", slice, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get slice %s status=%d body=%s", slice, resp.StatusCode, string(raw))
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode slice %s: %v", slice, err)
	}
	return out
}

func decodeEnvData[T any](t *testing.T, env protocol.Envelope) T {
	t.Helper()
	if env.BizCode != 0 {
		t.Fatalf("expected BizCode=0, got %d (%s)", env.BizCode, env.Message)
	}
	var out T
	if err := json.Unmarshal(env.Data, &out); err != nil {
		t.Fatalf("decode data %s: %v", string(env.Data), err)
	}
	return out
}

func TestSoloModeZeroFrictionOutOfTheBox(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cfg := server.ConfigForTest(t.TempDir())
	if cfg.TeamMode {
		t.Fatalf("expected TeamMode=false by default in solo mode")
	}
	app, err := server.CreateAppWithOverrides(ctx, cfg, server.TestOverrides{SkipHomeLock: true})
	if err != nil {
		t.Fatalf("CreateApp: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	localTok := "vv_loc_solo_test_token"
	ts := httptest.NewServer(app.Handler(localTok))
	defer ts.Close()

	// 1. auth.status reports solo mode, zero bootstrap required.
	code, env := httpCallRPC(t, ts, "", "auth.status", nil)
	if code != http.StatusOK {
		t.Fatalf("auth.status HTTP %d: %+v", code, env)
	}
	st := decodeEnvData[protocol.AuthStatus](t, env)
	if st.TeamMode || st.NeedsBootstrap {
		t.Fatalf("expected solo mode with needsBootstrap=false, got %+v", st)
	}

	// 2. Immediate work as user:self with zero login/bootstrap ceremony.
	code, env = httpCallRPC(t, ts, localTok, "remote.whoami", nil)
	if code != http.StatusOK {
		t.Fatalf("remote.whoami HTTP %d: %+v", code, env)
	}
	who := decodeEnvData[protocol.RemoteWhoami](t, env)
	if who.TeamMode || who.User == nil || who.User.Id != "self" || who.User.Role != protocol.UserRoleOwner {
		t.Fatalf("unexpected solo whoami: %+v", who)
	}

	code, env = httpCallRPC(t, ts, localTok, "channel.message.send", protocol.SayRequest{
		Id:   "general",
		Text: "hello solo",
	})
	if code != http.StatusOK || env.BizCode != 0 {
		t.Fatalf("channel.message.send HTTP %d: %+v", code, env)
	}
	code, env = httpCallRPC(t, ts, localTok, "channel.message.list", protocol.ChannelMessageListInput{Id: "general"})
	if code != http.StatusOK {
		t.Fatalf("channel.message.list HTTP %d: %+v", code, env)
	}
	msgs := decodeEnvData[[]protocol.ChatMessage](t, env)
	if len(msgs) != 1 || msgs[0].From != "user:self" {
		t.Fatalf("expected 1 solo message from user:self, got %+v", msgs)
	}
}

func TestTeamModeUsersRBACPrivateChannelsDMsAndPerUserCollab(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cfg := server.ConfigForTest(t.TempDir())
	cfg.TeamMode = true
	app, err := server.CreateAppWithOverrides(ctx, cfg, server.TestOverrides{SkipHomeLock: true})
	if err != nil {
		t.Fatalf("CreateApp team: %v", err)
	}
	defer func() { _ = app.Close(ctx) }()

	ts := httptest.NewServer(app.Handler("vv_loc_unused"))
	defer ts.Close()

	// 1. Unauthenticated auth.status reports teamMode=true, needsBootstrap=true; issue.list fails closed.
	code, env := httpCallRPC(t, ts, "", "auth.status", nil)
	if code != http.StatusOK {
		t.Fatalf("auth.status HTTP %d", code)
	}
	st := decodeEnvData[protocol.AuthStatus](t, env)
	if !st.TeamMode || !st.NeedsBootstrap {
		t.Fatalf("expected teamMode=true needsBootstrap=true, got %+v", st)
	}
	if unauthCode, _ := httpCallRPC(t, ts, "", "issue.list", nil); unauthCode != http.StatusForbidden && unauthCode != http.StatusUnauthorized {
		t.Fatalf("expected unauthenticated issue.list to fail closed, got HTTP %d", unauthCode)
	}

	// 2. Bootstrap initial Team Owner @alice; second bootstrap rejected.
	code, env = httpCallRPC(t, ts, "", "auth.bootstrap", protocol.AuthBootstrapRequest{
		Handle:      "alice",
		DisplayName: "Alice",
		Password:    "alice-secret-123",
	})
	if code != http.StatusOK {
		t.Fatalf("auth.bootstrap HTTP %d: %+v", code, env)
	}
	aliceLogin := decodeEnvData[protocol.AuthLoginResult](t, env)
	if aliceLogin.User.Role != protocol.UserRoleOwner || !strings.HasPrefix(aliceLogin.Token, "vv_ses_") {
		t.Fatalf("unexpected alice bootstrap result: %+v", aliceLogin)
	}
	if code2, _ := httpCallRPC(t, ts, "", "auth.bootstrap", protocol.AuthBootstrapRequest{
		Handle: "eve", DisplayName: "Eve", Password: "eve-secret-123",
	}); code2 != http.StatusForbidden {
		t.Fatalf("expected second bootstrap to return 403, got %d", code2)
	}

	// 3. @alice creates 2 single-use member invites; @bob and @charlie register.
	maxOne := int64(1)
	_, env = httpCallRPC(t, ts, aliceLogin.Token, "user.invite.create", protocol.UserInviteCreateRequest{MaxUses: &maxOne})
	invBob := decodeEnvData[protocol.UserInviteSummary](t, env)
	_, env = httpCallRPC(t, ts, aliceLogin.Token, "user.invite.create", protocol.UserInviteCreateRequest{MaxUses: &maxOne})
	invCharlie := decodeEnvData[protocol.UserInviteSummary](t, env)

	code, env = httpCallRPC(t, ts, "", "auth.register", protocol.AuthRegisterRequest{
		InviteCode: invBob.Code, Handle: "bob", DisplayName: "Bob", Password: "bob-secret-123",
	})
	if code != http.StatusOK {
		t.Fatalf("register bob HTTP %d: %+v", code, env)
	}
	bobLogin := decodeEnvData[protocol.AuthLoginResult](t, env)
	if bobLogin.User.Role != protocol.UserRoleMember {
		t.Fatalf("expected bob role=member, got %s", bobLogin.User.Role)
	}
	// Exhausted invite rejected.
	if reuseCode, _ := httpCallRPC(t, ts, "", "auth.register", protocol.AuthRegisterRequest{
		InviteCode: invBob.Code, Handle: "mallory", DisplayName: "Mallory", Password: "mallory-secret-123",
	}); reuseCode != http.StatusUnauthorized {
		t.Fatalf("expected exhausted invite 401, got %d", reuseCode)
	}

	_, env = httpCallRPC(t, ts, "", "auth.register", protocol.AuthRegisterRequest{
		InviteCode: invCharlie.Code, Handle: "charlie", DisplayName: "Charlie", Password: "charlie-secret-123",
	})
	charlieLogin := decodeEnvData[protocol.AuthLoginResult](t, env)

	// 4. @bob creates a message in #general (attributed to Bob) and is denied admin ops.
	code, env = httpCallRPC(t, ts, bobLogin.Token, "channel.message.send", protocol.SayRequest{
		Id:   "general",
		Text: "hello from bob",
	})
	if code != http.StatusOK || env.BizCode != 0 {
		t.Fatalf("bob send #general HTTP %d: %+v", code, env)
	}
	_, env = httpCallRPC(t, ts, bobLogin.Token, "channel.message.list", protocol.ChannelMessageListInput{Id: "general"})
	genMsgs := decodeEnvData[[]protocol.ChatMessage](t, env)
	if len(genMsgs) != 1 || genMsgs[0].From != "user:"+bobLogin.User.Id || genMsgs[0].Name != "Bob" {
		t.Fatalf("expected message from Bob (%s), got %+v", bobLogin.User.Id, genMsgs)
	}
	for _, adminOp := range []string{"user.invite.create", "user.create", "setting.update"} {
		if fCode, fEnv := httpCallRPC(t, ts, bobLogin.Token, adminOp, map[string]any{}); fCode != http.StatusForbidden || fEnv.BizCode != uint32(protocol.BizCodeForbidden) {
			t.Fatalf("expected member %s to be forbidden (403), got HTTP %d biz=%d", adminOp, fCode, fEnv.BizCode)
		}
	}

	// 5. @alice creates private channel #leaders with @bob; @charlie cannot see, read, or search it.
	privVis := protocol.ChannelVisibilityPrivate
	code, env = httpCallRPC(t, ts, aliceLogin.Token, "channel.create", protocol.ChannelRequest{
		Name:       "leaders",
		Visibility: &privVis,
		Members:    []string{"@bob"},
	})
	if code != http.StatusOK {
		t.Fatalf("create private channel HTTP %d: %+v", code, env)
	}
	privID := decodeEnvData[string](t, env)
	_, _ = httpCallRPC(t, ts, aliceLogin.Token, "channel.message.send", protocol.SayRequest{
		Id:   privID,
		Text: "topsecret-roadmap-xyz",
	})

	// @bob can read #leaders; @charlie gets 403 and 0 search hits.
	if bCode, _ := httpCallRPC(t, ts, bobLogin.Token, "channel.message.list", protocol.ChannelMessageListInput{Id: privID}); bCode != http.StatusOK {
		t.Fatalf("expected bob to read private channel, got HTTP %d", bCode)
	}
	if cCode, _ := httpCallRPC(t, ts, charlieLogin.Token, "channel.message.list", protocol.ChannelMessageListInput{Id: privID}); cCode != http.StatusForbidden {
		t.Fatalf("expected charlie to be denied private channel, got HTTP %d", cCode)
	}
	_, env = httpCallRPC(t, ts, charlieLogin.Token, "channel.message.search", protocol.MessageSearch{Text: "topsecret-roadmap-xyz"})
	hits := decodeEnvData[[]protocol.MessageHit](t, env)
	if len(hits) != 0 {
		t.Fatalf("expected charlie search to filter out private channel messages, got %d hits", len(hits))
	}

	// 6. Member-to-member DM between @alice and @bob is invisible to @charlie.
	peerBob := "@bob"
	code, env = httpCallRPC(t, ts, aliceLogin.Token, "channel.direct.create", protocol.ChannelDirectCreateInput{Peer: &peerBob})
	if code != http.StatusOK {
		t.Fatalf("direct.create HTTP %d: %+v", code, env)
	}
	dmID := decodeEnvData[string](t, env)
	if bCode, _ := httpCallRPC(t, ts, bobLogin.Token, "channel.message.send", protocol.SayRequest{Id: dmID, Text: "hey alice"}); bCode != http.StatusOK {
		t.Fatalf("expected bob to send in DM, got HTTP %d", bCode)
	}
	if cCode, _ := httpCallRPC(t, ts, charlieLogin.Token, "channel.message.list", protocol.ChannelMessageListInput{Id: dmID}); cCode != http.StatusForbidden {
		t.Fatalf("expected charlie denied DM, got HTTP %d", cCode)
	}

	// 7. Per-user CollabSlice projection: private channels, DMs, Users roster, and independent unread counts.
	_, _ = httpCallRPC(t, ts, aliceLogin.Token, "channel.message.send", protocol.SayRequest{Id: "general", Text: "announcement"})
	_, _ = httpCallRPC(t, ts, bobLogin.Token, protocol.EndpointChannelMarkRead.Op(), protocol.ChannelMarkReadInput{Id: "general", Number: 2})

	bobCollab := httpGetSlice[protocol.CollabSlice](t, ts, bobLogin.Token, "collab")
	charlieCollab := httpGetSlice[protocol.CollabSlice](t, ts, charlieLogin.Token, "collab")
	if len(bobCollab.Users) != 3 {
		t.Fatalf("expected 3 active users in CollabSlice.Users, got %d", len(bobCollab.Users))
	}
	findCh := func(s protocol.CollabSlice, id string) *protocol.Channel {
		if s.Chat == nil {
			return nil
		}
		for i := range s.Chat.Channels {
			if s.Chat.Channels[i].Id == id {
				return &s.Chat.Channels[i]
			}
		}
		return nil
	}
	if findCh(bobCollab, privID) == nil || findCh(bobCollab, dmID) == nil {
		t.Fatalf("expected bob CollabSlice to include private channel and DM")
	}
	if findCh(charlieCollab, privID) != nil || findCh(charlieCollab, dmID) != nil {
		t.Fatalf("expected charlie CollabSlice to exclude private channel and alice-bob DM")
	}
	bobGen := findCh(bobCollab, "general")
	charlieGen := findCh(charlieCollab, "general")
	if bobGen == nil || bobGen.Unread == nil || *bobGen.Unread != 0 {
		t.Fatalf("expected bob #general unread=0, got %+v", bobGen)
	}
	if charlieGen == nil || charlieGen.Unread == nil || *charlieGen.Unread == 0 {
		t.Fatalf("expected charlie #general unread>0, got %+v", charlieGen)
	}

	// 8. PAT creation + user disablement immediately invalidates both vv_ses_ and vv_pat_.
	_, env = httpCallRPC(t, ts, bobLogin.Token, "auth.token.create", protocol.UserTokenCreateRequest{Name: "bob-cli"})
	patRes := decodeEnvData[protocol.UserTokenCreateResult](t, env)
	if !strings.HasPrefix(patRes.Token, "vv_pat_") {
		t.Fatalf("expected vv_pat_ prefix, got %q", patRes.Token)
	}
	if pCode, _ := httpCallRPC(t, ts, patRes.Token, "user.me", nil); pCode != http.StatusOK {
		t.Fatalf("expected PAT user.me 200, got %d", pCode)
	}
	disabled := protocol.UserStatusDisabled
	if dCode, _ := httpCallRPC(t, ts, aliceLogin.Token, "user.update", protocol.UserUpdateRequest{
		Id: bobLogin.User.Id, Status: &disabled,
	}); dCode != http.StatusOK {
		t.Fatalf("disable bob HTTP %d", dCode)
	}
	if sCode, _ := httpCallRPC(t, ts, bobLogin.Token, "user.me", nil); sCode != http.StatusUnauthorized {
		t.Fatalf("expected disabled bob session to fail 401, got %d", sCode)
	}
	if pCode, _ := httpCallRPC(t, ts, patRes.Token, "user.me", nil); pCode != http.StatusUnauthorized {
		t.Fatalf("expected disabled bob PAT to fail 401, got %d", pCode)
	}
}
